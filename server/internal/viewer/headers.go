package viewer

import (
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// CSP for every viewer response (api.md §4.2): nothing inline, nothing
// foreign. Only / and /c may submit their one GET form (ADR 0020 §4).
const (
	CSP         = "default-src 'none'; img-src 'self'; media-src 'self'; style-src 'self'; form-action 'none'; frame-ancestors 'none'; base-uri 'none'"
	CSPWithForm = "default-src 'none'; img-src 'self'; media-src 'self'; style-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'"
)

// securityHeaders sets the headers qmember owns itself, so they hold without
// Caddy, in development and under --viewer-only (02-containers §2.3).
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		if r.URL.Path == "/" || r.URL.Path == "/c" {
			h.Set("Content-Security-Policy", CSPWithForm)
		} else {
			h.Set("Content-Security-Policy", CSP)
		}
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Robots-Tag", "noindex")
		h.Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

// RedactPath returns a viewer path safe to log: the code segment of /m/, /g/
// and /s/ paths is elided, and the query string (which may carry a typed
// code on /c) is never included (ADR 0007, api.md §2.7).
func RedactPath(p string) string {
	segs := strings.SplitN(strings.TrimPrefix(p, "/"), "/", 3)
	switch strings.ToLower(segs[0]) {
	case "m", "g", "s":
		if len(segs) >= 2 {
			segs[1] = "…"
		}
		return "/" + strings.Join(segs, "/")
	}
	if len(p) > 128 {
		return p[:128] + "…"
	}
	return p
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int64
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Write(b []byte) (int, error) {
	if s.status == 0 {
		s.status = http.StatusOK
	}
	n, err := s.ResponseWriter.Write(b)
	s.bytes += int64(n)
	return n, err
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func accessLog(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		log.Info("viewer", "method", r.Method, "path", RedactPath(r.URL.Path),
			"status", rec.status, "bytes", rec.bytes, "ms", time.Since(start).Milliseconds())
	})
}
