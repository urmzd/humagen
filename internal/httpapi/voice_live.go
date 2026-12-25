package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"

	"github.com/urmzd/humagen/internal/platform"
	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/realtime"
)

// Live voice in a session, over one WebSocket: the browser sends its
// microphone as binary frames of 16-bit PCM at 24 kHz and a few JSON
// controls, and is sent the state, captions, and the agent's answer as
// binary frames of the same audio. The realtime provider is reached from
// here, with the deployment's key, which never reaches the browser. The
// upgrade is refused from another origin, as every change is.

// liveWrite bounds one write to the browser.
const liveWrite = 10 * time.Second

// liveControl is a JSON control from the browser.
type liveControl struct {
	Type string `json:"type"`
}

func (s *Server) liveVoice(w http.ResponseWriter, r *http.Request, who auth.Principal) {
	// A request that is not an upgrade asks whether live voice would open,
	// and opens nothing: 204 says it would. The console asks first, since a
	// browser is not told why an upgrade was refused.
	if r.Header.Get("Upgrade") == "" {
		if s.liveRefused(w, who, s.P.CheckLive(r.Context(), who, r.PathValue("id"))) {
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	// Another site's page is refused before anything is dialed.
	if !liveOrigin(r, s.P.PublicURL()) {
		fail(w, http.StatusForbidden, "live voice opens only from this console's own address")
		return
	}
	// Opened before the upgrade, so a refusal is an ordinary answer.
	l, err := s.P.OpenLive(r.Context(), who, r.PathValue("id"))
	if s.liveRefused(w, who, err) {
		return
	}
	defer l.Close()
	// A live conversation outlives the server's read and write timeouts.
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Time{})
	_ = rc.SetWriteDeadline(time.Time{})
	// The origin is checked above, against the console's address.
	c, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
	if err != nil {
		return
	}
	defer func() { _ = c.CloseNow() }()
	c.SetReadLimit(realtime.MaxFrame + 1024)
	// The request's context is not used after the upgrade.
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	defer cancel()
	go s.P.FollowAccess(ctx, who, cancel)
	go func() {
		defer cancel()
		for {
			kind, b, err := c.Read(ctx)
			if err != nil {
				return
			}
			if kind == websocket.MessageBinary {
				if err := l.Audio(b); err != nil {
					s.Log.Debug("httpapi: live voice audio refused", "tenant", who.Tenant, "error", err)
				}
				continue
			}
			var ctl liveControl
			if json.Unmarshal(b, &ctl) != nil {
				continue
			}
			switch ctl.Type {
			case "interrupt":
				l.Interrupt()
			case "end":
				l.End()
			}
		}
	}()
	send := func(out platform.LiveOut) error {
		wctx, done := context.WithTimeout(ctx, liveWrite)
		defer done()
		if out.Type == "audio" {
			return c.Write(wctx, websocket.MessageBinary, out.Audio)
		}
		b, err := json.Marshal(out)
		if err != nil {
			return err
		}
		return c.Write(wctx, websocket.MessageText, b)
	}
	end := l.Run(ctx, send)
	_ = c.Close(websocket.StatusNormalClosure, string(end))
}

// liveRefused answers a live conversation that may not open, and says
// whether it did.
func (s *Server) liveRefused(w http.ResponseWriter, who auth.Principal, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, platform.ErrLiveOff):
		fail(w, http.StatusConflict, "live voice is off: an administrator turns it on in Voice settings")
	case errors.Is(err, platform.ErrLiveBusy):
		fail(w, http.StatusTooManyRequests, "the workspace has as many live conversations open as it may; end one and try again")
	case errors.Is(err, realtime.ErrUnavailable):
		s.Log.Warn("httpapi: live voice", "tenant", who.Tenant, "error", err)
		fail(w, http.StatusServiceUnavailable, "the realtime voice provider did not answer")
	default:
		return s.voiceRefused(w, who, err)
	}
	return true
}

// liveOrigin says whether a live conversation may open from the request's
// Origin. A request with none is not a browser's. With the console's address
// configured, the Origin is that address, scheme and host: a page another
// name resolves to this server (DNS rebinding) is refused, though its Host
// matches. A loopback address takes any loopback origin, as a development
// console on another port is. With no address configured, the Origin's host
// is the request's.
func liveOrigin(r *http.Request, public string) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	o, err := url.Parse(origin)
	if err != nil || o.Host == "" {
		return false
	}
	if public == "" {
		return strings.EqualFold(o.Host, r.Host)
	}
	p, err := url.Parse(public)
	if err != nil || p.Host == "" {
		return false
	}
	if strings.EqualFold(o.Scheme, p.Scheme) && strings.EqualFold(hostPort(o), hostPort(p)) {
		return true
	}
	return loopback(p.Hostname()) && loopback(o.Hostname())
}

// hostPort is an address's host and port, the scheme's default port written
// out, so https://h.example and https://h.example:443 are one address.
func hostPort(u *url.URL) string {
	port := u.Port()
	if port == "" {
		switch strings.ToLower(u.Scheme) {
		case "https", "wss":
			port = "443"
		case "http", "ws":
			port = "80"
		}
	}
	return net.JoinHostPort(u.Hostname(), port)
}

func loopback(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
