package viewer

import (
	"log/slog"
	"net/http"
	"path"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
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

// RedactPath returns a viewer path safe to log: never a full slug, nor the
// random part of one (api.md §2.7, ADR 0007). It works on the cleaned path,
// so //m/…, /./m/…, /static/../m/… and /m/./… are redacted like /m/…:
//
//   - every segment after an m, g or s segment (any case, wherever it
//     appears) is elided, except the sub-route names media, original,
//     poster.jpg and thumb.jpg;
//   - any other segment that looks like a code is elided as well: one that
//     slug.Normalise accepts (upper or lower case, with or without the
//     hyphen, look-alikes), or one holding a run of 12 or more letters and
//     digits with a digit among them, ignoring hyphens and spaces (a slug
//     pasted into a wrong path, a slug with a suffix, a bare random part);
//   - the query string (a typed code on /c) is never part of it.
func RedactPath(p string) string {
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	p = path.Clean(p)
	segs := strings.Split(strings.TrimPrefix(p, "/"), "/")
	afterCodePrefix := false
	for i, seg := range segs {
		lower := strings.ToLower(seg)
		if (afterCodePrefix && !subRoutes[lower]) || codeLike(seg) {
			segs[i] = "…"
		}
		if lower == "m" || lower == "g" || lower == "s" {
			afterCodePrefix = true
		}
	}
	p = "/" + strings.Join(segs, "/")
	if len(p) > 128 {
		cut := 128
		for cut > 0 && !utf8.RuneStart(p[cut]) {
			cut--
		}
		p = p[:cut] + "…"
	}
	return p
}

// subRoutes are the sub-route names under /m/{slug} (api.md §4.1); they are
// kept in a redacted path.
var subRoutes = map[string]bool{"media": true, "original": true, sidecar.PosterFile: true, sidecar.ThumbFile: true}

// codeLike reports whether a path segment may hold a slug or its random
// part.
func codeLike(seg string) bool {
	if _, ok := slug.Normalise(seg); ok {
		return true
	}
	run, digit := 0, false
	for i := 0; i < len(seg); i++ {
		switch c := seg[i]; {
		case c == '-' || c == ' ':
			continue // not part of a code (api.md §4.1 step 2)
		case c >= '0' && c <= '9':
			run, digit = run+1, true
		case c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z':
			run++
		default:
			run, digit = 0, false
		}
		if run >= slug.RandomLen && digit {
			return true
		}
	}
	return false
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
