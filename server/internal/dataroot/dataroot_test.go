package dataroot

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInitCreatesM1Layout(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	r, err := Init(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{ConfigDir, MediaDir, DBDir, IncomingDir} {
		fi, err := os.Stat(r.Abs(d))
		if err != nil || !fi.IsDir() {
			t.Errorf("%s missing: %v", d, err)
		}
	}
	cfg, err := LoadConfig(r)
	if err != nil {
		t.Fatalf("default config.toml does not parse: %v", err)
	}
	if len(cfg.AdminListen) != 0 {
		t.Errorf("the default config must not name an admin address, got %v", cfg.AdminListen)
	}
	if cfg.MinFreeGB != 15 || cfg.MaxUploadGB != 16 || cfg.Transcode != "off" {
		t.Errorf("unexpected defaults: %+v", cfg)
	}
	if got := cfg.ViewerListen; len(got) != 1 || got[0] != "127.0.0.1:8780" {
		t.Errorf("viewer_listen = %v", got)
	}

	// Init again keeps an edited config.
	if err := os.WriteFile(r.Abs(ConfigFile), []byte("min_free_gb = 3\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := Init(dir); err != nil {
		t.Fatal(err)
	}
	cfg, err = LoadConfig(r)
	if err != nil || cfg.MinFreeGB != 3 || cfg.MaxUploadGB != 16 {
		t.Fatalf("edited config lost or defaults not merged: %+v, %v", cfg, err)
	}
	// Nothing M2/M3 is created in M1.
	for _, d := range []string{"derived", "groups", "labels", "app-updates", "var/snapshots"} {
		if _, err := os.Stat(r.Abs(d)); err == nil {
			t.Errorf("%s should not exist in M1", d)
		}
	}
}

func TestConfigRejectsUnknownKeysAndDataDir(t *testing.T) {
	if _, err := ParseConfig([]byte(`admn_listen = ["127.0.0.1:1"]`)); err == nil {
		t.Fatal("a typo'd key must be an error")
	}
	_, err := ParseConfig([]byte(`data_dir = "/srv/qmember"`))
	if err == nil || !strings.Contains(err.Error(), "--data") {
		t.Fatalf("data_dir must be refused with a hint, got %v", err)
	}
	if _, err := ParseConfig([]byte(`transcode = "fast"`)); err == nil {
		t.Fatal("unknown transcode mode must be an error")
	}
	if _, err := ParseConfig([]byte(`viewer_base_url = "http://dev.example.invalid:8780/"`)); err == nil {
		t.Fatal("a trailing slash on viewer_base_url must be an error")
	}
	cfg, err := ParseConfig([]byte(`viewer_base_url = "http://dev.example.invalid:8780"`))
	if err != nil || cfg.ViewerBaseURL != "http://dev.example.invalid:8780" {
		t.Fatalf("valid viewer_base_url refused: %v", err)
	}
}

func TestWriteFileAtomic(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "memory.json")
	if err := WriteFileAtomic(p, []byte("one")); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(p, []byte("two")); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(p)
	if err != nil || string(b) != "two" {
		t.Fatalf("got %q, %v", b, err)
	}
	if _, err := os.Stat(p + TmpSuffix); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the .tmp file must be gone after a successful write")
	}
	// A failing rename (target is a directory) leaves the old content and no tmp.
	d := filepath.Join(dir, "adir")
	if err := os.Mkdir(d, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(d, "x"), nil, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := WriteFileAtomic(d, []byte("x")); err == nil {
		t.Fatal("renaming over a non-empty directory must fail")
	}
	if _, err := os.Stat(d + TmpSuffix); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("the .tmp file must be removed after a failed write")
	}
}

func TestCheckRel(t *testing.T) {
	good := []string{"media/2026/12/01M9NB4PXRV8N2QK4R7T1W9XAB/original.mp4", "INDEX.csv"}
	for _, p := range good {
		if err := CheckRel(p); err != nil {
			t.Errorf("CheckRel(%q): %v", p, err)
		}
	}
	bad := []string{"", "/srv/qmember/media/x", "media/../etc", "./media", "media//x", "media/x/", `media\x`, "C:/x"}
	for _, p := range bad {
		if err := CheckRel(p); err == nil {
			t.Errorf("CheckRel(%q) accepted", p)
		}
	}
}

func TestMemoryDirUsesUTCMonthOfULIDTime(t *testing.T) {
	// 2026-12-31 23:30 in -05:00 is 2027-01-01 04:30 UTC.
	tm := time.Date(2026, 12, 31, 23, 30, 0, 0, time.FixedZone("", -5*3600))
	if got := MemoryDir("01ABC", tm); got != "media/2027/01/01ABC" {
		t.Fatalf("MemoryDir = %s", got)
	}
}

func TestFreeSpaceGuard(t *testing.T) {
	r, err := Init(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := freeBytesFunc
	defer func() { freeBytesFunc = old }()
	freeBytesFunc = func(string) (int64, error) { return 20 * GiB, nil }

	avail, err := r.AvailableBytes(15 * GiB)
	if err != nil || avail != 5*GiB {
		t.Fatalf("AvailableBytes = %d, %v", avail, err)
	}
	if err := r.CheckSpace(5*GiB, 15*GiB); err != nil {
		t.Fatalf("exactly the available amount must pass: %v", err)
	}
	err = r.CheckSpace(5*GiB+1, 15*GiB)
	var se *SpaceError
	if !errors.Is(err, ErrInsufficientStorage) || !errors.As(err, &se) || se.Available != 5*GiB {
		t.Fatalf("CheckSpace over the limit = %v", err)
	}
	freeBytesFunc = func(string) (int64, error) { return 10 * GiB, nil }
	if avail, _ := r.AvailableBytes(15 * GiB); avail != 0 {
		t.Fatalf("available must clamp at 0, got %d", avail)
	}

	// The real statfs works on the test filesystem.
	freeBytesFunc = old
	if free, err := r.FreeBytes(); err != nil || free <= 0 {
		t.Fatalf("FreeBytes = %d, %v", free, err)
	}
}

// admin_base_url and invite_app_scheme (api.md §3.11): syntax only here;
// which hosts an invite may name is the admin plane's check.
func TestConfigInviteKeys(t *testing.T) {
	cfg, err := ParseConfig(nil)
	if err != nil || cfg.AdminBaseURL != "" || cfg.InviteAppScheme != "qmember-dev" {
		t.Fatalf("defaults = %+v %v", cfg, err)
	}
	cfg, err = ParseConfig([]byte(DefaultConfigTOML))
	if err != nil || cfg.InviteAppScheme != "qmember-dev" {
		t.Fatalf("the default config.toml = %+v %v", cfg, err)
	}
	cfg, err = ParseConfig([]byte("admin_base_url = \"http://box.lan:8781\"\ninvite_app_scheme = \"qmember\""))
	if err != nil || cfg.AdminBaseURL != "http://box.lan:8781" || cfg.InviteAppScheme != "qmember" {
		t.Fatalf("valid keys = %+v %v", cfg, err)
	}
	for _, bad := range []string{
		`admin_base_url = "box.lan:8781"`,
		`admin_base_url = "http://box.lan:8781/"`,
		`admin_base_url = "http://box.lan:8781/admin"`,
		`admin_base_url = "ftp://box.lan"`,
		`admin_base_url = "http://user@box.lan:8781"`,
		`admin_base_url = "http://box.lan:8781?x=1"`,
		`invite_app_scheme = ""`,
		`invite_app_scheme = "http"`,
		`invite_app_scheme = "Qmember"`,
		`invite_app_scheme = "qmember://"`,
	} {
		if _, err := ParseConfig([]byte(bad)); err == nil {
			t.Errorf("%s accepted", bad)
		}
	}
}

// The processing service gets the family's pictures: only an address nobody
// else can answer at is accepted.
func TestAIURL(t *testing.T) {
	for _, ok := range []string{"", "http://127.0.0.1:8795", "http://[::1]:8795", "http://192.168.1.5:8795", "http://100.64.0.10:8795", "https://10.0.0.2:443"} {
		if _, err := ParseConfig([]byte("ai_url = \"" + ok + "\"\n")); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"http://8.8.8.8:8795", "http://example.invalid:8795", "http://localhost:8795", "http://127.0.0.1", "http://127.0.0.1:8795/x", "ftp://127.0.0.1:1", "http://a:b@127.0.0.1:8795", "http://0.0.0.0:8795"} {
		if _, err := ParseConfig([]byte("ai_url = \"" + bad + "\"\n")); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
