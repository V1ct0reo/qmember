package admin

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/uploads"
)

// testConfig is the default config without the free-space reserve, so the
// tests don't depend on the machine's free disk. The guard itself has its
// own test.
func testConfig() dataroot.Config {
	cfg := dataroot.DefaultConfig()
	cfg.MinFreeGB = 0
	return cfg
}

// device pairs a device and returns its token and ID.
func (e *env) device(name string) (token, id string) {
	e.t.Helper()
	var pr PairResponse
	rec := e.pair(e.mint(), name)
	if err := json.Unmarshal(rec.Body.Bytes(), &pr); err != nil || pr.Token == "" {
		e.t.Fatalf("pairing failed: %d %s", rec.Code, rec.Body)
	}
	return pr.Token, pr.Device.ID
}

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// meta builds an Upload-Metadata value from key/value pairs.
func meta(kv ...string) string {
	var parts []string
	for i := 0; i+1 < len(kv); i += 2 {
		parts = append(parts, kv[i]+" "+base64.StdEncoding.EncodeToString([]byte(kv[i+1])))
	}
	return strings.Join(parts, ",")
}

// clipMeta is the metadata of a recording made on 12 December 2026.
func clipMeta(data []byte) string {
	return meta("sha256", sum(data), "recorded_at", "2026-12-12T15:04:12+01:00", "recorded_at_precision", "exact",
		"filename", "VID_20261212_150412.mp4")
}

func tusReq(method, target, token string, body io.Reader, hdr ...string) *http.Request {
	req := httptest.NewRequest(method, target, body)
	req.Host = adminHost
	req.Header.Set("Tus-Resumable", "1.0.0")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		if hdr[i+1] == "" {
			req.Header.Del(hdr[i])
		} else {
			req.Header.Set(hdr[i], hdr[i+1])
		}
	}
	return req
}

func (e *env) create(token string, length int, metadata string, hdr ...string) *httptest.ResponseRecorder {
	return e.serve(tusReq("POST", uploadsPath, token, nil,
		append([]string{"Upload-Length", strconv.Itoa(length), "Upload-Metadata", metadata}, hdr...)...))
}

func (e *env) patch(token, id string, offset int, chunk []byte) *httptest.ResponseRecorder {
	return e.serve(tusReq("PATCH", uploadsPath+"/"+id, token, bytes.NewReader(chunk),
		"Content-Type", "application/offset+octet-stream", "Upload-Offset", strconv.Itoa(offset)))
}

func (e *env) head(token, id string) *httptest.ResponseRecorder {
	return e.serve(tusReq("HEAD", uploadsPath+"/"+id, token, nil))
}

// uploadID is the last path segment of a creation's Location (api.md §3.3).
func uploadID(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	loc := rec.Header().Get("Location")
	if rec.Code != 201 || loc == "" {
		t.Fatalf("creation = %d Location=%q %s", rec.Code, loc, rec.Body)
	}
	return path.Base(loc)
}

// upload creates an upload with the metadata and sends all of data.
func (e *env) upload(token string, data []byte, metadata string) string {
	e.t.Helper()
	id := uploadID(e.t, e.create(token, len(data), metadata))
	if rec := e.patch(token, id, 0, data); rec.Code != 204 || rec.Header().Get("Upload-Offset") != strconv.Itoa(len(data)) {
		e.t.Fatalf("PATCH = %d %v %s", rec.Code, rec.Header(), rec.Body)
	}
	return id
}

// incoming lists var/incoming/.
func (e *env) incoming() []string {
	e.t.Helper()
	entries, err := os.ReadDir(e.s.opts.Root.Abs(dataroot.IncomingDir))
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for _, en := range entries {
		out = append(out, en.Name())
	}
	return out
}

func (e *env) uploadExists(id string) bool {
	_, err1 := os.Stat(e.s.uploads.Path(id))
	_, err2 := os.Stat(e.s.uploads.Path(id) + ".info")
	return err1 == nil || err2 == nil
}

// api.md §3.3: OPTIONS needs no token and advertises version, extensions
// and the size limit. No CORS headers, whatever the Origin (§2.1).
func TestTusOptions(t *testing.T) {
	e := newEnv(t, testConfig())
	req := httptest.NewRequest("OPTIONS", uploadsPath, nil)
	req.Header.Set("Origin", "https://evil.example.invalid")
	req.Header.Set("Access-Control-Request-Method", "POST")
	rec := e.serve(req)
	h := rec.Header()
	if rec.Code != 204 || h.Get("Tus-Version") != "1.0.0" || h.Get("Tus-Resumable") != "1.0.0" ||
		h.Get("Tus-Extension") != "creation,termination" || h.Get("Tus-Max-Size") != strconv.FormatInt(16<<30, 10) {
		t.Fatalf("OPTIONS = %d %v", rec.Code, h)
	}
	for k := range h {
		if strings.HasPrefix(strings.ToLower(k), "access-control-") {
			t.Errorf("CORS header %s sent", k)
		}
	}
	// The other methods need a token; unknown methods are 405.
	for _, m := range []string{"POST", "HEAD", "PATCH", "DELETE"} {
		p := uploadsPath
		if m != "POST" {
			p += "/" + strings.Repeat("0", 32)
		}
		if rec := e.serve(tusReq(m, p, "", nil)); rec.Code != 401 || rec.Header().Get("WWW-Authenticate") != "Bearer" {
			t.Errorf("%s without a token = %d", m, rec.Code)
		}
	}
	for _, c := range []struct{ method, path, allow string }{
		{"GET", uploadsPath, "OPTIONS, POST"},
		{"PUT", uploadsPath, "OPTIONS, POST"},
		{"GET", uploadsPath + "/" + strings.Repeat("0", 32), "HEAD, PATCH, DELETE"},
		{"POST", uploadsPath + "/" + strings.Repeat("0", 32), "HEAD, PATCH, DELETE"},
	} {
		rec := e.serve(tusReq(c.method, c.path, "", nil))
		if code, _ := errCode(t, rec); rec.Code != 405 || code != "method_not_allowed" || rec.Header().Get("Allow") != c.allow {
			t.Errorf("%s %s = %d Allow=%q", c.method, c.path, rec.Code, rec.Header().Get("Allow"))
		}
	}
}

// api.md §3.3 and ADR 0008's required test: create, PATCH, a PATCH whose
// connection drops midway, HEAD for the server's offset, resume from it,
// and the final bytes hash to the declared value. Over a real TCP server,
// so the drop is a real one.
func TestTusResumeAfterDroppedConnection(t *testing.T) {
	e := newEnv(t, testConfig())
	token, _ := e.device("Pixel 8")
	srv := httptest.NewServer(e.h)
	defer srv.Close()
	data := make([]byte, 300_000)
	for i := range data {
		data[i] = byte(i*31 + i/1000)
	}

	do := func(method, target string, body []byte, hdr ...string) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, srv.URL+target, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Tus-Resumable", "1.0.0")
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp
	}
	offsetOf := func(id string) int {
		t.Helper()
		resp := do("HEAD", uploadsPath+"/"+id, nil)
		n, err := strconv.Atoi(resp.Header.Get("Upload-Offset"))
		if resp.StatusCode != 200 || err != nil || resp.Header.Get("Upload-Length") != strconv.Itoa(len(data)) ||
			resp.Header.Get("Cache-Control") != "no-store" {
			t.Fatalf("HEAD = %d %v", resp.StatusCode, resp.Header)
		}
		return n
	}

	resp := do("POST", uploadsPath, nil, "Upload-Length", strconv.Itoa(len(data)), "Upload-Metadata", clipMeta(data))
	loc := resp.Header.Get("Location")
	if resp.StatusCode != 201 || !strings.HasPrefix(loc, srv.URL+uploadsPath+"/") || resp.Header.Get("Tus-Resumable") != "1.0.0" {
		t.Fatalf("creation = %d Location=%q", resp.StatusCode, loc)
	}
	id := path.Base(loc)
	if !uploads.ValidID(id) || len(id) > 64 {
		t.Fatalf("upload ID %q", id)
	}
	if n := offsetOf(id); n != 0 {
		t.Fatalf("offset after creation = %d", n)
	}

	// A first chunk arrives completely.
	first := 100_000
	resp = do("PATCH", uploadsPath+"/"+id, data[:first], "Content-Type", "application/offset+octet-stream", "Upload-Offset", "0")
	if resp.StatusCode != 204 || resp.Header.Get("Upload-Offset") != strconv.Itoa(first) {
		t.Fatalf("PATCH = %d %v", resp.StatusCode, resp.Header)
	}
	// A wrong offset is refused (409) and changes nothing.
	if resp := do("PATCH", uploadsPath+"/"+id, data[:10], "Content-Type", "application/offset+octet-stream", "Upload-Offset", "5"); resp.StatusCode != 409 {
		t.Fatalf("PATCH at a wrong offset = %d", resp.StatusCode)
	}

	// The next PATCH announces the rest, sends part of it, and the
	// connection drops.
	patches := strings.Count(e.logs.String(), "method=PATCH")
	sent := 120_000
	conn, err := net.Dial("tcp", srv.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(conn, "PATCH %s/%s HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nTus-Resumable: 1.0.0\r\n"+
		"Content-Type: application/offset+octet-stream\r\nUpload-Offset: %d\r\nContent-Length: %d\r\n\r\n",
		uploadsPath, id, srv.Listener.Addr(), token, first, len(data)-first)
	if _, err := conn.Write(data[first : first+sent]); err != nil {
		t.Fatal(err)
	}
	conn.Close()
	// Wait until the server has finished with that request.
	deadline := time.Now().Add(10 * time.Second)
	for strings.Count(e.logs.String(), "method=PATCH") < patches+1 {
		if time.Now().After(deadline) {
			t.Fatalf("the dropped PATCH never ended:\n%s", e.logs.String())
		}
		time.Sleep(10 * time.Millisecond)
	}

	// The server kept what it received and says so; resume from there.
	n := offsetOf(id)
	if n <= first || n > first+sent {
		t.Fatalf("offset after the drop = %d, want in (%d, %d]", n, first, first+sent)
	}
	resp = do("PATCH", uploadsPath+"/"+id, data[n:], "Content-Type", "application/offset+octet-stream", "Upload-Offset", strconv.Itoa(n))
	if resp.StatusCode != 204 || resp.Header.Get("Upload-Offset") != strconv.Itoa(len(data)) {
		t.Fatalf("resumed PATCH = %d %v", resp.StatusCode, resp.Header)
	}
	if n := offsetOf(id); n != len(data) {
		t.Fatalf("offset at the end = %d", n)
	}
	// The bytes on disk hash to the declared value.
	got, err := os.ReadFile(e.s.uploads.Path(id))
	if err != nil || sum(got) != sum(data) {
		t.Fatalf("assembled upload differs from the file (%v)", err)
	}
	u, err := e.s.uploads.Get(context.Background(), id)
	if err != nil || !u.Complete() || u.Meta.SHA256 != sum(data) {
		t.Fatalf("upload = %+v, %v", u, err)
	}
	// Termination: 204, and the disk space is free again.
	if resp := do("DELETE", uploadsPath+"/"+id, nil); resp.StatusCode != 204 || e.uploadExists(id) {
		t.Fatalf("DELETE = %d, files left %v", resp.StatusCode, e.uploadExists(id))
	}
	if resp := do("HEAD", uploadsPath+"/"+id, nil); resp.StatusCode != 404 {
		t.Fatalf("HEAD after DELETE = %d", resp.StatusCode)
	}
}

// api.md §3.3: an upload belongs to the device that created it; another
// device gets the same 404 as for an upload that doesn't exist, and can
// neither read, extend nor cancel it.
func TestTusOwnership(t *testing.T) {
	e := newEnv(t, testConfig())
	tokA, _ := e.device("A")
	tokB, idB := e.device("B")
	data := []byte("0123456789")
	// A's metadata tries to name B as the owner: the server ignores it.
	id := uploadID(t, e.create(tokA, len(data), clipMeta(data)+","+meta("qmember_device", idB)))
	if rec := e.patch(tokA, id, 0, data[:4]); rec.Code != 204 {
		t.Fatalf("A's PATCH = %d", rec.Code)
	}

	unknown := strings.Repeat("0", 32)
	same := func(what string, got, want *httptest.ResponseRecorder) {
		t.Helper()
		if got.Code != 404 || got.Code != want.Code || got.Body.String() != want.Body.String() ||
			got.Header().Get("Content-Type") != want.Header().Get("Content-Type") {
			t.Errorf("%s = %d %q, unknown upload = %d %q", what, got.Code, got.Body, want.Code, want.Body)
		}
	}
	same("B's HEAD", e.head(tokB, id), e.head(tokB, unknown))
	same("B's PATCH", e.patch(tokB, id, 4, data[4:]), e.patch(tokB, unknown, 4, data[4:]))
	same("B's DELETE", e.serve(tusReq("DELETE", uploadsPath+"/"+id, tokB, nil)), e.serve(tusReq("DELETE", uploadsPath+"/"+unknown, tokB, nil)))
	if c, _ := errCode(t, e.patch(tokB, id, 4, data[4:])); c != "upload_not_found" {
		t.Errorf("B's PATCH code %q", c)
	}
	// B could not finalise it either (api.md §3.4 step 3).
	rec := e.finalise(tokB, id, sum(data))
	if c, _ := errCode(t, rec); rec.Code != 404 || c != "upload_not_found" {
		t.Errorf("B's finalise = %d %s", rec.Code, rec.Body)
	}
	// Nothing B did touched A's upload.
	if rec := e.head(tokA, id); rec.Code != 200 || rec.Header().Get("Upload-Offset") != "4" || !e.uploadExists(id) {
		t.Fatalf("A's HEAD after B = %d %v", rec.Code, rec.Header())
	}

	// IDs that aren't tusd's never reach the store, for the owner either.
	for _, bad := range []string{strings.ToUpper(id), id[:31], "..%2F..%2Fdb%2Fqmember.db", "%2e%2e", id + ".info", "x"} {
		if rec := e.head(tokA, bad); rec.Code != 404 {
			t.Errorf("HEAD %s = %d", bad, rec.Code)
		}
	}

	// A finishes and cancels its own upload.
	if rec := e.patch(tokA, id, 4, data[4:]); rec.Code != 204 {
		t.Fatalf("A's second PATCH = %d", rec.Code)
	}
	if rec := e.serve(tusReq("DELETE", uploadsPath+"/"+id, tokA, nil)); rec.Code != 204 || e.uploadExists(id) {
		t.Fatalf("A's DELETE = %d", rec.Code)
	}
	if rec := e.head(tokA, id); rec.Code != 404 {
		t.Fatalf("HEAD after cancel = %d", rec.Code)
	}
}

// api.md §3.3: the creation's headers and Upload-Metadata are validated
// before anything is created; rejections are JSON (§2.2) and name the key.
func TestTusCreationValidation(t *testing.T) {
	e := newEnv(t, testConfig())
	token, _ := e.device("Pixel 8")
	data := []byte("some bytes")
	good := clipMeta(data)

	for _, c := range []struct {
		name, metadata, key string
	}{
		{"no metadata", "", "sha256"},
		{"no sha256", meta("recorded_at", "2026-12-12T15:04:12+01:00"), "sha256"},
		{"short sha256", meta("sha256", sum(data)[:60], "recorded_at", "2026-12-12T15:04:12+01:00"), "sha256"},
		{"no recorded_at", meta("sha256", sum(data)), "recorded_at"},
		{"recorded_at without offset", meta("sha256", sum(data), "recorded_at", "2026-12-12T15:04:12"), "recorded_at"},
		{"recorded_at with unknown precision", meta("sha256", sum(data), "recorded_at", "2026-12-12T15:04:12Z", "recorded_at_precision", "unknown"), "recorded_at"},
		{"unknown precision value", meta("sha256", sum(data), "recorded_at", "2026-12-12T15:04:12Z", "recorded_at_precision", "week"), "recorded_at_precision"},
		{"bad base64", good + ",filename !!!", "filename"},
		{"duplicate key", good + "," + meta("filename", "b"), "filename"},
	} {
		rec := e.create(token, len(data), c.metadata)
		code, details := errCode(t, rec)
		if rec.Code != 400 || code != "invalid_metadata" || details["key"] != c.key || rec.Header().Get("Tus-Resumable") != "1.0.0" {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
		// A metadata value never appears in the answer or the log.
		if strings.Contains(rec.Body.String(), "2026-12-12T15:04:12") || strings.Contains(e.logs.String(), sum(data)) {
			t.Errorf("%s: a metadata value was echoed or logged", c.name)
		}
	}

	for _, c := range []struct {
		name   string
		hdr    []string
		status int
		code   string
		field  string
	}{
		{"no Upload-Length", []string{"Upload-Length", ""}, 400, "invalid_request", "Upload-Length"},
		{"zero length", []string{"Upload-Length", "0"}, 400, "invalid_request", "Upload-Length"},
		{"negative length", []string{"Upload-Length", "-5"}, 400, "invalid_request", "Upload-Length"},
		{"signed length", []string{"Upload-Length", "+5"}, 400, "invalid_request", "Upload-Length"},
		{"deferred length", []string{"Upload-Length", "", "Upload-Defer-Length", "1"}, 400, "invalid_request", "Upload-Defer-Length"},
		{"creation-with-upload", []string{"Content-Type", "application/offset+octet-stream"}, 400, "invalid_request", "Content-Type"},
		{"concatenation", []string{"Upload-Concat", "partial"}, 400, "invalid_request", "Upload-Concat"},
		{"above max_upload_bytes", []string{"Upload-Length", strconv.FormatInt(16<<30+1, 10)}, 413, "too_large", ""},
	} {
		hdr := append([]string{"Upload-Length", strconv.Itoa(len(data)), "Upload-Metadata", good}, c.hdr...)
		rec := e.serve(tusReq("POST", uploadsPath, token, nil, hdr...))
		code, details := errCode(t, rec)
		if rec.Code != c.status || code != c.code || (c.field != "" && details["field"] != c.field) {
			t.Errorf("%s: %d %s", c.name, rec.Code, rec.Body)
		}
		if c.status == 413 && details["max_upload_bytes"] != float64(16<<30) {
			t.Errorf("413 details = %v", details)
		}
	}
	// Any Tus-Resumable but 1.0.0 is 412, on HEAD too.
	for _, v := range []string{"", "0.2.2", "1.0"} {
		rec := e.serve(tusReq("POST", uploadsPath, token, nil, "Upload-Length", "10", "Upload-Metadata", good, "Tus-Resumable", v))
		if rec.Code != 412 || rec.Header().Get("Tus-Version") != "1.0.0" {
			t.Errorf("Tus-Resumable %q: %d", v, rec.Code)
		}
		if rec := e.serve(tusReq("HEAD", uploadsPath+"/"+strings.Repeat("0", 32), token, nil, "Tus-Resumable", v)); rec.Code != 412 {
			t.Errorf("HEAD with Tus-Resumable %q: %d", v, rec.Code)
		}
	}
	if left := e.incoming(); len(left) != 0 {
		t.Fatalf("rejected creations left files: %v", left)
	}

	// Accepted: Z and fractional seconds, unknown precision without a date,
	// a key without a value, unknown keys.
	for _, md := range []string{
		good,
		meta("sha256", strings.ToUpper(sum(data)), "recorded_at", "2026-12-12T14:04:12.5Z"),
		meta("sha256", sum(data), "recorded_at_precision", "unknown") + ",filename",
		good + "," + meta("future_key", "something"),
	} {
		rec := e.create(token, len(data), md)
		if rec.Code != 201 {
			t.Errorf("%q: %d %s", md, rec.Code, rec.Body)
			continue
		}
		u, err := e.s.uploads.Get(context.Background(), uploadID(t, rec))
		if err != nil || u.Meta.SHA256 != sum(data) || u.Size != int64(len(data)) {
			t.Errorf("%q stored as %+v, %v", md, u, err)
		}
	}
}

// api.md §3.3, ADR 0022 §5: the free-space guard refuses a creation whose
// declared length doesn't fit above the reserve, with 507 and nothing created.
func TestTusCreationInsufficientStorage(t *testing.T) {
	cfg := testConfig()
	cfg.MinFreeGB = 1 << 30 // an exbibyte: never free
	e := newEnv(t, cfg)
	token, _ := e.device("Pixel 8")
	data := []byte("x")
	rec := e.create(token, len(data), clipMeta(data))
	code, details := errCode(t, rec)
	if rec.Code != 507 || code != "insufficient_storage" || details["available_bytes"] != float64(0) {
		t.Fatalf("creation on a full disk = %d %s", rec.Code, rec.Body)
	}
	if left := e.incoming(); len(left) != 0 {
		t.Fatalf("files created: %v", left)
	}
}

// api.md §3.3: uploads expire 7 days after their last activity. After that
// HEAD, PATCH and finalise answer 404; the sweep deletes them at start and
// periodically.
func TestUploadExpiry(t *testing.T) {
	e := newEnv(t, testConfig())
	token, _ := e.device("Pixel 8")
	data := []byte("0123456789")
	age := func(id string, d time.Duration) {
		t.Helper()
		then := e.clock.Now().Add(-d)
		for _, p := range []string{e.s.uploads.Path(id), e.s.uploads.Path(id) + ".info"} {
			if err := os.Chtimes(p, then, then); err != nil {
				t.Fatal(err)
			}
		}
	}

	stale := e.upload(token, data, clipMeta(data))
	young := uploadID(t, e.create(token, len(data), clipMeta(data)))
	age(stale, 7*24*time.Hour+time.Minute)
	age(young, 6*24*time.Hour)
	if rec := e.head(token, young); rec.Code != 200 {
		t.Fatalf("a 6-day-old upload = %d", rec.Code)
	}
	rec := e.finalise(token, stale, sum(data))
	if c, _ := errCode(t, rec); rec.Code != 404 || c != "upload_not_found" || e.uploadExists(stale) {
		t.Fatalf("finalise of an expired upload = %d %s (files left %v)", rec.Code, rec.Body, e.uploadExists(stale))
	}
	if rec := e.head(token, stale); rec.Code != 404 {
		t.Fatalf("HEAD of an expired upload = %d", rec.Code)
	}

	// The sweep at start.
	old := uploadID(t, e.create(token, len(data), clipMeta(data)))
	age(old, 8*24*time.Hour)
	opts := e.s.opts
	if _, err := newServer(opts); err != nil {
		t.Fatal(err)
	}
	if e.uploadExists(old) || !e.uploadExists(young) {
		t.Fatalf("sweep at start: old left %v, young gone %v", e.uploadExists(old), !e.uploadExists(young))
	}

	// The periodic sweep, until the plane's background context ends.
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	opts.Background, opts.SweepEvery = ctx, 10*time.Millisecond
	if _, err := newServer(opts); err != nil {
		t.Fatal(err)
	}
	later := uploadID(t, e.create(token, len(data), clipMeta(data)))
	age(later, 8*24*time.Hour)
	deadline := time.Now().Add(5 * time.Second)
	for e.uploadExists(later) {
		if time.Now().After(deadline) {
			t.Fatal("the periodic sweep never removed the expired upload")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !e.uploadExists(young) {
		t.Fatal("the periodic sweep removed a live upload")
	}
}

// An .info file that names bytes outside this data root's var/incoming/
// (a data root copied while an upload was open, ADR 0022) is not an upload:
// HEAD, PATCH, DELETE and finalise answer 404 and leave that file alone.
// tusd's file store would report, append to or delete whatever file the
// path names.
func TestForeignUploadPath(t *testing.T) {
	data := []byte("0123456789")
	for _, c := range []struct {
		op      string
		foreign []byte // what the foreign file holds
		do      func(e *env, token, id string) *httptest.ResponseRecorder
	}{
		{"HEAD", data[:4], func(e *env, token, id string) *httptest.ResponseRecorder { return e.head(token, id) }},
		{"PATCH", data[:4], func(e *env, token, id string) *httptest.ResponseRecorder { return e.patch(token, id, 4, data[4:]) }},
		{"DELETE", data[:4], func(e *env, token, id string) *httptest.ResponseRecorder {
			return e.serve(tusReq("DELETE", uploadsPath+"/"+id, token, nil))
		}},
		// Complete as far as the foreign file goes.
		{"finalise", data, func(e *env, token, id string) *httptest.ResponseRecorder { return e.finalise(token, id, sum(data)) }},
	} {
		t.Run(c.op, func(t *testing.T) {
			e := newEnv(t, testConfig())
			token, _ := e.device("A")
			id := uploadID(t, e.create(token, len(data), clipMeta(data)))
			if rec := e.patch(token, id, 0, data[:4]); rec.Code != 204 {
				t.Fatalf("PATCH = %d", rec.Code)
			}
			foreign := path.Join(t.TempDir(), id)
			if err := os.WriteFile(foreign, c.foreign, 0o640); err != nil {
				t.Fatal(err)
			}
			before, err := os.Stat(foreign)
			if err != nil {
				t.Fatal(err)
			}
			info := e.s.uploads.Path(id) + ".info"
			b, err := os.ReadFile(info)
			if err != nil {
				t.Fatal(err)
			}
			var fi map[string]any
			if err := json.Unmarshal(b, &fi); err != nil {
				t.Fatal(err)
			}
			fi["Storage"].(map[string]any)["Path"] = foreign
			if b, err = json.Marshal(fi); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(info, b, 0o640); err != nil {
				t.Fatal(err)
			}

			rec := c.do(e, token, id)
			if code, _ := errCode(t, rec); rec.Code != 404 || code != "upload_not_found" {
				t.Errorf("%s = %d %s", c.op, rec.Code, rec.Body)
			}
			after, err := os.Stat(foreign)
			if err != nil {
				t.Fatalf("the foreign file is gone: %v", err)
			}
			if got, _ := os.ReadFile(foreign); string(got) != string(c.foreign) || !after.ModTime().Equal(before.ModTime()) {
				t.Fatalf("the foreign file changed: %q", got)
			}
		})
	}
}
