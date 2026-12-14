package httpapi

import (
	"bufio"
	"errors"
	"log"
	"net"
	"net/http"
	"sync"
	"time"
)

// Refused requests (401, 403, 429) are logged with the client's address,
// so probing and password guessing show in the journal. The query string
// is left out: it can carry tokens. Logging is capped per minute so a
// flood cannot fill the journal.
const deniedLogPerMinute = 300

type deniedLog struct {
	mu         sync.Mutex
	minute     int64
	n          int
	suppressed int
}

// take reports whether one more line may be logged now, and how many were
// suppressed in the minute before.
func (d *deniedLog) take(now time.Time) (bool, int) {
	d.mu.Lock()
	defer d.mu.Unlock()
	m := now.Unix() / 60
	prev := 0
	if m != d.minute {
		prev, d.minute, d.n, d.suppressed = d.suppressed, m, 0, 0
	}
	if d.n >= deniedLogPerMinute {
		d.suppressed++
		return false, prev
	}
	d.n++
	return true, prev
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(code int) {
	if w.status == 0 {
		w.status = code
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	if h, ok := w.ResponseWriter.(http.Hijacker); ok {
		return h.Hijack()
	}
	return nil, nil, errors.New("hijack not supported")
}

// logDenied logs refused requests. A signed-out browser asking who it is
// (GET /api/v1/me) is normal and left out.
func (s *Server) logDenied(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(sw, r)
		switch sw.status {
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusTooManyRequests:
		default:
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/api/v1/me" {
			return
		}
		ok, prev := s.denied.take(time.Now())
		if prev > 0 {
			log.Printf("http denied: %d more refused requests not logged in the last minute", prev)
		}
		if ok {
			log.Printf("http denied %d %s %q from %s", sw.status, r.Method, r.URL.Path, s.clientIP(r))
		}
	})
}
