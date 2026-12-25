package viewer

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/time/rate"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/index"
	"github.com/V1ct0reo/qmember/server/internal/linkstate"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
)

// The ADR 0003 vector and the sidecar-schema worked example's IDs.
const (
	slugA = "20261212-7Q2M9XHP4RT0M"
	idA   = "01M9NB4PXRV8N2QK4R7T1W9XAB"
	slugB = "19870600-4K8D2W5NB3XG4"
	idB   = "01M9QATDR5B4C6D8E2F1G3H5J7"
)

type fixture struct {
	root  *dataroot.Root
	h     http.Handler
	bytes map[string][]byte // id → original bytes
	mems  map[string]*sidecar.Memory
}

func strp(s string) *string { return &s }

func newFixture(t *testing.T, opts ...func(*Options)) *fixture {
	t.Helper()
	r, err := dataroot.Init(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{root: r, bytes: map[string][]byte{}, mems: map[string]*sidecar.Memory{}}
	f.add(t, idA, slugA, "video", "video/mp4", "mp4", "Grandpa tells the 1963 winter story", 4096)
	f.add(t, idB, slugB, "audio", "audio/mp4", "m4a", "", 1500)
	f.mems[idB].RecordedAt, f.mems[idB].RecordedAtPrecision = strp("1987-06-01T00:00:00+02:00"), "month"
	if err := sidecar.Write(r, f.mems[idB]); err != nil {
		t.Fatal(err)
	}
	loc, err := linkstate.NewScanLocator(r)
	if err != nil {
		t.Fatal(err)
	}
	loc.MinRescan = 0
	o := Options{Root: r, Locator: loc, MissRate: rate.Inf}
	for _, fn := range opts {
		fn(&o)
	}
	if f.h, err = New(o); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *fixture) add(t *testing.T, id, s, kind, ctype, ext, title string, size int) {
	t.Helper()
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i*7 + len(id))
	}
	sum := sha256.Sum256(data)
	dir := "media/2026/12/" + id
	m := &sidecar.Memory{
		Schema: sidecar.SchemaMemoryV1, ID: id, Slug: s, SHA256: hex.EncodeToString(sum[:]),
		OriginalFile: dir + "/original." + ext, OriginalFilename: "PRIVATE_client_name." + ext,
		Kind: kind, ContentType: ctype, ProbedContainer: "mp4/none/aac", SizeBytes: int64(size),
		Title: title, Note: "Recorded in the garden.", RecordedAt: strp("2026-12-12T15:04:12+01:00"),
		RecordedAtPrecision: "exact", OwnerNote: "PRIVATE owner note", Source: "PRIVATE source",
		IngestedAt: "2026-12-12T15:40:03+01:00", UploadedBy: "owner", Groups: []string{},
		People: []string{"Grandpa", "Grandma"}, Place: "Grandma's garden",
		LinkState: sidecar.LinkState{State: "active", ChangedAt: "2026-12-12T15:40:03+01:00"},
	}
	if err := dataroot.MkdirAllSynced(f.root.Abs(dir)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.root.Abs(m.OriginalFile), data, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := sidecar.Write(f.root, m); err != nil {
		t.Fatal(err)
	}
	f.bytes[id], f.mems[id] = data, m
}

// picture gives a memory its still pictures: any bytes will do here.
func (f *fixture) picture(t *testing.T, id string) {
	t.Helper()
	m := f.mems[id]
	m.Poster = &sidecar.Poster{Status: sidecar.PosterDone, Width: 40, Height: 30, Attempts: 1}
	if err := dataroot.MkdirAllSynced(f.root.Abs(m.DerivedDir())); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{sidecar.PosterFile, sidecar.ThumbFile} {
		if err := os.WriteFile(f.root.Abs(m.DerivedDir()+"/"+name), []byte("picture "+name+" of "+id), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	if err := sidecar.Write(f.root, m); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) setState(t *testing.T, id, state, notice string) {
	t.Helper()
	m := f.mems[id]
	m.LinkState = sidecar.LinkState{State: state, ChangedAt: "2026-12-13T11:00:00+01:00", NoticeText: notice}
	if err := sidecar.Write(f.root, m); err != nil {
		t.Fatal(err)
	}
}

func (f *fixture) do(t *testing.T, method, target string, hdr ...string) *http.Response {
	t.Helper()
	req := httptest.NewRequest(method, target, nil)
	req.RemoteAddr = "192.0.2.1:1234"
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	return rec.Result()
}

func body(t *testing.T, resp *http.Response) string {
	t.Helper()
	b, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// ROADMAP M1 acceptance (ADR 0003): GET /M/<UPPERCASE-SLUG> resolves
// identically to lowercase, with and without the hyphen, for every route.
func TestUppercaseHyphenlessRouting(t *testing.T) {
	f := newFixture(t)
	variants := []string{
		"/m/20261212-7Q2M9XHP4RT0M",
		"/M/20261212-7Q2M9XHP4RT0M",
		"/m/20261212-7q2m9xhp4rt0m",
		"/M/202612127Q2M9XHP4RT0M",
		"/m/202612127q2m9xhp4rt0m",
		"/M/2O26I2I2-7Q2M9XHP4RT0M/", // api.md §4.1: look-alikes and one trailing slash
		"/m/20261212%2D7Q2M9XHP4RT0M",
		"/m/20261212%207Q2M9XHP4RT0M",
	}
	for _, sub := range []string{"", "/media", "/original", "/MEDIA", "/Original/"} {
		var want string
		for i, v := range variants {
			target := strings.TrimSuffix(v, "/") + sub
			if sub == "" {
				target = v
			}
			resp := f.do(t, "GET", target)
			got := body(t, resp)
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("GET %s = %d", target, resp.StatusCode)
			}
			if i == 0 {
				want = got
			} else if got != want {
				t.Errorf("GET %s differs from %s", target, variants[0]+sub)
			}
		}
	}
	// Pages and redirects emit the canonical form only.
	page := body(t, f.do(t, "GET", "/M/202612127q2m9xhp4rt0m"))
	if !strings.Contains(page, `src="/m/20261212-7Q2M9XHP4RT0M/media"`) || !strings.Contains(page, `href="/m/20261212-7Q2M9XHP4RT0M/original"`) {
		t.Fatalf("page does not use canonical URLs:\n%s", page)
	}
}

func TestMediaRangeRequests(t *testing.T) {
	f := newFixture(t)
	data := f.bytes[idA]
	etag := `"` + f.mems[idA].SHA256 + `"`

	resp := f.do(t, "GET", "/m/"+slugA+"/media")
	if got := body(t, resp); resp.StatusCode != 200 || got != string(data) {
		t.Fatalf("full GET = %d, %d bytes", resp.StatusCode, len(got))
	}
	h := resp.Header
	for k, want := range map[string]string{
		"Content-Type":   "video/mp4",
		"Accept-Ranges":  "bytes",
		"ETag":           etag,
		"Cache-Control":  "private, no-cache",
		"Content-Length": "4096",
	} {
		if h.Get(k) != want {
			t.Errorf("%s = %q, want %q", k, h.Get(k), want)
		}
	}
	if h.Get("Content-Disposition") != "" {
		t.Error("/media must play inline")
	}

	resp = f.do(t, "GET", "/m/"+slugA+"/media", "Range", "bytes=100-199")
	if got := body(t, resp); resp.StatusCode != 206 || got != string(data[100:200]) || resp.Header.Get("Content-Range") != "bytes 100-199/4096" {
		t.Fatalf("range = %d %q", resp.StatusCode, resp.Header.Get("Content-Range"))
	}
	resp = f.do(t, "GET", "/m/"+slugA+"/media", "Range", "bytes=-10")
	if got := body(t, resp); resp.StatusCode != 206 || got != string(data[4086:]) {
		t.Fatalf("suffix range = %d", resp.StatusCode)
	}
	resp = f.do(t, "GET", "/m/"+slugA+"/media", "Range", "bytes=5000-6000")
	if resp.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		t.Fatalf("unsatisfiable range = %d", resp.StatusCode)
	}
	resp = f.do(t, "GET", "/m/"+slugA+"/media", "Range", "bytes=0-9", "If-Range", etag)
	if resp.StatusCode != 206 {
		t.Fatalf("If-Range with the current ETag = %d", resp.StatusCode)
	}
	resp = f.do(t, "GET", "/m/"+slugA+"/media", "Range", "bytes=0-9", "If-Range", `"stale"`)
	if resp.StatusCode != 200 {
		t.Fatalf("If-Range with a stale ETag = %d, want the full 200", resp.StatusCode)
	}
	resp = f.do(t, "GET", "/m/"+slugA+"/media", "If-None-Match", etag)
	if resp.StatusCode != http.StatusNotModified {
		t.Fatalf("If-None-Match = %d", resp.StatusCode)
	}
	resp = f.do(t, "HEAD", "/m/"+slugA+"/media")
	if got := body(t, resp); resp.StatusCode != 200 || got != "" || resp.Header.Get("Content-Length") != "4096" {
		t.Fatalf("HEAD = %d, body %d bytes, length %s", resp.StatusCode, len(got), resp.Header.Get("Content-Length"))
	}
}

func TestOriginalIsAttachmentNamedBySlug(t *testing.T) {
	f := newFixture(t)
	resp := f.do(t, "GET", "/m/"+strings.ToLower(slugB)+"/original", "Range", "bytes=0-0")
	if resp.StatusCode != 206 {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Disposition"); got != `attachment; filename="19870600-4K8D2W5NB3XG4.m4a"` {
		t.Fatalf("Content-Disposition = %q", got)
	}
	if resp.Header.Get("Content-Type") != "audio/mp4" {
		t.Fatal("type must come from the sidecar")
	}
}

// sidecar-schema §1.2, §4: only a memory whose kind and content_type are an
// inline whitelist row is served inline. A kind this version doesn't know
// (here a "hologram" whose sidecar claims text/html) is never served by
// /media and is offered as a download only, under a neutral type.
func TestMediaServesOnlyWhitelistedTypesInline(t *testing.T) {
	const id = "01M9QB0000000000000000000B"
	s, err := slug.FromParts("20261212", "HTM1HTM1HTM1")
	if err != nil {
		t.Fatal(err)
	}
	f := newFixture(t, func(o *Options) { o.MissRate = rate.Every(1e12); o.MissBurst = 1 })
	f.add(t, id, s, "hologram", "text/html", "html", "Not a video", 300)
	data := f.bytes[id]

	for i := 0; i < 3; i++ { // a hit, not a miss: never rate-limited
		for _, method := range []string{"GET", "HEAD"} {
			resp := f.do(t, method, "/m/"+s+"/media", "Range", "bytes=0-99")
			b := body(t, resp)
			if resp.StatusCode != http.StatusNotFound || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") ||
				resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("ETag") != "" || resp.Header.Get("Accept-Ranges") != "" {
				t.Fatalf("%s /media of an unknown kind = %d %v", method, resp.StatusCode, resp.Header)
			}
			if strings.Contains(b, string(data[:16])) || len(b) > 64 {
				t.Fatalf("%s /media of an unknown kind: body %q", method, b)
			}
		}
	}
	resp := f.do(t, "GET", "/m/"+strings.ToLower(s)+"/original")
	if b := body(t, resp); resp.StatusCode != 200 || b != string(data) {
		t.Fatalf("/original of an unknown kind = %d", resp.StatusCode)
	}
	if got := resp.Header.Get("Content-Disposition"); got != `attachment; filename="`+s+`.html"` {
		t.Errorf("Content-Disposition = %q", got)
	}
	if got := resp.Header.Get("Content-Type"); got != "application/octet-stream" {
		t.Errorf("Content-Type = %q: a type off the whitelist is never served under its own name", got)
	}
	resp = f.do(t, "GET", "/m/"+s)
	page := body(t, resp)
	if resp.StatusCode != 200 || strings.Contains(page, "<video") || strings.Contains(page, "<audio") || strings.Contains(page, "/media") ||
		!strings.Contains(page, `href="/m/`+s+`/original"`) || !strings.Contains(page, "can't play") {
		t.Errorf("page of an unknown kind = %d:\n%s", resp.StatusCode, page)
	}
	// The whitelisted memories still play inline.
	for _, sl := range []string{slugA, slugB} {
		if resp := f.do(t, "GET", "/m/"+sl+"/media", "Range", "bytes=0-0"); resp.StatusCode != 206 || resp.Header.Get("Content-Disposition") != "" {
			t.Errorf("/media of %s = %d", sl, resp.StatusCode)
		}
	}
}

// The ADR 0007 link-state × route matrix for M1: page, media, original.
func TestLinkStateMatrix(t *testing.T) {
	f := newFixture(t)
	f.picture(t, idA)
	routes := []string{"", "/media", "/original", "/poster.jpg", "/thumb.jpg"}
	for _, r := range routes {
		if resp := f.do(t, "GET", "/m/"+slugA+r); resp.StatusCode != 200 {
			t.Fatalf("active %s = %d", r, resp.StatusCode)
		}
	}
	for _, state := range []string{"removed", "gated", "something-from-v1.9"} {
		f.setState(t, idA, state, "")
		for _, r := range routes {
			for _, method := range []string{"GET", "HEAD"} {
				resp := f.do(t, method, "/M/"+strings.ToLower(slugA)+r, "Range", "bytes=0-9")
				b := body(t, resp)
				if resp.StatusCode != http.StatusGone {
					t.Errorf("%s %s %s = %d, want 410", state, method, r, resp.StatusCode)
				}
				if strings.Contains(b, string(f.bytes[idA][:16])) {
					t.Errorf("%s %s leaked media bytes", state, r)
				}
				if r != "" && method == "GET" && (!strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") || len(b) > 64) {
					t.Errorf("%s %s: want a short text/plain body", state, r)
				}
				if resp.Header.Get("ETag") != "" || resp.Header.Get("Accept-Ranges") != "" {
					t.Errorf("%s %s: byte headers on a denial", state, r)
				}
			}
		}
		page := body(t, f.do(t, "GET", "/m/"+slugA))
		if strings.Contains(page, "<video") || strings.Contains(page, "/original") || strings.Contains(page, "/media") || !strings.Contains(page, DefaultNotice) {
			t.Errorf("%s page:\n%s", state, page)
		}
	}
	f.setState(t, idA, "removed", "Removed at the family's request.")
	if page := body(t, f.do(t, "GET", "/m/"+slugA)); !strings.Contains(page, "Removed at the family&#39;s request.") {
		t.Errorf("notice_text not shown:\n%s", page)
	}
	f.setState(t, idA, "active", "")
	if resp := f.do(t, "GET", "/m/"+slugA+"/media"); resp.StatusCode != 200 {
		t.Fatalf("restored = %d", resp.StatusCode)
	}
}

// The still pictures (api.md §4.9): served like media, and no picture is a
// plain 404 that costs no miss. The page shows a video's.
func TestPictures(t *testing.T) {
	f := newFixture(t, func(o *Options) { o.MissRate, o.MissBurst = rate.Every(3600e9), 1 })
	for i := 0; i < 4; i++ {
		if resp := f.do(t, "GET", "/m/"+slugA+"/poster.jpg"); resp.StatusCode != 404 || resp.Header.Get("ETag") != "" {
			t.Fatalf("no picture yet = %d", resp.StatusCode)
		}
	}
	if page := body(t, f.do(t, "GET", "/m/"+slugA)); strings.Contains(page, "poster") {
		t.Fatalf("a poster that doesn't exist is on the page:\n%s", page)
	}
	f.picture(t, idA)
	resp := f.do(t, "GET", "/M/"+strings.ToLower(slugA)+"/POSTER.JPG/")
	etag := resp.Header.Get("ETag")
	if b := body(t, resp); resp.StatusCode != 200 || b != "picture poster.jpg of "+idA || resp.Header.Get("Content-Type") != "image/jpeg" || etag == "" || resp.Header.Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("poster = %d %v %q", resp.StatusCode, resp.Header, b)
	}
	if resp := f.do(t, "GET", "/m/"+slugA+"/poster.jpg", "If-None-Match", etag); resp.StatusCode != 304 {
		t.Fatalf("revalidation = %d", resp.StatusCode)
	}
	if resp := f.do(t, "GET", "/m/"+slugA+"/thumb.jpg", "If-None-Match", etag); resp.StatusCode != 200 {
		t.Fatalf("the thumbnail has the poster's ETag: %d", resp.StatusCode)
	}
	if page := body(t, f.do(t, "GET", "/m/"+slugA)); !strings.Contains(page, `poster="/m/`+slugA+`/poster.jpg"`) {
		t.Fatalf("page:\n%s", page)
	}
	// Said to exist, but gone from the disk.
	os.RemoveAll(f.root.Abs("derived"))
	if resp := f.do(t, "GET", "/m/"+slugA+"/thumb.jpg"); resp.StatusCode != 404 {
		t.Fatalf("lost picture = %d", resp.StatusCode)
	}
}

// A removal written to the sidecar stops bytes on the very next request:
// the viewer caches no link state (ADR 0009).
func TestRemovalStopsBytesOnNextRequest(t *testing.T) {
	f := newFixture(t)
	if resp := f.do(t, "GET", "/m/"+slugA+"/media", "Range", "bytes=0-1"); resp.StatusCode != 206 {
		t.Fatalf("before = %d", resp.StatusCode)
	}
	f.setState(t, idA, "removed", "")
	if resp := f.do(t, "GET", "/m/"+slugA+"/media", "Range", "bytes=2-3"); resp.StatusCode != 410 {
		t.Fatalf("after removal = %d", resp.StatusCode)
	}
}

func TestMemoryPageShowsOnlyPublicFields(t *testing.T) {
	f := newFixture(t)
	resp := f.do(t, "GET", "/m/"+slugA)
	page := body(t, resp)
	for _, want := range []string{
		"<title>Grandpa tells the 1963 winter story</title>",
		`<video controls preload="metadata" src="/m/20261212-7Q2M9XHP4RT0M/media">`,
		"12 December 2026, 15:04", "Recorded in the garden.", "Grandpa, Grandma", "Grandma&#39;s garden",
		`<link rel="stylesheet" href="/static/style.css">`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("page lacks %q", want)
		}
	}
	for _, forbidden := range []string{"PRIVATE", "<script", "style=", "og:", "twitter:", "onload", idA, f.mems[idA].SHA256} {
		if strings.Contains(page, forbidden) {
			t.Errorf("page contains %q", forbidden)
		}
	}
	if resp.Header.Get("Cache-Control") != "no-store" || resp.Header.Get("Content-Type") != "text/html; charset=utf-8" {
		t.Errorf("headers: %v", resp.Header)
	}
	// Untitled: the date (at its precision) is the heading; audio uses <audio>.
	page = body(t, f.do(t, "GET", "/m/"+slugB))
	if !strings.Contains(page, "<h1>June 1987</h1>") || !strings.Contains(page, "<audio controls") {
		t.Errorf("untitled audio page:\n%s", page)
	}
}

func TestMissesAndMalformedCodes(t *testing.T) {
	f := newFixture(t)
	cases := []struct {
		path, want string
		status     int
	}{
		{"/m/20261212-7Q2M9XHP4RT0N", "looks mistyped", 404},   // bad check character
		{"/m/20261212-0000000000006", "Unknown code", 404},     // valid check, no memory
		{"/m/20261212-7Q2M9XHP4RT0", "Unknown code", 404},      // malformed: 20 symbols
		{"/m/hello", "Unknown code", 404},                      // malformed
		{"/m/" + strings.Repeat("A", 70), "Unknown code", 404}, // over 64 characters
		{"/m/20261212-0000000000006/media", "404 unknown code", 404},
		{"/m/hello/original", "404 unknown code", 404},
	}
	for _, c := range cases {
		resp := f.do(t, "GET", c.path)
		b := body(t, resp)
		if resp.StatusCode != c.status || !strings.Contains(b, c.want) {
			t.Errorf("GET %s = %d %q", c.path, resp.StatusCode, b)
		}
	}
	// Byte-route misses are plain text; page misses are friendly HTML with a
	// link to /c (no form: form-action is 'none' under /m/).
	resp := f.do(t, "GET", "/m/hello")
	b := body(t, resp)
	if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") || strings.Contains(b, "<form") || !strings.Contains(b, `href="/c"`) {
		t.Errorf("friendly miss page:\n%s", b)
	}
	if strings.Contains(b, "hello") {
		t.Error("the miss page must not echo the code")
	}
	// Unknown sub-routes and reserved prefixes are plain 404s.
	for _, p := range []string{"/m/" + slugA + "/poster.png", "/m/" + slugA + "/media/x", "/g/" + slugA + "/media", "/s/" + slugA, "/m", "/g"} {
		resp := f.do(t, "GET", p)
		if resp.StatusCode != 404 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") {
			t.Errorf("GET %s = %d %s", p, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
	}
}

// Interrupted ingests and unreadable sidecars never serve bytes.
func TestInterruptedAndBrokenNeverServe(t *testing.T) {
	f := newFixture(t)
	if err := os.Remove(f.root.Abs(f.mems[idB].Dir() + "/memory.json")); err != nil {
		t.Fatal(err)
	}
	if resp := f.do(t, "GET", "/m/"+slugB+"/media"); resp.StatusCode != 404 {
		t.Fatalf("interrupted ingest = %d", resp.StatusCode)
	}
	if err := os.WriteFile(f.root.Abs(f.mems[idA].Dir()+"/memory.json"), []byte(`{"schema":"qmember/memory/v2"}`), 0o640); err != nil {
		t.Fatal(err)
	}
	// The scan map still points at A's directory: the sidecar is unreadable.
	resp := f.do(t, "GET", "/m/"+slugA+"/media")
	if b := body(t, resp); resp.StatusCode != 500 || strings.Contains(b, string(f.bytes[idA][:16])) {
		t.Fatalf("unreadable sidecar = %d", resp.StatusCode)
	}
}

func TestTypedCodeRoute(t *testing.T) {
	f := newFixture(t)
	resp := f.do(t, "GET", "/c")
	if b := body(t, resp); resp.StatusCode != 200 || !strings.Contains(b, `<form method="get" action="/c"`) || !strings.Contains(b, `name="code"`) {
		t.Fatalf("/c = %d\n%s", resp.StatusCode, b)
	}
	for _, typed := range []string{"20261212-7Q2M9XHP4RT0M", "2o26l2i2 7q2m9xhp4rtom", "202612127Q2M9XHP4RT0M"} {
		resp := f.do(t, "GET", "/c?code="+strings.ReplaceAll(typed, " ", "+"))
		if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/m/20261212-7Q2M9XHP4RT0M" {
			t.Errorf("/c?code=%s = %d %s", typed, resp.StatusCode, resp.Header.Get("Location"))
		}
	}
	resp = f.do(t, "GET", "/c?code=20261212-7Q2M9XHP4RT0N")
	if b := body(t, resp); resp.StatusCode != 404 || !strings.Contains(b, "looks mistyped") || !strings.Contains(b, "<form") {
		t.Errorf("mistyped = %d\n%s", resp.StatusCode, b)
	}
	resp = f.do(t, "GET", "/c?code=nonsense")
	if b := body(t, resp); resp.StatusCode != 404 || !strings.Contains(b, "looks mistyped") {
		t.Errorf("malformed = %d", resp.StatusCode)
	}
	resp = f.do(t, "GET", "/c?code=20261212-0000000000006")
	if b := body(t, resp); resp.StatusCode != 404 || !strings.Contains(b, "Unknown code") {
		t.Errorf("unknown = %d", resp.StatusCode)
	}
	if b := body(t, f.do(t, "GET", "/c?code=20261212-0000000000006")); strings.Contains(b, "0000000000006") {
		t.Error("the typed code must not be echoed")
	}
	// A removed memory still resolves; its page says so.
	f.setState(t, idA, "removed", "")
	if resp := f.do(t, "GET", "/c?code="+slugA); resp.StatusCode != 303 {
		t.Errorf("removed memory via /c = %d", resp.StatusCode)
	}
}

func TestSecurityHeadersEverywhere(t *testing.T) {
	f := newFixture(t)
	paths := map[string]string{
		"/":                      CSPWithForm,
		"/c":                     CSPWithForm,
		"/c?code=x":              CSPWithForm,
		"/m/" + slugA:            CSP,
		"/m/" + slugA + "/media": CSP,
		"/m/nonsense":            CSP,
		"/static/style.css":      CSP,
		"/robots.txt":            CSP,
		"/api/v1/health":         CSP,
		"/does-not-exist":        CSP,
	}
	for p, csp := range paths {
		for _, method := range []string{"GET", "POST"} {
			resp := f.do(t, method, p)
			h := resp.Header
			if h.Get("Content-Security-Policy") != csp {
				t.Errorf("%s %s CSP = %q", method, p, h.Get("Content-Security-Policy"))
			}
			if h.Get("Referrer-Policy") != "no-referrer" || h.Get("X-Robots-Tag") != "noindex" || h.Get("X-Content-Type-Options") != "nosniff" {
				t.Errorf("%s %s headers: %v", method, p, h)
			}
			if h.Get("Strict-Transport-Security") != "" {
				t.Errorf("%s %s: no HSTS in plain-HTTP development", method, p)
			}
		}
	}
}

// api.md §4, §4.8: a path the viewer serves answers every method but GET
// and HEAD with 405 and Allow: GET, HEAD; a path it does not serve, the
// admin plane's included, is a genuine 404 for every method.
func TestMethodsAndForeignRoutes(t *testing.T) {
	f := newFixture(t, func(o *Options) { o.MissRate = rate.Every(1e12); o.MissBurst = 3 })
	lowerKey := strings.ToLower(strings.ReplaceAll(slugA, "-", ""))
	served := []string{
		"/", "/c", "/c?code=" + slugA, "/c?code=nonsense",
		"/m/" + slugA, "/m/" + slugA + "/media", "/m/" + slugA + "/original",
		"/M/" + lowerKey + "/MEDIA", "/m/" + slugA + "/",
		"/m/20261212-0000000000006", "/m/20261212-7Q2M9XHP4RT0N/media", "/m/hello", "/m/hello/original",
		"/static/style.css", "/robots.txt",
	}
	// Unclean paths are cleaned before routing, never redirected, for these
	// methods: a served path still gets 405, without a lookup or a miss.
	unclean := []string{
		"//robots.txt", "/static/../robots.txt", "//c", "//m/" + slugA, "/m//" + slugA + "/media",
		"/./m/" + slugA + "/original", "//m/20261212-0000000000006", "/x/../m/20261212-0000000000006/media",
	}
	for _, p := range append(served, unclean...) {
		for _, m := range []string{"POST", "PUT", "DELETE", "PATCH", "OPTIONS"} {
			resp := f.do(t, m, p)
			b := body(t, resp)
			if resp.StatusCode != http.StatusMethodNotAllowed || resp.Header.Get("Allow") != "GET, HEAD" {
				t.Errorf("%s %s = %d Allow=%q, want 405 GET, HEAD", m, p, resp.StatusCode, resp.Header.Get("Allow"))
			}
			if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") || strings.Contains(b, "<") ||
				strings.Contains(b, string(f.bytes[idA][:16])) || resp.Header.Get("ETag") != "" {
				t.Errorf("%s %s: want a short plain body, got %q", m, p, b)
			}
		}
	}
	foreign := []string{
		"/api/v1/health", "/api/v1/memories", "/api/v1/uploads", "/api/v1/devices/pair",
		"/admin", "/admin/", "/healthz", "/index.html", "/does-not-exist",
		"/g/" + slugA + "/thumb.jpg", "/s/" + slugA, "/m", "/g", "/m/" + slugA + "/poster.png", "/m/" + slugA + "/media/x",
	}
	for _, p := range foreign {
		for _, m := range []string{"GET", "HEAD", "POST", "PUT", "DELETE", "PATCH", "OPTIONS"} {
			resp := f.do(t, m, p)
			b := body(t, resp)
			if resp.StatusCode != http.StatusNotFound || resp.Header.Get("Allow") != "" {
				t.Errorf("%s %s = %d Allow=%q, want a 404", m, p, resp.StatusCode, resp.Header.Get("Allow"))
			}
			if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") || strings.Contains(b, "<") {
				t.Errorf("%s %s: want a plain 404 body, got %q", m, p, b)
			}
		}
	}
	// The same for unclean paths the viewer does not serve: a 404, never the
	// mux's redirect to the clean path (STATUS.md's known gap of slice 1).
	uncleanForeign := []string{
		"//api/v1/health", "/./api/v1/health", "//admin/", "/static/../api/v1/uploads", "//healthz",
		"/m/../api/v1/health", "//s/" + slugA, "//m/" + slugA + "/poster.png",
	}
	for _, p := range uncleanForeign {
		for _, m := range []string{"POST", "PUT", "DELETE", "PATCH", "OPTIONS"} {
			resp := f.do(t, m, p)
			b := body(t, resp)
			if resp.StatusCode != http.StatusNotFound || resp.Header.Get("Allow") != "" || resp.Header.Get("Location") != "" {
				t.Errorf("%s %s = %d Allow=%q Location=%q, want a 404", m, p, resp.StatusCode, resp.Header.Get("Allow"), resp.Header.Get("Location"))
			}
			if !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/plain") || strings.Contains(b, "<") {
				t.Errorf("%s %s: want a plain 404 body, got %q", m, p, b)
			}
		}
	}
	// No 405 resolved a code or counted a miss: the miss budget (3) is
	// untouched, so three GET misses still get the friendly 404 and only the
	// fourth is limited.
	for i := 0; i < 3; i++ {
		if resp := f.do(t, "GET", "/m/20261212-0000000000006"); resp.StatusCode != 404 {
			t.Fatalf("GET miss %d after the 405s = %d", i, resp.StatusCode)
		}
	}
	if resp := f.do(t, "GET", "/m/20261212-0000000000006"); resp.StatusCode != 429 {
		t.Fatalf("the fourth miss = %d, want 429", resp.StatusCode)
	}
}

func TestStaticAndRobots(t *testing.T) {
	f := newFixture(t)
	resp := f.do(t, "GET", "/static/style.css")
	if b := body(t, resp); resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/css") ||
		resp.Header.Get("Cache-Control") != "public, max-age=86400" || !strings.Contains(b, "video") {
		t.Fatalf("style.css = %d %v", resp.StatusCode, resp.Header)
	}
	// The icons every page links to (nosniff is set, so the type must be right).
	for p, typ := range map[string]string{"/static/icon.svg": "image/svg+xml", "/static/touch-icon.png": "image/png"} {
		if resp := f.do(t, "GET", p); resp.StatusCode != 200 || resp.Header.Get("Content-Type") != typ {
			t.Errorf("GET %s = %d %q", p, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
		if page := body(t, f.do(t, "GET", "/m/"+slugA)); !strings.Contains(page, `href="`+p+`"`) {
			t.Errorf("the memory page does not link to %s", p)
		}
	}
	for _, p := range []string{"/static/", "/static", "/static/nope.css", "/static/../web.go", "/static/.hidden"} {
		if resp := f.do(t, "GET", p); resp.StatusCode == 200 {
			t.Errorf("GET %s = %d", p, resp.StatusCode)
		}
	}
	resp = f.do(t, "GET", "/robots.txt")
	if b := body(t, resp); resp.StatusCode != 200 || b != "User-agent: *\nDisallow: /\n" {
		t.Fatalf("robots.txt = %q", b)
	}
	resp = f.do(t, "GET", "/")
	if b := body(t, resp); resp.StatusCode != 200 || !strings.Contains(b, `action="/c"`) || strings.Contains(b, slugA) {
		t.Fatalf("/ = %d", resp.StatusCode)
	}
}

func TestMissRateLimit(t *testing.T) {
	f := newFixture(t, func(o *Options) { o.MissRate = rate.Every(1e12); o.MissBurst = 3 })
	for i := 0; i < 3; i++ {
		if resp := f.do(t, "GET", "/m/20261212-0000000000006"); resp.StatusCode != 404 {
			t.Fatalf("miss %d = %d", i, resp.StatusCode)
		}
	}
	resp := f.do(t, "GET", "/m/20261212-0000000000006")
	if resp.StatusCode != 429 || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("over the limit = %d", resp.StatusCode)
	}
	// Over the limit, even a correct code waits: guessing must stay slow.
	if resp := f.do(t, "GET", "/m/"+slugA+"/media"); resp.StatusCode != 429 {
		t.Fatalf("hit while over the limit = %d", resp.StatusCode)
	}
	if resp := f.do(t, "GET", "/c?code=nonsense"); resp.StatusCode != 429 {
		t.Fatalf("/c while over the limit = %d", resp.StatusCode)
	}
	// Other clients are unaffected.
	req := httptest.NewRequest("GET", "/m/"+slugA, nil)
	req.RemoteAddr = "198.51.100.7:999"
	rec := httptest.NewRecorder()
	f.h.ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("another client = %d", rec.Code)
	}
	// Static pages are never limited.
	if resp := f.do(t, "GET", "/"); resp.StatusCode != 200 {
		t.Fatal("/ must not be rate-limited")
	}
}

// The viewer resolves through the read-only index when one exists, and a
// memory indexed after the viewer started is found on the next request.
func TestIndexLocator(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, err := index.Reindex(ctx, f.root); err != nil {
		t.Fatal(err)
	}
	ro, err := index.OpenReadOnly(ctx, f.root)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	h, err := New(Options{Root: f.root, Locator: linkstate.IndexLocator{Index: ro}, MissRate: rate.Inf})
	if err != nil {
		t.Fatal(err)
	}
	f.h = h
	if resp := f.do(t, "GET", "/m/"+slugA+"/media"); resp.StatusCode != 200 {
		t.Fatalf("via index = %d", resp.StatusCode)
	}
	// A new memory, indexed by the admin side after start.
	f.add(t, "01M9QB0000000000000000000A", "20261212-ZZZZZZZZZZZZJ", "video", "video/mp4", "mp4", "late", 10)
	rw, err := index.Open(ctx, f.root)
	if err != nil {
		t.Fatal(err)
	}
	if err := rw.Upsert(ctx, f.mems["01M9QB0000000000000000000A"]); err != nil {
		t.Fatal(err)
	}
	rw.Close()
	if resp := f.do(t, "GET", "/m/20261212ZZZZZZZZZZZZJ/media"); resp.StatusCode != 200 {
		t.Fatalf("late memory = %d", resp.StatusCode)
	}
}

func TestRedactPath(t *testing.T) {
	cases := map[string]string{
		"/m/20261212-7Q2M9XHP4RT0M":       "/m/…",
		"/M/20261212-7Q2M9XHP4RT0M/media": "/M/…/media",
		"/s/TOKEN/original":               "/s/…/original",
		"/g/x/y/z":                        "/g/…/…/…",
		"/c":                              "/c",
		"/":                               "/",
		"":                                "/",
		"/static/style.css":               "/static/style.css",
		"/static/../robots.txt":           "/robots.txt",
		"/api/v1/health":                  "/api/v1/health",
		"/administration":                 "/administration",
		"/x/" + strings.Repeat("a", 200):  "/x/" + strings.Repeat("a", 125) + "…",
		"/x/" + strings.Repeat("é", 100):  "/x/" + strings.Repeat("é", 62) + "…",
	}
	for in, want := range cases {
		if got := RedactPath(in); got != want {
			t.Errorf("RedactPath(%q) = %q, want %q", in, got, want)
		}
	}
}

// foldCode folds text the way slug.Normalise folds a code (case, hyphens,
// spaces, O→0, I/L→1), so a logged look-alike of a slug is still found.
func foldCode(s string) string {
	s = strings.ToUpper(s)
	s = strings.NewReplacer("-", "", " ", "", "O", "0", "I", "1", "L", "1").Replace(s)
	return s
}

// api.md §2.7: the viewer never logs full slugs, whatever shape the path
// has, and never the /c query.
func TestAccessLogNeverHoldsSlugsOrCodes(t *testing.T) {
	var buf bytes.Buffer
	f := newFixture(t, func(o *Options) { o.Log = newTextLogger(&buf) })
	lower, key := strings.ToLower(slugA), strings.ReplaceAll(slugA, "-", "")
	lowerKey := strings.ToLower(key)
	cases := []struct{ target, path string }{
		{"/m/" + slugA + "/media", "/m/…/media"},
		{"/M/" + lower, "/M/…"},
		{"/m/" + key, "/m/…"},
		{"/m/" + lowerKey + "/ORIGINAL", "/m/…/ORIGINAL"},
		{"/m/2O26I2I2-7Q2M9XHP4RTOM", "/m/…"}, // look-alikes
		{"/m/20261212-7Q2M9XHP4RT0N", "/m/…"}, // bad check character
		{"/m/20261212%207Q2M9XHP4RT0M", "/m/…"},
		{"/c?code=" + slugA, "/c"},
		{"/c?code=" + lowerKey + "&x=" + slugA, "/c"},
		// Paths that are not clean: the mux redirects them, the log redacts
		// what was asked for.
		{"//m/" + slugA + "/media", "/m/…/media"},
		{"//M/" + lowerKey + "/MEDIA", "/M/…/MEDIA"},
		{"/./m/" + slugA, "/m/…"},
		{"/static/../m/" + slugA, "/m/…"},
		{"/static/../M/" + lowerKey + "/media", "/M/…/media"},
		{"/m/./" + slugA, "/m/…"},
		{"/m//" + slugA, "/m/…"},
		{"/m/" + slugA + "/./media", "/m/…/media"},
		// A slug outside /m/, /g/ and /s/: masked wherever it appears.
		{"/" + slugA, "/…"},
		{"/" + lower, "/…"},
		{"/" + key, "/…"},
		{"/" + lowerKey + "/", "/…"},
		{"/c/" + slugA, "/c/…"},
		{"/api/v1/memories/" + slugA, "/api/v1/memories/…"},
		{"/static/" + slugA, "/static/…"},
		{"/" + slugA + ".mp4", "/…"},
		{"/m" + slugA, "/…"},
		{"/x/20261212_7Q2M9XHP4RT0M", "/x/…"},
		{"/x/7q2m9xhp4rt0m", "/x/…"},
		// After /m/, /g/ or /s/, every segment but a sub-route name.
		{"/m/" + slugA + "/poster.jpg", "/m/…/poster.jpg"},
		{"/m/" + slugA + "/thumb.jpg", "/m/…/thumb.jpg"},
		{"/m/" + slugA + "/" + slugA, "/m/…/…"},
		{"/m/20261212/7Q2M9XHP4RT0M", "/m/…/…"},
		{"/x/m/" + slugA, "/x/m/…"},
		{"/g/" + slugA, "/g/…"},
		{"/S/" + slugA + "/original", "/S/…/original"},
	}
	for _, c := range cases {
		for _, method := range []string{"GET", "POST"} {
			buf.Reset()
			f.do(t, method, c.target)
			line := buf.String()
			if folded := foldCode(line); strings.Contains(folded, key) || strings.Contains(folded, "7Q2M9XHP4RT0") {
				t.Errorf("%s %s: the log holds the slug:\n%s", method, c.target, line)
			}
			if !strings.Contains(line, " path="+c.path+" ") {
				t.Errorf("%s %s: want path=%s in:\n%s", method, c.target, c.path, line)
			}
		}
	}
}

func newTextLogger(w io.Writer) *slog.Logger { return slog.New(slog.NewTextHandler(w, nil)) }

// ADR 0024 §4, api.md §4.5–§4.7: photos and documents. Inline types are
// served by /media under their own type and shown on the page (an <img>, or a
// link that opens the document); HEIC photos and office files are archived
// but only offered as downloads, and the page says what they are.
func TestPhotosAndDocuments(t *testing.T) {
	f := newFixture(t)
	cases := []struct {
		id, random, kind, ctype, ext string
		inline                       bool
		pageHas                      string
	}{
		{"01M9QC0000000000000000000A", "PH0T0PH0T0PH", "image", "image/jpeg", "jpg", true, `<img src="/m/%s/media" alt="Recipe card">`},
		{"01M9QC0000000000000000000B", "AV1FAV1FAV1F", "image", "image/avif", "avif", true, `<img src="/m/%s/media"`},
		{"01M9QC0000000000000000000C", "PDFPDFPDFPDF", "document", "application/pdf", "pdf", true, `<a href="/m/%s/media">Open the document</a>`},
		{"01M9QC0000000000000000000D", "TXTTXTTXTTXT", "document", "text/plain; charset=utf-8", "txt", true, `<a href="/m/%s/media">Open the document</a>`},
		{"01M9QC0000000000000000000E", "HE1CHE1CHE1C", "image", "image/heic", "heic", false, "This memory is a HEIC photo."},
		{"01M9QC0000000000000000000F", "D0CXD0CXD0CX", "document", "application/vnd.openxmlformats-officedocument.wordprocessingml.document", "docx", false, "This memory is a Word document."},
	}
	for _, c := range cases {
		s, err := slug.FromParts("20261221", c.random)
		if err != nil {
			t.Fatal(err)
		}
		f.add(t, c.id, s, c.kind, c.ctype, c.ext, "Recipe card", 200)
		resp := f.do(t, "GET", "/m/"+s)
		page := body(t, resp)
		want := c.pageHas
		if strings.Contains(want, "%s") {
			want = strings.ReplaceAll(want, "%s", s)
		}
		if resp.StatusCode != 200 || !strings.Contains(page, want) || strings.Contains(page, "<video") || strings.Contains(page, "<audio") ||
			!strings.Contains(page, `href="/m/`+s+`/original"`) || strings.Contains(page, "can't play") {
			t.Errorf("%s page = %d, want %q:\n%s", c.ctype, resp.StatusCode, want, page)
		}
		if !c.inline && strings.Contains(page, "/media") {
			t.Errorf("%s page links /media", c.ctype)
		}
		resp = f.do(t, "GET", "/m/"+s+"/media")
		b := body(t, resp)
		switch {
		case c.inline && (resp.StatusCode != 200 || resp.Header.Get("Content-Type") != c.ctype || b != string(f.bytes[c.id]) ||
			resp.Header.Get("Content-Disposition") != "" || resp.Header.Get("X-Content-Type-Options") != "nosniff" ||
			!strings.Contains(resp.Header.Get("Content-Security-Policy"), "default-src 'none'")):
			t.Errorf("%s /media = %d %v", c.ctype, resp.StatusCode, resp.Header)
		case !c.inline && (resp.StatusCode != 404 || strings.Contains(b, string(f.bytes[c.id][:16]))):
			t.Errorf("%s /media = %d, want 404 and no bytes", c.ctype, resp.StatusCode)
		}
		resp = f.do(t, "GET", "/m/"+s+"/original")
		wantType := c.ctype
		if !c.inline {
			wantType = "application/octet-stream"
		}
		if body(t, resp) != string(f.bytes[c.id]) || resp.Header.Get("Content-Type") != wantType ||
			resp.Header.Get("Content-Disposition") != `attachment; filename="`+s+`.`+c.ext+`"` {
			t.Errorf("%s /original = %d %v", c.ctype, resp.StatusCode, resp.Header)
		}
	}
}
