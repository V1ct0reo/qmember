// Package admin is the admin plane: the /api/v1 device API (api.md §3).
// Its routes never overlap the viewer plane's; it serves no /m/ routes.
//
// This slice serves GET /api/v1/health. Pairing, tus uploads, finalise and
// the memory list come next; until they exist, health does not advertise
// their features, so an app never enables UI for them.
package admin

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/version"
)

// Options configure the admin plane.
type Options struct {
	Root   *dataroot.Root
	Config dataroot.Config
	// ViewerPort is the viewer plane's port, used to derive viewer_base_url
	// from the request's Host when the config doesn't set it (api.md §1.2).
	ViewerPort int
	// Features are the capability names health reports (api.md §2.5): only
	// what this server actually serves.
	Features []string
	Log      *slog.Logger
}

type server struct {
	opts Options
	log  *slog.Logger
}

// New returns the admin plane's handler.
func New(opts Options) http.Handler {
	if opts.Features == nil {
		opts.Features = []string{}
	}
	s := &server{opts: opts, log: opts.Log}
	if s.log == nil {
		s.log = slog.Default()
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/health", s.health)
	mux.HandleFunc("/api/v1/health", methodNotAllowed("GET, HEAD"))
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, http.StatusNotFound, "not_found", "No such endpoint.", nil)
	})
	mux.HandleFunc("/", http.NotFound) // genuine 404: no viewer routes here
	return accessLog(s.log, mux)
}

func methodNotAllowed(allow string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Allow", allow)
		WriteError(w, http.StatusMethodNotAllowed, "method_not_allowed", "Wrong method for this path.", nil)
	}
}

// ErrorBody is the one JSON error shape (api.md §2.2).
type ErrorBody struct {
	Error ErrorDetail `json:"error"`
}

// ErrorDetail is the inner object of ErrorBody.
type ErrorDetail struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Details map[string]any `json:"details,omitempty"`
}

// WriteError writes the JSON error shape.
func WriteError(w http.ResponseWriter, status int, code, message string, details map[string]any) {
	writeJSON(w, status, ErrorBody{Error: ErrorDetail{Code: code, Message: message, Details: details}})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		http.Error(w, `{"error":{"code":"internal","message":"encoding failed"}}`, http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Cache-Control", "no-store")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Length", strconv.Itoa(len(b)))
	w.WriteHeader(status)
	w.Write(b)
}

// Health is the body of GET /api/v1/health (api.md §3.1).
type Health struct {
	Status        string        `json:"status"`
	APIVersion    string        `json:"api_version"`
	ServerVersion string        `json:"server_version"`
	Features      []string      `json:"features"`
	ViewerBaseURL string        `json:"viewer_base_url"`
	Uploads       HealthUploads `json:"uploads"`
}

// HealthUploads is health's upload capacity.
type HealthUploads struct {
	Accepting      bool  `json:"accepting"`
	MaxUploadBytes int64 `json:"max_upload_bytes"`
	AvailableBytes int64 `json:"available_bytes"`
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	avail, err := s.opts.Root.AvailableBytes(s.opts.Config.MinFreeBytes())
	if err != nil {
		s.log.Error("free-space check failed", "err", err)
		avail = 0
	}
	writeJSON(w, http.StatusOK, Health{
		Status:        "ok",
		APIVersion:    version.APIVersion,
		ServerVersion: version.Version,
		Features:      s.opts.Features,
		ViewerBaseURL: s.viewerBaseURL(r),
		Uploads: HealthUploads{
			Accepting:      avail > 0,
			MaxUploadBytes: s.opts.Config.MaxUploadBytes(),
			AvailableBytes: avail,
		},
	})
}

// viewerBaseURL is the config value if set, otherwise
// http://<hostname from the request's Host>:<viewer port> (api.md §1.2).
func (s *server) viewerBaseURL(r *http.Request) string {
	if s.opts.Config.ViewerBaseURL != "" {
		return s.opts.Config.ViewerBaseURL
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.TrimSuffix(strings.TrimPrefix(host, "["), "]")
	if !validHost(host) {
		// An unusable Host header: fall back to the address the request came in on.
		if la, ok := r.Context().Value(http.LocalAddrContextKey).(net.Addr); ok {
			host, _, _ = net.SplitHostPort(la.String())
		}
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return "http://" + host + ":" + strconv.Itoa(s.opts.ViewerPort)
}

func validHost(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	for _, c := range h {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '.', c == '-', c == ':':
		default:
			return false
		}
	}
	return true
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// accessLog logs method, path and status. Never the query, headers or body:
// tokens, pairing codes and Upload-Metadata stay out of the logs (api.md §2.7).
func accessLog(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		p := r.URL.Path
		if len(p) > 128 {
			p = p[:128] + "…"
		}
		log.Info("admin", "method", r.Method, "path", p, "status", rec.status)
	})
}
