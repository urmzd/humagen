package client

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

// maxEvent bounds one event of a session's stream, in bytes: a session
// event carries a whole page of the session.
const maxEvent = 32 << 20

// errEventTooLarge is an event longer than maxEvent.
var errEventTooLarge = errors.New("a session stream event is larger than 32 MiB")

// SessionStream reads a session's events as the server sends them (Watch).
// It is read from one goroutine; Close may be called from any.
type SessionStream struct {
	body io.ReadCloser
	r    *bufio.Reader
	// last is the stream's last event ID. An event without an id keeps it,
	// as server-sent events do.
	last      string
	closeOnce sync.Once
	closeErr  error
}

func newSessionStream(body io.ReadCloser) *SessionStream {
	return &SessionStream{body: body, r: bufio.NewReaderSize(body, 64<<10)}
}

// Next returns the stream's next session, session-reset or run event. It
// skips keep-alive comments and events of other kinds. It returns io.EOF
// when the server ends the stream, and an event cut short by the end is
// dropped.
func (s *SessionStream) Next() (SessionEvent, error) {
	for {
		kind, data, err := s.event()
		if err != nil {
			return SessionEvent{}, err
		}
		switch kind {
		case "session", "session-reset":
			var v SessionView
			if err := json.Unmarshal(data, &v); err != nil {
				return SessionEvent{}, fmt.Errorf("session stream: a %s event is not a session: %w", kind, err)
			}
			return SessionEvent{Kind: kind, ID: s.last, View: &v}, nil
		case "run":
			if !json.Valid(data) {
				return SessionEvent{}, fmt.Errorf("session stream: a run event is not JSON")
			}
			return SessionEvent{Kind: kind, ID: s.last, Run: json.RawMessage(data)}, nil
		}
	}
}

// Close ends the stream.
func (s *SessionStream) Close() error {
	s.closeOnce.Do(func() { s.closeErr = s.body.Close() })
	return s.closeErr
}

// event reads one event as server-sent events frame it: lines up to a blank
// line, each a field and its value. Data lines join with newlines, a line
// that starts with a colon is a comment, and a frame with no data is no
// event. The kind is "message" when no event field names one.
func (s *SessionStream) event() (string, []byte, error) {
	var (
		kind    string
		data    []byte
		hasData bool
		size    int
	)
	for {
		line, err := s.line(&size)
		if err != nil {
			if errors.Is(err, io.ErrUnexpectedEOF) {
				err = io.EOF
			}
			return "", nil, err
		}
		if len(line) == 0 {
			if hasData {
				if kind == "" {
					kind = "message"
				}
				return kind, data, nil
			}
			kind, size = "", 0
			continue
		}
		if line[0] == ':' {
			continue
		}
		field, value, _ := bytes.Cut(line, []byte(":"))
		value = bytes.TrimPrefix(value, []byte(" "))
		switch string(field) {
		case "event":
			kind = string(value)
		case "data":
			if hasData {
				data = append(data, '\n')
			}
			data = append(data, value...)
			hasData = true
		case "id":
			// An id holding NUL is ignored, as server-sent events say.
			if bytes.IndexByte(value, 0) < 0 {
				s.last = string(value)
			}
		}
	}
}

// line reads one line without its ending (LF or CRLF), adding its length
// to size and failing once size passes maxEvent. A last line with no ending
// is cut short: io.ErrUnexpectedEOF.
func (s *SessionStream) line(size *int) ([]byte, error) {
	var out []byte
	for {
		chunk, err := s.r.ReadSlice('\n')
		*size += len(chunk)
		if *size > maxEvent {
			return nil, errEventTooLarge
		}
		switch {
		case err == nil:
			out = append(out, chunk...)
			out = bytes.TrimSuffix(out[:len(out)-1], []byte("\r"))
			return out, nil
		case errors.Is(err, bufio.ErrBufferFull):
			out = append(out, chunk...)
		case errors.Is(err, io.EOF):
			if len(out)+len(chunk) > 0 {
				return nil, io.ErrUnexpectedEOF
			}
			return nil, io.EOF
		default:
			return nil, err
		}
	}
}
