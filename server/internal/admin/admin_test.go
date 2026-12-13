package admin

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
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

func newServer(t *testing.T, cfg dataroot.Config) http.Handler {
	t.Helper()
	r, err := dataroot.Init(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	return New(Options{Root: r, Config: cfg, ViewerPort: 8780})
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
	h := newServer(t, cfg)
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
		t.Errorf("features = %v: this build serves none of pairing/uploads/memories yet", hb.Features)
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
	rec = get(t, newServer(t, cfg), "GET", "/api/v1/health", "dev.example.invalid:8781")
	json.Unmarshal(rec.Body.Bytes(), &hb)
	if hb.ViewerBaseURL != "https://example.invalid" {
		t.Errorf("configured viewer_base_url = %q", hb.ViewerBaseURL)
	}

	// The free-space reserve shows in available_bytes; above free space, nothing is accepted.
	cfg = dataroot.DefaultConfig()
	cfg.MinFreeGB = 1 << 30 // an exbibyte: never free
	rec = get(t, newServer(t, cfg), "GET", "/api/v1/health", "")
	json.Unmarshal(rec.Body.Bytes(), &hb)
	if hb.Uploads.Accepting || hb.Uploads.AvailableBytes != 0 {
		t.Errorf("full disk: uploads = %+v", hb.Uploads)
	}
}

func TestAPIErrorsAndForeignRoutes(t *testing.T) {
	h := newServer(t, dataroot.DefaultConfig())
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
