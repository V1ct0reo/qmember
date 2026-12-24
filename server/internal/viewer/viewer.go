// Package viewer is the viewer plane (api.md §4): /, /c, /m/{slug} with
// /media, /original and its still pictures, the album page /g/{slug},
// /static/ and /robots.txt. GET and HEAD only, no
// authentication, capability URLs. It never writes to the data root, except
// the -wal/-shm files SQLite keeps under db/ while the index is open
// read-only (ADR 0009); without the index (serve --viewer-only) it writes
// nothing.
package viewer

import (
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"golang.org/x/time/rate"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/linkstate"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
)

// Options configure the viewer plane.
type Options struct {
	Root    *dataroot.Root
	Locator linkstate.Locator
	Log     *slog.Logger
	// MissRate and MissBurst bound slug misses per client address
	// (ADR 0007). Defaults: one miss per 3 s, burst 20.
	MissRate  rate.Limit
	MissBurst int
}

type viewer struct {
	root     *dataroot.Root
	resolver *linkstate.Resolver
	log      *slog.Logger
	pages    *pages
	misses   *missLimiter
}

// New returns the viewer plane's handler. Its routes never overlap the admin
// plane's: /api/, /admin/ and /healthz are genuine 404s here (api.md §1.1).
//
// Methods: a path the viewer serves answers anything but GET and HEAD with
// 405 and Allow: GET, HEAD; a path it does not serve is a 404 whatever the
// method, so the admin plane's paths look the same here for every method.
func New(opts Options) (http.Handler, error) {
	log := opts.Log
	if log == nil {
		log = slog.Default()
	}
	p, err := loadPages()
	if err != nil {
		return nil, err
	}
	if opts.MissRate == 0 {
		opts.MissRate = rate.Every(3 * time.Second)
	}
	if opts.MissBurst == 0 {
		opts.MissBurst = 20
	}
	v := &viewer{
		root:     opts.Root,
		resolver: &linkstate.Resolver{Root: opts.Root, Locator: opts.Locator},
		log:      log,
		pages:    p,
		misses:   newMissLimiter(opts.MissRate, opts.MissBurst),
	}

	keyOf := func(r *http.Request) string { return r.PathValue("key") }
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", v.home)
	mux.HandleFunc("GET /c", v.typedCode)
	mux.Handle("GET /m/{key}", v.limited(linkstate.Guard(v.resolver, keyOf, v.denyPage, v.memoryPage), false))
	mux.Handle("GET /m/{key}/media", v.limited(linkstate.Guard(v.resolver, keyOf, v.denyBytes, v.media), true))
	mux.Handle("GET /m/{key}/original", v.limited(linkstate.Guard(v.resolver, keyOf, v.denyBytes, v.original), true))
	mux.Handle("GET /m/{key}/"+sidecar.PosterFile, v.limited(linkstate.Guard(v.resolver, keyOf, v.denyBytes, v.picture(sidecar.PosterFile)), true))
	mux.Handle("GET /m/{key}/"+sidecar.ThumbFile, v.limited(linkstate.Guard(v.resolver, keyOf, v.denyBytes, v.picture(sidecar.ThumbFile)), true))
	mux.Handle("GET /g/{key}", v.limited(linkstate.GuardGroup(v.resolver, keyOf, v.denyPage, v.albumPage), false))
	mux.HandleFunc("GET /static/{file}", v.static)
	mux.HandleFunc("GET /robots.txt", robots)
	// No catch-all route: the mux itself answers a path no route matches
	// with a plain 404 for every method, and a matching path with another
	// method with 405 and Allow: GET, HEAD.

	var h http.Handler = mux
	h = v.normalise(h)
	h = cleanNonGet(h)
	h = securityHeaders(h)
	h = accessLog(log, h)
	return h, nil
}

// normalise rewrites /m/ and /g/ paths before mux dispatch (api.md §4.1): the first
// segment lowercased, the code normalised to its 21-symbol key (case,
// hyphens, spaces, O→0, I/L→1), the sub-route lowercased, one trailing slash
// ignored. Requests are served without a redirect.
func (v *viewer) normalise(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		segs := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
		first := strings.ToLower(segs[0])
		switch first {
		case "s":
			// Reserved for M2 (share links): not served yet.
			http.NotFound(w, r)
			return
		case "m", "g":
		default:
			next.ServeHTTP(w, r)
			return
		}
		if len(segs) < 2 {
			http.NotFound(w, r)
			return
		}
		rest := segs[2:]
		if n := len(rest); n > 0 && rest[n-1] == "" {
			rest = rest[:n-1] // one trailing slash
		}
		sub := ""
		switch len(rest) {
		case 0:
		case 1:
			sub = strings.ToLower(rest[0])
			if first == "g" || !subRoutes[sub] { // an album has none
				http.NotFound(w, r)
				return
			}
		default:
			http.NotFound(w, r)
			return
		}
		if !getOrHead(r) {
			// A viewer route, whatever the code: 405 before any lookup, so
			// it neither counts as a miss nor tells codes apart.
			methodNotAllowed(w)
			return
		}
		key, ok := slug.Normalise(segs[1])
		if !ok {
			// Malformed: the friendly "unknown code" page (bytes: plain 404).
			v.miss(w, r, linkstate.Decision{Outcome: linkstate.Unknown}, sub != "")
			return
		}
		p := "/" + first + "/" + key
		if sub != "" {
			p += "/" + sub
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path = p
		r2.URL.RawPath = ""
		next.ServeHTTP(w, r2)
	})
}

// cleanNonGet cleans the path of a request whose method is neither GET nor
// HEAD before anything routes it. ServeMux would answer an unclean path
// (//api/v1/health, /m/./…) with a redirect to the clean one, for every
// method; api.md §4 wants 405 for a path the viewer serves and 404 for one
// it does not, whatever the method. With the path cleaned here, normalise
// and the mux give exactly those answers. GET and HEAD keep the mux's
// redirect to the clean path.
func cleanNonGet(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if getOrHead(r) {
			next.ServeHTTP(w, r)
			return
		}
		escaped := r.URL.EscapedPath()
		clean := cleanPath(escaped)
		if clean == escaped {
			next.ServeHTTP(w, r)
			return
		}
		p, err := url.PathUnescape(clean)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path, r2.URL.RawPath = p, clean
		next.ServeHTTP(w, r2)
	})
}

// cleanPath is net/http's cleanPath: path.Clean, with a leading slash, and a
// trailing slash kept.
func cleanPath(p string) string {
	if p == "" {
		return "/"
	}
	if p[0] != '/' {
		p = "/" + p
	}
	np := path.Clean(p)
	if p[len(p)-1] == '/' && np != "/" {
		np += "/"
	}
	return np
}

// limited refuses slug lookups from a client that is over the miss limit,
// before any lookup happens, so guessing stays slow even on a hit.
func (v *viewer) limited(next http.Handler, bytes bool) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if retry, over := v.misses.over(r); over {
			v.tooMany(w, r, retry, bytes)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func getOrHead(r *http.Request) bool {
	return r.Method == http.MethodGet || r.Method == http.MethodHead
}

// methodNotAllowed answers like the mux does for its own routes.
func methodNotAllowed(w http.ResponseWriter) {
	w.Header().Set("Allow", "GET, HEAD")
	http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
}

func robots(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Write([]byte("User-agent: *\nDisallow: /\n"))
}
