// Package admin is the admin plane: the /api/v1 device API (api.md §3) and
// the HTML admin UI under /admin/ (session cookie, ADR 0007). Its routes
// never overlap the viewer plane's; it serves no /m/ routes.
//
// Served: GET /api/v1/health, POST /api/v1/devices/pair (code or invite),
// tus uploads on /api/v1/uploads, finalise (POST /api/v1/memories), the
// memory list (GET /api/v1/memories), /api/v1/me and /api/v1/members, the
// albums on /api/v1/groups, writing on the back (PATCH /api/v1/memories/{id}),
// the sheet, labels and prints (/api/v1/me/sheet, /api/v1/labels/render,
// /api/v1/prints; ADR 0025), the invite landing page /invite/{token}, and the
// admin UI (login, members, invites, pairing code, devices, memory list).
// Routes that need a device token are registered with handleDevice; what a
// device's member may see is the visibility rule of api.md §3.9 (view).
// Health advertises the features the caller says are served, so an app
// never enables UI for the others.
package admin

import (
	"context"
	"encoding/json"
	"errors"
	"html/template"
	"log/slog"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"

	"github.com/V1ct0reo/qmember/server/internal/ai"
	"github.com/V1ct0reo/qmember/server/internal/auth"
	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/index"
	"github.com/V1ct0reo/qmember/server/internal/ingest"
	"github.com/V1ct0reo/qmember/server/internal/poster"
	"github.com/V1ct0reo/qmember/server/internal/uploads"
	"github.com/V1ct0reo/qmember/server/internal/version"
	"github.com/tus/tusd/v2/pkg/handler"
)

// Options configure the admin plane.
type Options struct {
	Root   *dataroot.Root
	Config dataroot.Config
	// Index is the open, read-write qmember database: the memory list for
	// the admin page and the auth tables (package auth). Required.
	Index *index.Index
	// ViewerPort is the viewer plane's port, used to derive viewer_base_url
	// from the request's Host when the config doesn't set it (api.md §1.2).
	ViewerPort int
	// Features are the capability names health reports (api.md §2.5): only
	// what this server actually serves.
	Features []string
	Log      *slog.Logger

	// Now is the clock. Default time.Now.
	Now func() time.Time
	// PairRate and PairBurst bound POST /api/v1/devices/pair per client
	// address (ADR 0015, api.md §2.7). Default one per 6 s, burst 10.
	PairRate  rate.Limit
	PairBurst int
	// LoginRate and LoginBurst bound POST /admin/login per client address.
	// Default one per 12 s, burst 5.
	LoginRate  rate.Limit
	LoginBurst int
	// InviteRate and InviteBurst bound the invite landing page per client
	// address (api.md §3.11). Default one per 3 s, burst 20.
	InviteRate  rate.Limit
	InviteBurst int
	// AdminAddrs are the addresses the admin plane actually bound, for the
	// invite links' address when the config has no admin_base_url (a :0
	// port becomes the kernel's choice). Default: the configured ones.
	AdminAddrs []string
	// SessionIdle and SessionMax end an admin session that saw no request
	// for SessionIdle, or that is older than SessionMax. Default 30 minutes
	// and 12 hours.
	SessionIdle time.Duration
	SessionMax  time.Duration

	// Prober is finalise's ffprobe type gate (ADR 0006 §3). The zero value
	// runs ffprobe from PATH.
	Prober ingest.Prober
	// Posters makes the still pictures (api.md §3.13). The zero value runs
	// ffmpeg from PATH.
	Posters poster.Maker
	// Background, when set, runs the sweep of expired uploads every
	// SweepEvery (default one hour) and the poster worker until it ends.
	// Expired uploads are swept once when the plane is created in any case.
	Background context.Context
	SweepEvery time.Duration
	// Workers, when set, counts the background goroutines: whoever cancels
	// Background waits for it before closing the Index.
	Workers *sync.WaitGroup
}

type server struct {
	opts        Options
	log         *slog.Logger
	now         func() time.Time
	auth        *auth.Store
	pairLimit   *keyedLimiter
	loginLimit  *keyedLimiter
	inviteLimit *keyedLimiter
	// inviteBase is the address invite links carry; inviteProblem, when
	// set, is why no invite may be made with it (api.md §3.11).
	inviteBase, inviteProblem string
	invite                    *template.Template
	session                   auth.SessionPolicy
	// kdf admits one Argon2id computation (64 MiB) at a time, so parallel
	// logins cannot add up to an out-of-memory on a modest box (ADR 0007).
	kdf     chan struct{}
	pages   *adminPages
	mux     *http.ServeMux
	uploads *uploads.Store
	tus     *handler.UnroutedHandler
	// ingest is shared by every finalise, so its per-sha256 lock
	// serialises them (api.md §3.4).
	ingest *ingest.Ingester
	// meta serialises every rewrite of an existing sidecar (a memory's
	// groups or also_uploaded_by, an album's group.json), so concurrent
	// read-modify-writes never lose each other's change.
	meta sync.Mutex
	// posterWake tells the poster worker about a new memory.
	posterWake chan struct{}
	// runs are the pages handed out for printing lately.
	runs runs
	// ai is processing (ADR 0027); nil when no service is configured.
	ai *processing
}

// New returns the admin plane's handler.
func New(opts Options) (http.Handler, error) {
	s, err := newServer(opts)
	if err != nil {
		return nil, err
	}
	return s.handler(), nil
}

func newServer(opts Options) (*server, error) {
	if opts.Index == nil {
		return nil, errors.New("admin: no index")
	}
	if opts.Features == nil {
		opts.Features = []string{}
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.PairRate == 0 {
		opts.PairRate = rate.Every(6 * time.Second)
	}
	if opts.PairBurst == 0 {
		opts.PairBurst = 10
	}
	if opts.LoginRate == 0 {
		opts.LoginRate = rate.Every(12 * time.Second)
	}
	if opts.LoginBurst == 0 {
		opts.LoginBurst = 5
	}
	if opts.InviteRate == 0 {
		opts.InviteRate = rate.Every(3 * time.Second)
	}
	if opts.InviteBurst == 0 {
		opts.InviteBurst = 20
	}
	if opts.Config.PrintGate == "" {
		opts.Config.PrintGate = dataroot.PrintGateBackup // fail closed
	}
	if opts.Config.InviteAppScheme == "" {
		opts.Config.InviteAppScheme = dataroot.DefaultInviteAppScheme
	}
	if opts.SessionIdle == 0 {
		opts.SessionIdle = 30 * time.Minute
	}
	if opts.SessionMax == 0 {
		opts.SessionMax = 12 * time.Hour
	}
	pages, err := loadAdminPages()
	if err != nil {
		return nil, err
	}
	invite, err := loadInvitePage()
	if err != nil {
		return nil, err
	}
	s := &server{
		opts:        opts,
		log:         opts.Log,
		now:         opts.Now,
		auth:        auth.NewStore(opts.Index.DB()),
		pairLimit:   newKeyedLimiter(opts.PairRate, opts.PairBurst),
		loginLimit:  newKeyedLimiter(opts.LoginRate, opts.LoginBurst),
		inviteLimit: newKeyedLimiter(opts.InviteRate, opts.InviteBurst),
		invite:      invite,
		session:     auth.SessionPolicy{Idle: opts.SessionIdle, Max: opts.SessionMax},
		kdf:         make(chan struct{}, 1),
		pages:       pages,
		mux:         http.NewServeMux(),
		posterWake:  make(chan struct{}, 1),
	}
	if s.log == nil {
		s.log = slog.Default()
	}
	s.inviteBase, s.inviteProblem = InviteBase(opts.Config, opts.AdminAddrs)
	if s.inviteProblem != "" {
		s.log.Warn("invites can't be made until the admin address is fixed", "problem", s.inviteProblem)
	}
	if s.uploads, err = uploads.New(opts.Root); err != nil {
		return nil, err
	}
	s.uploads.Now, s.uploads.Log = s.now, s.log
	if s.tus, err = s.newTus(); err != nil {
		return nil, err
	}
	s.ingest = &ingest.Ingester{Root: opts.Root, Index: opts.Index, Prober: opts.Prober, Log: s.log}
	if opts.Config.AIURL != "" {
		s.ai = newProcessing(opts.Config.AIURL, ai.NewStore(opts.Index.DB()))
	}
	s.sweepUploads(context.Background())
	if opts.Background != nil {
		every := opts.SweepEvery
		if every <= 0 {
			every = time.Hour
		}
		workers := opts.Workers
		if workers == nil {
			workers = &sync.WaitGroup{}
		}
		workers.Go(func() { s.sweepLoop(opts.Background, every) })
		workers.Go(func() { s.posterLoop(opts.Background, every) })
		if s.ai != nil {
			workers.Go(func() { s.aiLoop(opts.Background, aiEvery) })
		}
	}

	mux := s.mux
	mux.HandleFunc("GET /api/v1/health", s.health)
	mux.HandleFunc("/api/v1/health", methodNotAllowed("GET, HEAD"))
	mux.HandleFunc("POST /api/v1/devices/pair", s.pair)
	mux.HandleFunc("/api/v1/devices/pair", methodNotAllowed("POST"))
	s.routeUploads()
	s.routeMemories()
	s.routeMembers()
	s.routeAlbums()
	s.routeSheet()
	s.routeLabels()
	s.routeInvite()
	s.routeAI()
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		WriteError(w, http.StatusNotFound, "not_found", "No such endpoint.", nil)
	})
	ui := s.adminUI()
	mux.Handle("/admin/", ui)
	mux.Handle("/admin", ui)
	mux.HandleFunc("/", http.NotFound) // genuine 404: no viewer routes here
	return s, nil
}

func (s *server) handler() http.Handler { return accessLog(s.log, noWriteDeadline(s.mux)) }

// noWriteDeadline clears a write deadline the connection may carry from an
// earlier request. With no WriteTimeout, net/http never resets it, and tusd
// sets one on every tus request (two minutes after the last byte read). A
// finalise sent on the same keep-alive connection right after the last
// PATCH, as the app's upload module does, must not inherit it: it may take
// minutes (api.md §3.4). tusd sets its own again on tus requests.
func noWriteDeadline(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
		next.ServeHTTP(w, r)
	})
}

// handleDevice registers a route that needs a device bearer token
// (api.md §2.4). The handler finds the device with DeviceFrom.
func (s *server) handleDevice(pattern string, h http.HandlerFunc) {
	s.mux.Handle(pattern, s.requireDevice(h))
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
	// Printing is there with the feature "labels" only.
	Printing *HealthPrinting `json:"printing,omitempty"`
}

// HealthPrinting says whether codes may be printed, and whether they last.
type HealthPrinting struct {
	Gate string `json:"gate"`
	// Permanent: viewer_base_url is configured, with https. Anything else
	// is a development address that no paper should rely on.
	Permanent bool `json:"permanent"`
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
	var printing *HealthPrinting
	if slices.Contains(s.opts.Features, "labels") {
		printing = &HealthPrinting{
			Gate:      s.opts.Config.PrintGate,
			Permanent: strings.HasPrefix(strings.ToLower(s.opts.Config.ViewerBaseURL), "https://"),
		}
	}
	writeJSON(w, http.StatusOK, Health{
		Printing:      printing,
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
// tokens, pairing codes and Upload-Metadata stay out of the logs, and the
// path of an invite page is redacted (api.md §2.7).
func accessLog(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rec := &statusRecorder{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if rec.status == 0 {
			rec.status = http.StatusOK
		}
		p := redactAdminPath(r.URL.Path)
		if len(p) > 128 {
			p = p[:128] + "…"
		}
		log.Info("admin", "method", r.Method, "path", p, "status", rec.status)
	})
}
