package metrics

import (
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// SlowRequest is how long a request may take before it is counted as slow
// and logged.
const SlowRequest = time.Second

// unmatched is the route of a request no pattern matched.
const unmatched = "unmatched"

// HTTP counts and times every request next answers, and tells the caller how
// long the server took in a Server-Timing header ("app;dur=", in
// milliseconds), so a browser can tell the server's time from the network's.
//
// A request is named by the pattern that routed it ("GET /api/runs/{id}"),
// never by its path, so an id is never a label. next must route with an
// http.ServeMux, which records the pattern on the request. A request that
// takes SlowRequest or longer is logged to log, by its route alone.
func (s *Set) HTTP(log *slog.Logger, next http.Handler) http.Handler {
	if s == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &response{ResponseWriter: w, set: s, start: time.Now()}
		s.inFlight.Inc()
		defer func() {
			s.inFlight.Dec()
			took := time.Since(rec.start)
			route := r.Pattern
			if route == "" {
				route = unmatched
			}
			if rec.code == 0 {
				rec.code = http.StatusOK
			}
			s.requests.WithLabelValues(route, strconv.Itoa(rec.code)).Inc()
			s.sent.WithLabelValues(route).Add(float64(rec.bytes))
			if rec.stream {
				s.streams.Dec()
				s.duration.WithLabelValues(route).Observe(rec.toHeader.Seconds())
				return
			}
			s.duration.WithLabelValues(route).Observe(took.Seconds())
			if took >= SlowRequest {
				s.slow.WithLabelValues(route).Inc()
				if log != nil {
					log.Warn("slow request", "route", route, "status", rec.code, "ms", took.Milliseconds(), "bytes", rec.bytes)
				}
			}
		}()
		next.ServeHTTP(rec, r)
	})
}

// response records what a handler wrote and when it began to.
type response struct {
	http.ResponseWriter
	set      *Set
	start    time.Time
	toHeader time.Duration
	code     int
	bytes    int64
	stream   bool
}

// WriteHeader notes the status and the time taken so far. An informational
// status (1xx) is passed on and not noted: the answer is still to come.
func (w *response) WriteHeader(code int) {
	if code >= 100 && code < 200 && code != http.StatusSwitchingProtocols {
		w.ResponseWriter.WriteHeader(code)
		return
	}
	if w.code == 0 {
		w.code = code
		w.toHeader = time.Since(w.start)
		h := w.Header()
		h.Add("Server-Timing", "app;dur="+strconv.FormatFloat(float64(w.toHeader.Microseconds())/1000, 'f', 1, 64))
		if strings.HasPrefix(h.Get("Content-Type"), "text/event-stream") {
			w.stream = true
			w.set.streams.Inc()
		}
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *response) Write(b []byte) (int, error) {
	if w.code == 0 {
		w.WriteHeader(http.StatusOK)
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += int64(n)
	return n, err
}

// ReadFrom keeps the copy a file is served with (sendfile) where the
// connection has one.
func (w *response) ReadFrom(src io.Reader) (int64, error) {
	if w.code == 0 {
		w.WriteHeader(http.StatusOK)
	}
	var n int64
	var err error
	if from, ok := w.ResponseWriter.(io.ReaderFrom); ok {
		n, err = from.ReadFrom(src)
	} else {
		n, err = io.Copy(struct{ io.Writer }{w.ResponseWriter}, src)
	}
	w.bytes += n
	return n, err
}

// Flush sends what is written so far, as an event stream does after each event.
func (w *response) Flush() {
	if w.code == 0 {
		w.WriteHeader(http.StatusOK)
	}
	_ = http.NewResponseController(w.ResponseWriter).Flush()
}

// Unwrap lets http.ResponseController reach the connection's own controls.
func (w *response) Unwrap() http.ResponseWriter { return w.ResponseWriter }
