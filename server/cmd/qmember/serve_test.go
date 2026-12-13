package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
	"github.com/V1ct0reo/qmember/server/internal/testmedia"
)

// findMemory returns the directory and sidecar of the memory with slug s.
func findMemory(t *testing.T, data, s string) *sidecar.Memory {
	t.Helper()
	r, err := dataroot.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	mems, _, err := sidecar.Scan(r)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range mems {
		if m.Slug == s {
			return m
		}
	}
	t.Fatalf("no memory with slug %s", s)
	return nil
}

// removeMemory writes link_state removed into the sidecar, the system of
// record, exactly as the admin's removal will (sidecar first, ADR 0005).
func removeMemory(t *testing.T, data, s string) {
	t.Helper()
	r, _ := dataroot.Open(data)
	m := findMemory(t, data, s)
	m.LinkState = sidecar.LinkState{State: sidecar.StateRemoved, ChangedAt: "2026-12-13T11:00:00+01:00", NoticeText: "This memory was removed by the family."}
	if err := sidecar.Write(r, m); err != nil {
		t.Fatal(err)
	}
}

// ROADMAP M1 acceptance (ADR 0009): the admin listener refuses to start
// without an explicit bind address, and the process exits non-zero before
// binding anything.
func TestAdminFailsClosed(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")

	// As a real process: no admin address anywhere → exit 1, nothing listens.
	p := startQmember(t, nil, "serve", "--plane=admin", "--data", data)
	if code := p.waitExit(); code != 1 {
		t.Fatalf("exit = %d, want 1:\n%s", code, p.log())
	}
	mustContain(t, p.log(), "fail-closed")
	if strings.Contains(p.log(), "msg=listening") {
		t.Fatal("something listened")
	}

	// --plane=all fails closed too, and its viewer never starts.
	p = startQmember(t, nil, "serve", "--plane=all", "--data", data, "--viewer-listen", "127.0.0.1:0")
	if code := p.waitExit(); code != 1 || strings.Contains(p.log(), "msg=listening") {
		t.Fatalf("--plane=all without an admin address: exit %d\n%s", code, p.log())
	}

	// Each refused address runs as a real process with the bounded wait, so
	// a regression fails within waitExit's limit instead of binding the
	// address and serving until the whole test binary times out. The reason
	// is checked too: a public address would also exit 1 if the check were
	// gone, only later, with "cannot bind".
	refused := func(what, reason string, args ...string) {
		t.Helper()
		p := startQmember(t, nil, append([]string{"serve", "--plane=admin", "--data", data}, args...)...)
		code := p.waitExit()
		out := p.log()
		if code != 1 || !strings.Contains(out, reason) || strings.Contains(out, "msg=listening") || strings.Contains(out, "cannot bind") {
			t.Errorf("%s: exit %d, want 1 with %q before binding:\n%s", what, code, reason, out)
		}
	}
	for _, c := range []struct{ addr, reason string }{
		{"0.0.0.0:0", "is a wildcard"},
		{"[::]:0", "is a wildcard"},
		{":0", "a wildcard bind is never allowed"},
		{"8.8.8.8:0", "is not a private address"},
		{"[2001:db8::1]:0", "is not a private address"},
		{"localhost:0", "must be an IP address, not a name"},
	} {
		refused("--admin-listen "+c.addr, c.reason, "--admin-listen", c.addr)
	}
	// One refused address among good ones refuses them all.
	refused("--admin-listen 127.0.0.1:0,0.0.0.0:0", "is a wildcard", "--admin-listen", "127.0.0.1:0,0.0.0.0:0")
	// A wildcard in the config file is refused the same way.
	if err := os.WriteFile(filepath.Join(data, "config", "config.toml"), []byte(`admin_listen = ["0.0.0.0:0"]`+"\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	refused("config wildcard", "is a wildcard")
}

// ROADMAP M1 acceptance (ADR 0009): with --plane=viewer and --plane=admin as
// separate processes, a stopped admin keeps the viewer serving, and a removal
// written to the sidecar stops viewer bytes on the next request.
func TestSplitPlanes(t *testing.T) {
	tmp := t.TempDir()
	data := filepath.Join(tmp, "data")
	clip := testmedia.Video(t, tmp, "clip.mp4")
	clipBytes, _ := os.ReadFile(clip)
	s := importClip(t, data, clip, "--recorded-at", "2026-12-12T15:04:12+01:00")
	if !strings.HasPrefix(s, "20261212-") {
		t.Fatalf("slug %s", s)
	}

	admin := startQmember(t, []string{"admin"}, "serve", "--plane=admin", "--data", data, "--admin-listen", "127.0.0.1:0", "--viewer-listen", "127.0.0.1:0")
	viewer := startQmember(t, []string{"viewer"}, "serve", "--plane=viewer", "--data", data, "--viewer-listen", "127.0.0.1:0")
	admin.waitReady()
	viewer.waitReady()
	va, aa := viewer.addr("viewer"), admin.addr("admin")

	// The planes don't share routes.
	if resp, _ := httpGet(t, url(aa, "/api/v1/health")); resp.StatusCode != 200 {
		t.Fatalf("admin health = %d", resp.StatusCode)
	}
	if resp, _ := httpGet(t, url(aa, "/m/"+s)); resp.StatusCode != 404 {
		t.Fatalf("admin serves /m/: %d", resp.StatusCode)
	}
	if resp, _ := httpGet(t, url(va, "/api/v1/health")); resp.StatusCode != 404 {
		t.Fatalf("viewer serves /api/: %d", resp.StatusCode)
	}

	key := strings.ReplaceAll(s, "-", "")
	resp, b := httpGet(t, url(va, "/M/"+key+"/MEDIA"), "Range", "bytes=0-99")
	if resp.StatusCode != 206 || !bytes.Equal(b, clipBytes[:100]) {
		t.Fatalf("viewer range = %d", resp.StatusCode)
	}

	// Stop the admin plane: the viewer keeps serving.
	admin.stop()
	if code := admin.waitExit(); code != 0 {
		t.Fatalf("admin exit = %d\n%s", code, admin.log())
	}
	resp, b = httpGet(t, url(va, "/m/"+s+"/media"))
	if resp.StatusCode != 200 || !bytes.Equal(b, clipBytes) {
		t.Fatalf("viewer after admin stop = %d", resp.StatusCode)
	}
	if resp, _ := httpGet(t, url(va, "/m/"+s)); resp.StatusCode != 200 {
		t.Fatalf("page after admin stop = %d", resp.StatusCode)
	}

	// A memory added after the viewer started is found without a restart.
	clip2 := testmedia.AudioM4A(t, tmp, "later.m4a")
	s2 := importClip(t, data, clip2, "--precision", "unknown")
	if resp, _ := httpGet(t, url(va, "/m/"+s2+"/media")); resp.StatusCode != 200 {
		t.Fatalf("later memory = %d", resp.StatusCode)
	}

	// The removal reaches the sidecar; the viewer's next request gets no bytes.
	removeMemory(t, data, s)
	resp, b = httpGet(t, url(va, "/m/"+s+"/media"), "Range", "bytes=0-99")
	if resp.StatusCode != 410 || bytes.Contains(b, clipBytes[:32]) {
		t.Fatalf("media after removal = %d", resp.StatusCode)
	}
	if resp, _ := httpGet(t, url(va, "/m/"+s+"/original")); resp.StatusCode != 410 {
		t.Fatalf("original after removal = %d", resp.StatusCode)
	}
	if resp, b := httpGet(t, url(va, "/m/"+s)); resp.StatusCode != 410 || !strings.Contains(string(b), "removed by the family") {
		t.Fatalf("page after removal = %d", resp.StatusCode)
	}
	if strings.Contains(viewer.log(), s) || strings.Contains(viewer.log(), key) {
		t.Fatalf("the viewer logged a slug:\n%s", viewer.log())
	}
}

func copyTree(t *testing.T, src, dst string, keep func(rel string) bool) {
	t.Helper()
	err := filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if rel != "." && !keep(filepath.ToSlash(rel)) {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o750)
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o640)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func listTree(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil {
			rel, _ := filepath.Rel(root, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// ROADMAP M1 acceptance (ADR 0009, ADR 0022 §1): a data root holding only
// sidecars and media, copied to a different path, served by
// `serve --viewer-only`, resolves a slug with the right bytes and link
// state, from a read-only copy, writing nothing.
func TestColdStartViewerOnly(t *testing.T) {
	tmp := t.TempDir()
	data := filepath.Join(tmp, "data")
	video := testmedia.Video(t, tmp, "clip.mp4")
	audio := testmedia.AudioWAV(t, tmp, "tape.wav")
	videoBytes, _ := os.ReadFile(video)
	sv := importClip(t, data, video, "--recorded-at", "1987-06-01T00:00:00+02:00", "--precision", "month", "--title", "Cassette 1987, side A")
	sa := importClip(t, data, audio, "--precision", "unknown")
	removeMemory(t, data, sa)
	if !strings.HasPrefix(sv, "19870600-") || !strings.HasPrefix(sa, "00000000-") {
		t.Fatalf("slugs %s %s", sv, sa)
	}

	// Only media/ (originals + sidecars) travels; no db, no config, no INDEX.csv.
	other := filepath.Join(t.TempDir(), "elsewhere", "archive copy")
	copyTree(t, data, other, func(rel string) bool { return rel == "media" || strings.HasPrefix(rel, "media/") })
	before := listTree(t, other)
	filepath.WalkDir(other, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			os.Chmod(p, 0o555)
		}
		return nil
	})
	t.Cleanup(func() {
		filepath.WalkDir(other, func(p string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				os.Chmod(p, 0o750)
			}
			return nil
		})
	})

	v := startQmember(t, []string{"viewer"}, "serve", "--viewer-only", "--data", other, "--viewer-listen", "127.0.0.1:0")
	v.waitReady()
	va := v.addr("viewer")

	resp, b := httpGet(t, url(va, "/m/"+sv+"/media"))
	if resp.StatusCode != 200 || !bytes.Equal(b, videoBytes) || resp.Header.Get("Content-Type") != "video/mp4" {
		t.Fatalf("cold start media = %d (%d bytes)", resp.StatusCode, len(b))
	}
	resp, b = httpGet(t, url(va, "/M/"+strings.ToLower(strings.ReplaceAll(sv, "-", ""))+"/media"), "Range", "bytes=10-19")
	if resp.StatusCode != 206 || !bytes.Equal(b, videoBytes[10:20]) {
		t.Fatalf("cold start range = %d", resp.StatusCode)
	}
	if resp, b := httpGet(t, url(va, "/m/"+sv)); resp.StatusCode != 200 || !strings.Contains(string(b), "Cassette 1987, side A") || !strings.Contains(string(b), "June 1987") {
		t.Fatalf("cold start page = %d", resp.StatusCode)
	}
	if resp, _ := httpGet(t, url(va, "/m/"+sa+"/media")); resp.StatusCode != 410 {
		t.Fatalf("removed memory after cold start = %d", resp.StatusCode)
	}
	if resp, _ := httpGet(t, url(va, "/m/"+sa)); resp.StatusCode != 410 {
		t.Fatalf("removed page after cold start = %d", resp.StatusCode)
	}
	if after := listTree(t, other); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Fatalf("--viewer-only changed the data root:\nbefore %v\nafter  %v", before, after)
	}
}

// ROADMAP M1 acceptance (ADR 0022 §1): no absolute path anywhere in a
// generated data root: sidecars, INDEX.csv, the SQLite index, config.
func TestNoAbsolutePathsInDataRoot(t *testing.T) {
	tmp := t.TempDir()
	data := filepath.Join(tmp, "data")
	clips := filepath.Join(t.TempDir(), "clips")
	os.MkdirAll(clips, 0o750)
	importClip(t, data, testmedia.Video(t, clips, "VID_20261212_150412.mp4"), "--title", "A title, with a comma")
	importClip(t, data, testmedia.AudioFLAC(t, clips, "tape.flac"), "--precision", "unknown")
	if _, errOut, code := runCLI(t, "reindex", "--data", data); code != 0 {
		t.Fatalf("reindex: %s", errOut)
	}
	// A dev session: both planes start (rewriting INDEX.csv, opening the
	// index) and the app's playback path works from health's viewer_base_url.
	p := startQmember(t, []string{"viewer", "admin"}, "serve", "--plane=all", "--data", data,
		"--viewer-listen", "127.0.0.1:0", "--admin-listen", "127.0.0.1:0")
	p.waitReady()
	mustContain(t, p.log(), "development only")
	resp, b := httpGet(t, url(p.addr("admin"), "/api/v1/health"))
	var health struct {
		ViewerBaseURL string `json:"viewer_base_url"`
	}
	if resp.StatusCode != 200 || json.Unmarshal(b, &health) != nil || health.ViewerBaseURL != "http://"+p.addr("viewer") {
		t.Fatalf("health = %d %s (viewer on %s)", resp.StatusCode, b, p.addr("viewer"))
	}
	r, _ := dataroot.Open(data)
	mems, _, _ := sidecar.Scan(r)
	if resp, _ := httpGet(t, health.ViewerBaseURL+"/m/"+mems[0].Slug+"/media"); resp.StatusCode != 200 {
		t.Fatalf("playback via viewer_base_url = %d", resp.StatusCode)
	}
	p.stop()
	if code := p.waitExit(); code != 0 {
		t.Fatalf("exit %d", code)
	}

	absData, _ := filepath.Abs(data)
	cwd, _ := os.Getwd()
	forbidden := []string{absData, tmp, clips, cwd, os.TempDir()}
	if home, err := os.UserHomeDir(); err == nil && len(home) > 1 {
		forbidden = append(forbidden, home)
	}
	checked := 0
	err := filepath.WalkDir(data, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(data, p)
		rel = filepath.ToSlash(rel)
		// The transient exceptions of sidecar-schema §6 rule 1.
		if rel == "var/incoming" || rel == "var/log" {
			return filepath.SkipDir
		}
		if d.IsDir() || strings.HasPrefix(filepath.Base(p), "original.") {
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		checked++
		for _, f := range forbidden {
			if bytes.Contains(b, []byte(f)) {
				t.Errorf("%s contains the host path %q", rel, f)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Sidecars, config.toml, INDEX.csv and the database were all looked at.
	if checked < 5 {
		t.Fatalf("only %d files checked", checked)
	}
	for _, m := range mems {
		if err := dataroot.CheckRel(m.OriginalFile); err != nil {
			t.Error(err)
		}
	}
	csv, _ := os.ReadFile(filepath.Join(data, "INDEX.csv"))
	mustContain(t, string(csv), `"A title, with a comma"`)
	if _, err := os.Stat(filepath.Join(data, "db", "qmember.db")); err != nil {
		t.Fatal("the index was not part of the check")
	}
}

func TestImportCLI(t *testing.T) {
	tmp := t.TempDir()
	data := filepath.Join(tmp, "data")
	clip := testmedia.Video(t, tmp, "clip.mp4")
	noReserve(t, data)

	// Flags before or after the file.
	out, errOut, code := runCLI(t, "import", "--data", data, "--recorded-at", "2026-12-12", clip)
	if code != 0 {
		t.Fatalf("import: %s", errOut)
	}
	m := createdRe.FindStringSubmatch(out)
	if m == nil || m[1] != "created" || !strings.HasPrefix(m[2], "20261212-") || !slug.Valid(m[2]) {
		t.Fatalf("output:\n%s", out)
	}
	mem := findMemory(t, data, m[2])
	if mem.RecordedAtPrecision != "day" || !strings.HasPrefix(*mem.RecordedAt, "2026-12-12T00:00:00") {
		t.Fatalf("date-only --recorded-at: %s %s", *mem.RecordedAt, mem.RecordedAtPrecision)
	}
	out, _, code = runCLI(t, "import", clip, "--data", data)
	if code != 0 || !strings.Contains(out, "exists (same SHA-256) "+m[2]) {
		t.Fatalf("duplicate import:\n%s", out)
	}

	garbage := testmedia.Garbage(t, tmp, "page.mp4")
	_, errOut, code = runCLI(t, "import", garbage, "--data", data)
	if code != 1 || !strings.Contains(errOut, "unrecognised") {
		t.Fatalf("garbage import: %d %s", code, errOut)
	}
	for _, args := range [][]string{
		{"import", clip, "--data", data, "--precision", "fortnight"},
		{"import", clip, "--data", data, "--precision", "unknown", "--recorded-at", "2026-12-12"},
		{"import", clip, "--data", data, "--precision", "month"},
		{"import", clip, "--data", data, "--recorded-at", "yesterday"},
		{"import", "--data", data},
		{"import", clip},
	} {
		if _, _, code := runCLI(t, args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
	if out, _, code := runCLI(t, "version"); code != 0 || !strings.HasPrefix(out, "qmember ") || !strings.Contains(out, "api v1") {
		t.Fatalf("version: %d %s", code, out)
	}
	if _, _, code := runCLI(t, "frobnicate"); code != 2 {
		t.Fatal("unknown command must exit 2")
	}
}
