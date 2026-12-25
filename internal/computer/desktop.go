package computer

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"io"
	"os"
	"time"

	"github.com/coder/websocket"
	"github.com/urmzd/humagen-sdk/orchestration/isolation"
)

// Desktop connects an already authorized, owner-only socket to one display
// inside the workload. A browser tab selects a Chromium window on this same
// display. It must never be authorized independently from the full display.
func Desktop(ctx, lifetime context.Context, conn *websocket.Conn, inst isolation.Instance, kind, tab string) error {
	if (kind != "desktop" && kind != "browser") || !tabID.MatchString(tab) {
		return errDisplay
	}
	input, send, err := os.Pipe()
	if err != nil {
		return err
	}
	defer input.Close()
	defer send.Close()
	frames, output, err := os.Pipe()
	if err != nil {
		return err
	}
	defer frames.Close()
	defer output.Close()

	// Cancelling an SDK command can restart every process in a Docker
	// workload. On disconnect send EOF first so other tabs keep running.
	execCtx, kill := context.WithCancel(lifetime)
	defer kill()
	stream, stop := context.WithCancel(ctx)
	defer stop()
	finished := make(chan error, 1)
	var said tail
	go func() {
		exit, err := inst.Exec(execCtx, isolation.Command{
			// An image without the helper says so with a code of its own,
			// whatever its runtime calls a program that is not there.
			Argv:    []string{"/bin/sh", "-c", `[ -x "$0" ] || exit 127; exec "$0" "$@"`, helper, kind, tab},
			Timeout: 24 * time.Hour,
		}, isolation.Stdio{Stdin: input, Stdout: output, Stderr: &said})
		_ = output.Close()
		switch {
		case err == nil && exit.Code == noHelper:
			err = ErrNoDisplay
		case err != nil:
			err = fmt.Errorf("%w: %w", errDisplay, err)
		case exit.Code != 0:
			err = fmt.Errorf("%w: exit code %d: %s", errDisplay, exit.Code, said.last())
		}
		finished <- err
	}()
	events := make(chan error, 2)
	go func() { events <- desktopInputs(stream, conn, send) }()
	go func() { events <- desktopFrames(stream, conn, frames) }()
	var result error
	select {
	case result = <-events:
	case <-ctx.Done():
		result = ctx.Err()
	case <-lifetime.Done():
		result = lifetime.Err()
	}
	over := errors.Is(result, io.EOF)
	if !over {
		stop()
	}
	_ = send.Close()
	_ = frames.Close()
	select {
	case err := <-finished:
		if over && errors.Is(err, ErrNoDisplay) {
			// As below, before the read in progress ends with this call.
			_ = conn.Close(StatusNoDisplay, "this computer has no display")
		}
		if err != nil {
			return err
		}
	case <-time.After(10 * time.Second):
		return errDisplay
	}
	if over {
		// The window was closed in the guest. Say so before the read in
		// progress ends with this call: a client told nothing connects again.
		return conn.Close(websocket.StatusNormalClosure, "")
	}
	return result
}

// helper draws the display and drives the browser (deploy/computer).
const (
	helper   = "/usr/local/bin/computer-desktop"
	noHelper = 127
)

var errDisplay = errors.New("computer display unavailable")

// ErrNoDisplay is a computer whose image has no display helper: it has a
// terminal and files, and no browser or desktop.
var ErrNoDisplay = errors.New("the computer's image has no display")

// StatusNoDisplay closes a socket for ErrNoDisplay. Connecting again changes
// nothing, so the console does not.
const StatusNoDisplay websocket.StatusCode = 4002

// tail keeps the end of what the helper said, for the server's log. The
// guest wrote it, so it is bounded and only its last line is told.
type tail struct{ b []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.b = append(t.b, p...)
	if n := len(t.b) - 512; n > 0 {
		t.b = append(t.b[:0], t.b[n:]...)
	}
	return len(p), nil
}

func (t *tail) last() string {
	s := bytes.TrimSpace(t.b)
	return string(s[bytes.LastIndexByte(s, '\n')+1:])
}

// The workload owns its pixels, so neither the frame length nor the JPEG
// header is trusted. Limit the stream even for an image replacing the helper.
func desktopFrames(ctx context.Context, conn *websocket.Conn, frames io.Reader) error {
	tick := time.NewTicker(time.Second / 12)
	defer tick.Stop()
	reader := bufio.NewReader(frames)
	var size [4]byte
	var buf []byte
	for {
		if _, err := io.ReadFull(reader, size[:]); err != nil {
			return err
		}
		n := binary.BigEndian.Uint32(size[:])
		if n < 4 || n > 2<<20 {
			return errDisplay
		}
		if cap(buf) < int(n) {
			buf = make([]byte, n)
		}
		frame := buf[:n]
		if _, err := io.ReadFull(reader, frame); err != nil {
			return err
		}
		cfg, err := jpeg.DecodeConfig(bytes.NewReader(frame))
		if err != nil || cfg.Width != 1280 || cfg.Height != 800 || !bytes.HasSuffix(frame, []byte{0xff, 0xd9}) {
			return errDisplay
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
		write, cancel := context.WithTimeout(ctx, 5*time.Second)
		err = conn.Write(write, websocket.MessageBinary, frame)
		cancel()
		if err != nil {
			return err
		}
	}
}

type displayInput struct {
	Type   string  `json:"type"`
	X      int     `json:"x,omitempty"`
	Y      int     `json:"y,omitempty"`
	Button int     `json:"button,omitempty"`
	Key    string  `json:"key,omitempty"`
	DeltaY float64 `json:"deltaY,omitempty"`
}

func (e displayInput) valid() bool {
	switch e.Type {
	case "down", "up", "move":
		return e.X >= 0 && e.X < 1280 && e.Y >= 0 && e.Y < 800 && e.Button >= 0 && e.Button <= 2
	case "keydown", "keyup":
		return e.Key != "" && len(e.Key) <= 32
	case "wheel":
		return e.DeltaY != 0
	case "close":
		return true
	default:
		return false
	}
}

func desktopInputs(ctx context.Context, conn *websocket.Conn, input io.Writer) error {
	conn.SetReadLimit(512)
	encode := json.NewEncoder(input)
	tick := time.NewTicker(5 * time.Millisecond)
	defer tick.Stop()
	for {
		kind, data, err := conn.Read(ctx)
		if err != nil {
			return err
		}
		var event displayInput
		if kind != websocket.MessageText || json.Unmarshal(data, &event) != nil || !event.valid() {
			return errDisplay
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
		if err := encode.Encode(event); err != nil {
			return err
		}
	}
}
