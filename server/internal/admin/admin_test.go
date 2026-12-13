package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/auth"
	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/index"
)

// ROADMAP M1 acceptance (ADR 0009): the admin listener refuses to start
// without an explicit bind address, and never accepts a wildcard.
func TestCheckListenFailsClosed(t *testing.T) {
	if err := CheckListen(nil); !errors.Is(err, ErrNoAdminAddress) {
		t.Fatalf("no address: err = %v", err)
	}
	bad := []string{
		":8781",        // empty host = wildcard
		"0.0.0.0:8781", // wildcard
		"[::]:8781",    // wildcard
		"[::ffff:0.0.0.0]:8781",
		"8.8.8.8:8781",    // public
		"192.0.2.10:8781", // documentation range, not private
		"dev.example.invalid:8781",
		"localhost:8781", // a name, even this one
		"127.0.0.1",      // no port
		"127.0.0.1:99999",
	}
	for _, a := range bad {
		if err := CheckListen([]string{a}); err == nil {
			t.Errorf("CheckListen(%q) accepted", a)
		}
		if err := CheckListen([]string{"127.0.0.1:8781", a}); err == nil {
			t.Errorf("CheckListen(ok, %q) accepted", a)
		}
	}
	good := []string{"127.0.0.1:8781", "127.0.0.1:0", "[::1]:8781", "10.1.2.3:8781", "172.16.0.5:8781",
		"192.168.10.20:8781", "100.64.0.10:8781", "100.127.255.1:8781", "[fd00::1]:8781"}
	if err := CheckListen(good); err != nil {
		t.Fatalf("CheckListen(%v) = %v", good, err)
	}
}

type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// env is an admin plane over a fresh data root and database, with a fake
// clock and a captured log. The rate limits are generous unless a test sets
// them.
type env struct {
	t     *testing.T
	s     *server
	h     http.Handler
	ix    *index.Index
	store *auth.Store
	clock *fakeClock
	logs  *syncBuffer
}

func newEnv(t *testing.T, cfg dataroot.Config, mutate ...func(*Options)) *env {
	t.Helper()
	r, err := dataroot.Init(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	ix, err := index.Open(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	clock := &fakeClock{t: time.Date(2026, 12, 12, 15, 30, 0, 0, time.Local)}
	logs := &syncBuffer{}
	opts := Options{
		Root: r, Config: cfg, Index: ix, ViewerPort: 8780,
		Log: slog.New(slog.NewTextHandler(logs, nil)), Now: clock.Now,
		PairBurst: 1000, LoginBurst: 1000,
	}
	for _, m := range mutate {
		m(&opts)
	}
	s, err := newServer(opts)
	if err != nil {
		t.Fatal(err)
	}
	return &env{t: t, s: s, h: s.handler(), ix: ix, store: auth.NewStore(ix.DB()), clock: clock, logs: logs}
}

func newServerHandler(t *testing.T, cfg dataroot.Config) http.Handler {
	t.Helper()
	return newEnv(t, cfg).h
}

func get(t *testing.T, h http.Handler, method, target, host string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	if host != "" {
		req.Host = host
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealth(t *testing.T) {
	cfg := dataroot.DefaultConfig()
	cfg.MinFreeGB = 0
	h := newServerHandler(t, cfg)
	rec := get(t, h, "GET", "/api/v1/health", "dev.example.invalid:8781")
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("health = %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"status", "api_version", "server_version", "features", "viewer_base_url", "uploads"} {
		if _, ok := raw[k]; !ok {
			t.Errorf("health lacks %q", k)
		}
	}
	var hb Health
	json.Unmarshal(rec.Body.Bytes(), &hb)
	if hb.Status != "ok" || hb.APIVersion != "v1" || hb.ServerVersion == "" {
		t.Errorf("health = %+v", hb)
	}
	if hb.Features == nil || len(hb.Features) != 0 {
		t.Errorf("features = %v: none were configured", hb.Features)
	}
	if !strings.Contains(rec.Body.String(), `"features":[]`) {
		t.Error("features must be an empty array, not null")
	}
	if hb.ViewerBaseURL != "http://dev.example.invalid:8780" {
		t.Errorf("viewer_base_url = %q", hb.ViewerBaseURL)
	}
	if hb.Uploads.MaxUploadBytes != 16<<30 || hb.Uploads.AvailableBytes <= 0 || !hb.Uploads.Accepting {
		t.Errorf("uploads = %+v", hb.Uploads)
	}

	// An IPv6 Host keeps its brackets; a configured base URL wins.
	rec = get(t, h, "GET", "/api/v1/health", "[fd00::1]:8781")
	json.Unmarshal(rec.Body.Bytes(), &hb)
	if hb.ViewerBaseURL != "http://[fd00::1]:8780" {
		t.Errorf("IPv6 viewer_base_url = %q", hb.ViewerBaseURL)
	}
	cfg.ViewerBaseURL = "https://example.invalid"
	rec = get(t, newServerHandler(t, cfg), "GET", "/api/v1/health", "dev.example.invalid:8781")
	json.Unmarshal(rec.Body.Bytes(), &hb)
	if hb.ViewerBaseURL != "https://example.invalid" {
		t.Errorf("configured viewer_base_url = %q", hb.ViewerBaseURL)
	}

	// The free-space reserve shows in available_bytes; above free space, nothing is accepted.
	cfg = dataroot.DefaultConfig()
	cfg.MinFreeGB = 1 << 30 // an exbibyte: never free
	rec = get(t, newServerHandler(t, cfg), "GET", "/api/v1/health", "")
	json.Unmarshal(rec.Body.Bytes(), &hb)
	if hb.Uploads.Accepting || hb.Uploads.AvailableBytes != 0 {
		t.Errorf("full disk: uploads = %+v", hb.Uploads)
	}
}

func TestAPIErrorsAndForeignRoutes(t *testing.T) {
	h := newServerHandler(t, dataroot.DefaultConfig())
	rec := get(t, h, "GET", "/api/v1/version", "")
	var eb ErrorBody
	if rec.Code != 404 || json.Unmarshal(rec.Body.Bytes(), &eb) != nil || eb.Error.Code != "not_found" || eb.Error.Message == "" {
		t.Fatalf("unknown endpoint = %d %s", rec.Code, rec.Body)
	}
	rec = get(t, h, "POST", "/api/v1/health", "")
	if rec.Code != 405 || json.Unmarshal(rec.Body.Bytes(), &eb) != nil || eb.Error.Code != "method_not_allowed" || rec.Header().Get("Allow") != "GET, HEAD" {
		t.Fatalf("POST health = %d %s", rec.Code, rec.Body)
	}
	if rec := get(t, h, "HEAD", "/api/v1/health", ""); rec.Code != 200 {
		t.Fatalf("HEAD health = %d", rec.Code)
	}
	// The admin plane serves no viewer routes.
	for _, p := range []string{"/m/20261212-7Q2M9XHP4RT0M", "/m/20261212-7Q2M9XHP4RT0M/media", "/c", "/", "/static/style.css"} {
		if rec := get(t, h, "GET", p, ""); rec.Code != 404 || strings.Contains(rec.Body.String(), "<") {
			t.Errorf("GET %s on the admin plane = %d", p, rec.Code)
		}
	}
}
