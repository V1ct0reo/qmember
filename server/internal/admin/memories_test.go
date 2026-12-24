package admin

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
	"github.com/V1ct0reo/qmember/server/internal/testmedia"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

func (e *env) finaliseBody(token string, body any) *httptest.ResponseRecorder {
	b, _ := json.Marshal(body)
	req := tusReq("POST", "/api/v1/memories", token, strings.NewReader(string(b)), "Tus-Resumable", "", "Content-Type", "application/json")
	return e.serve(req)
}

func (e *env) finalise(token, uploadID, sha string, extra ...string) *httptest.ResponseRecorder {
	body := map[string]any{"upload_id": uploadID, "sha256": sha}
	for i := 0; i+1 < len(extra); i += 2 {
		body[extra[i]] = extra[i+1]
	}
	return e.finaliseBody(token, body)
}

func memoryOf(t *testing.T, rec *httptest.ResponseRecorder) MemoryObject {
	t.Helper()
	var mr MemoryResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &mr); err != nil || mr.Memory.ID == "" {
		t.Fatalf("not a memory response (%d): %s", rec.Code, rec.Body)
	}
	return mr.Memory
}

func (e *env) list(token string) (*httptest.ResponseRecorder, MemoryList) {
	e.t.Helper()
	rec := e.serve(tusReq("GET", "/api/v1/memories", token, nil, "Tus-Resumable", ""))
	var ml MemoryList
	if rec.Code == 200 {
		if err := json.Unmarshal(rec.Body.Bytes(), &ml); err != nil {
			e.t.Fatal(err)
		}
	}
	return rec, ml
}

// remove writes link_state removed the way the admin's removal will:
// sidecar first, then the index (ADR 0005).
func (e *env) remove(id string) {
	e.t.Helper()
	mems, err := e.ix.List(context.Background())
	if err != nil {
		e.t.Fatal(err)
	}
	for _, m := range mems {
		if m.ID == id {
			m.LinkState = sidecar.LinkState{State: sidecar.StateRemoved, ChangedAt: "2026-12-13T11:00:00+01:00", NoticeText: "This memory was removed by the family."}
			if err := sidecar.Write(e.s.opts.Root, m); err != nil {
				e.t.Fatal(err)
			}
			if err := e.ix.Upsert(context.Background(), m); err != nil {
				e.t.Fatal(err)
			}
			return
		}
	}
	e.t.Fatalf("no memory %s", id)
}

func readClip(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// memoryDirs lists the memory directories under media/.
func (e *env) memoryDirs() []string {
	dirs, _ := filepath.Glob(e.s.opts.Root.Abs("media/*/*/*"))
	return dirs
}

// api.md §3.4 step 2 (ADR 0008): the sha256 is the idempotency key. A
// retry, also after the upload was consumed, gets 200 and the same memory;
// a duplicate never changes the memory or its link state.
func TestFinaliseIdempotency(t *testing.T) {
	e := newEnv(t, testConfig())
	tokA, devA := e.device("A")
	tokB, _ := e.device("B")
	data := readClip(t, testmedia.Video(t, t.TempDir(), "clip.mp4"))
	sha := sum(data)

	id1 := e.upload(tokA, data, clipMeta(data))
	rec := e.finalise(tokA, id1, sha, "title", "Grandpa tells the 1963 winter story", "note", "Recorded in the garden.")
	if rec.Code != 201 {
		t.Fatalf("finalise = %d %s", rec.Code, rec.Body)
	}
	created := memoryOf(t, rec)
	if !ulid.Valid(created.ID) || !slug.Valid(created.Slug) || !strings.HasPrefix(created.Slug, "20261212-") ||
		created.Kind != "video" || created.ContentType != "video/mp4" || created.SHA256 != sha ||
		created.SizeBytes != int64(len(data)) || created.Title != "Grandpa tells the 1963 winter story" ||
		created.Note != "Recorded in the garden." || created.RecordedAt == nil || *created.RecordedAt != "2026-12-12T15:04:12+01:00" ||
		created.RecordedAtPrecision != "exact" || created.OriginalFilename != "VID_20261212_150412.mp4" ||
		created.UploadedBy != "owner" || created.LinkState.State != "active" || created.BackedUpAt != nil ||
		created.Paths.Media != "/m/"+created.Slug+"/media" || created.DurationSeconds == nil {
		t.Fatalf("memory = %+v", created)
	}
	// The original is the uploaded bytes, and the upload is gone (both files).
	if len(e.memoryDirs()) != 1 || e.uploadExists(id1) {
		t.Fatalf("memory dirs %v, upload left %v", e.memoryDirs(), e.uploadExists(id1))
	}
	memDir := e.memoryDirs()[0]
	got, _ := os.ReadFile(filepath.Join(memDir, "original.mp4"))
	if sum(got) != sha {
		t.Fatal("the original is not the uploaded file")
	}

	// The same request again, after the upload was consumed: 200, the same
	// memory. The title and note of a retry are ignored.
	for _, extra := range [][]string{nil, {"title", "Another title", "note", "x"}} {
		rec := e.finalise(tokA, id1, sha, extra...)
		if rec.Code != 200 || !reflect.DeepEqual(memoryOf(t, rec), created) {
			t.Fatalf("retry %v = %d %s", extra, rec.Code, rec.Body)
		}
	}
	// A second upload of the same bytes: 200, the same memory, and that
	// upload is deleted (api.md §3.4 step 2).
	id2 := e.upload(tokA, data, clipMeta(data))
	if rec := e.finalise(tokA, id2, sha, "title", "Second"); rec.Code != 200 || memoryOf(t, rec).ID != created.ID || e.uploadExists(id2) {
		t.Fatalf("duplicate upload = %d %s (upload left %v)", rec.Code, rec.Body, e.uploadExists(id2))
	}
	// Another device's upload is never deleted by this device's finalise.
	id3 := e.upload(tokB, data, clipMeta(data))
	if rec := e.finalise(tokA, id3, sha); rec.Code != 200 || !e.uploadExists(id3) {
		t.Fatalf("A naming B's upload = %d, B's upload left %v", rec.Code, e.uploadExists(id3))
	}
	// An incomplete upload of the same bytes isn't deleted either.
	id4 := uploadID(t, e.create(tokA, len(data), clipMeta(data)))
	if rec := e.finalise(tokA, id4, sha); rec.Code != 200 || !e.uploadExists(id4) {
		t.Fatalf("incomplete duplicate = %d, left %v", rec.Code, e.uploadExists(id4))
	}

	// A removed memory stays removed.
	e.remove(created.ID)
	id5 := e.upload(tokA, data, clipMeta(data))
	rec = e.finalise(tokA, id5, sha)
	m := memoryOf(t, rec)
	if rec.Code != 200 || m.ID != created.ID || m.LinkState.State != "removed" {
		t.Fatalf("finalise of a removed memory's bytes = %d %+v", rec.Code, m.LinkState)
	}
	rel, _ := e.s.opts.Root.Rel(memDir)
	sc, err := sidecar.Read(e.s.opts.Root, rel)
	if err != nil || sc.LinkState.State != "removed" || sc.Title != created.Title {
		t.Fatalf("sidecar after the duplicate: %+v %v", sc, err)
	}
	if _, ml := e.list(tokA); ml.Count != 1 || len(e.memoryDirs()) != 1 {
		t.Fatalf("%d memories listed, %d directories", ml.Count, len(e.memoryDirs()))
	}
	if !strings.Contains(e.logs.String(), "memory created") || !strings.Contains(e.logs.String(), devA) {
		t.Fatal("the creation was not logged")
	}
}

// api.md §3.4: finalises of one sha256 are serialised; a retry that arrives
// while the first still runs waits and gets 200 with the same memory.
func TestFinaliseConcurrent(t *testing.T) {
	e := newEnv(t, testConfig())
	token, _ := e.device("A")
	data := readClip(t, testmedia.Video(t, t.TempDir(), "clip.mp4"))
	id := e.upload(token, data, clipMeta(data))

	const n = 4
	recs := make([]*httptest.ResponseRecorder, n)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := range recs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			recs[i] = e.finalise(token, id, sum(data))
		}(i)
	}
	close(start)
	wg.Wait()
	var codes []int
	ids := map[string]bool{}
	for _, rec := range recs {
		codes = append(codes, rec.Code)
		if rec.Code == 200 || rec.Code == 201 {
			ids[memoryOf(t, rec).ID] = true
		}
	}
	sort.Ints(codes)
	if !reflect.DeepEqual(codes, []int{200, 200, 200, 201}) || len(ids) != 1 || len(e.memoryDirs()) != 1 {
		t.Fatalf("concurrent finalises: codes %v, %d memories, %d directories", codes, len(ids), len(e.memoryDirs()))
	}
}

// api.md §3.4 step 5: the received bytes must hash to the declared value,
// and the body's sha256 must be the declared one. Otherwise 422
// hash_mismatch, the upload is deleted, and no memory exists.
func TestFinaliseHashMismatch(t *testing.T) {
	data := readClip(t, testmedia.Video(t, t.TempDir(), "clip.mp4"))
	other := sum([]byte("other bytes"))
	for _, c := range []struct {
		name               string
		declared, body     string
		wantDeclared, want string
	}{
		// The bytes don't hash to what creation and finalise both declare
		// (corrupted in transit).
		{"received bytes differ", other, other, other, sum(data)},
		// Finalise names another hash than creation did.
		{"body differs from the declared hash", sum(data), other, other, sum(data)},
		// Creation declared another hash than finalise and the bytes.
		{"creation declared another hash", other, sum(data), other, sum(data)},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t, testConfig())
			token, _ := e.device("A")
			md := meta("sha256", c.declared, "recorded_at", "2026-12-12T15:04:12+01:00")
			id := e.upload(token, data, md)
			rec := e.finalise(token, id, c.body)
			code, details := errCode(t, rec)
			if rec.Code != 422 || code != "hash_mismatch" || details["declared"] != c.wantDeclared || details["received"] != c.want {
				t.Fatalf("finalise = %d %s", rec.Code, rec.Body)
			}
			if e.uploadExists(id) || len(e.incoming()) != 0 {
				t.Fatalf("the upload was kept: %v", e.incoming())
			}
			if rec := e.head(token, id); rec.Code != 404 {
				t.Fatalf("HEAD after the mismatch = %d", rec.Code)
			}
			if _, ml := e.list(token); ml.Count != 0 || len(e.memoryDirs()) != 0 {
				t.Fatalf("a memory exists after a mismatch: %d, %v", ml.Count, e.memoryDirs())
			}
			// The retry the app makes: a fresh upload of the right bytes works.
			id = e.upload(token, data, clipMeta(data))
			if rec := e.finalise(token, id, sum(data)); rec.Code != 201 {
				t.Fatalf("fresh upload after the mismatch = %d %s", rec.Code, rec.Body)
			}
		})
	}
}

// api.md §3.4 step 6: the type gate refuses what ffprobe can't identify as
// whitelisted audio or video; the upload is deleted.
func TestFinaliseUnsupportedMedia(t *testing.T) {
	testmedia.Require(t)
	dir := t.TempDir()
	for _, c := range []struct {
		file, reason string
	}{
		{testmedia.Garbage(t, dir, "page.mp4"), "unrecognised"},
		{testmedia.AVI(t, dir, "clip.avi"), "container_not_allowed"},
		{testmedia.SubtitlesOnlyMP4(t, dir, "subs.mp4"), "no_audio_or_video"},
	} {
		e := newEnv(t, testConfig())
		token, _ := e.device("A")
		data := readClip(t, c.file)
		id := e.upload(token, data, clipMeta(data))
		rec := e.finalise(token, id, sum(data))
		code, details := errCode(t, rec)
		if rec.Code != 422 || code != "unsupported_media" || details["reason"] != c.reason {
			t.Errorf("%s: %d %s", filepath.Base(c.file), rec.Code, rec.Body)
		}
		if e.uploadExists(id) || len(e.memoryDirs()) != 0 {
			t.Errorf("%s: upload kept %v, memories %v", filepath.Base(c.file), e.uploadExists(id), e.memoryDirs())
		}
	}
}

func TestFinaliseErrors(t *testing.T) {
	e := newEnv(t, testConfig())
	token, _ := e.device("A")
	data := []byte("0123456789")
	sha := sum(data)
	id := uploadID(t, e.create(token, len(data), clipMeta(data)))
	if rec := e.patch(token, id, 0, data[:4]); rec.Code != 204 {
		t.Fatal(rec.Code)
	}

	for _, c := range []struct {
		body  any
		field string
	}{
		{map[string]any{}, "upload_id"},
		{map[string]any{"upload_id": 5, "sha256": sha}, "upload_id"},
		{map[string]any{"upload_id": "", "sha256": sha}, "upload_id"},
		{map[string]any{"upload_id": id}, "sha256"},
		{map[string]any{"upload_id": id, "sha256": sha[:63]}, "sha256"},
		{map[string]any{"upload_id": id, "sha256": sha, "title": 7}, "title"},
		{map[string]any{"upload_id": id, "sha256": sha, "title": strings.Repeat("ä", 201)}, "title"},
		{map[string]any{"upload_id": id, "sha256": sha, "note": strings.Repeat("n", 4001)}, "note"},
	} {
		rec := e.finaliseBody(token, c.body)
		code, details := errCode(t, rec)
		if rec.Code != 400 || code != "invalid_request" || details["field"] != c.field {
			t.Errorf("%v: %d %s", c.body, rec.Code, rec.Body)
		}
	}
	// Not JSON.
	req := tusReq("POST", "/api/v1/memories", token, strings.NewReader("upload_id="+id), "Content-Type", "application/x-www-form-urlencoded")
	if rec := e.serve(req); rec.Code != 400 {
		t.Errorf("form body = %d", rec.Code)
	}
	// Unknown upload (well-formed or not): 404 upload_not_found.
	for _, u := range []string{strings.Repeat("0", 32), "../../db/qmember.db", "no-such-upload"} {
		rec := e.finalise(token, u, sha)
		if c, _ := errCode(t, rec); rec.Code != 404 || c != "upload_not_found" {
			t.Errorf("upload %q = %d %s", u, rec.Code, rec.Body)
		}
	}
	// Incomplete: 409 with the offset and length; the upload is kept.
	rec := e.finalise(token, id, sha)
	code, details := errCode(t, rec)
	if rec.Code != 409 || code != "upload_incomplete" || details["offset"] != float64(4) || details["length"] != float64(10) {
		t.Fatalf("incomplete = %d %s", rec.Code, rec.Body)
	}
	if rec := e.head(token, id); rec.Code != 200 || rec.Header().Get("Upload-Offset") != "4" {
		t.Fatalf("HEAD after 409 = %d", rec.Code)
	}
	// No token: 401.
	if rec := e.finalise("", id, sha); rec.Code != 401 {
		t.Fatalf("finalise without a token = %d", rec.Code)
	}
}

// api.md §3.5, §3.6: the full list, removed memories included, ordered by
// id, with exactly the documented fields.
func TestMemoryList(t *testing.T) {
	e := newEnv(t, testConfig())
	token, _ := e.device("A")

	rec, _ := e.list(token)
	if rec.Code != 200 || rec.Body.String() != `{"count":0,"memories":[]}` {
		t.Fatalf("empty list = %d %s", rec.Code, rec.Body)
	}
	if rec, _ := e.list(""); rec.Code != 401 {
		t.Fatalf("list without a token = %d", rec.Code)
	}
	if rec := e.serve(tusReq("PUT", "/api/v1/memories", token, nil)); rec.Code != 405 || rec.Header().Get("Allow") != "GET, HEAD, POST" {
		t.Fatalf("PUT = %d", rec.Code)
	}

	dir := t.TempDir()
	video := readClip(t, testmedia.Video(t, dir, "clip.mp4"))
	audio := readClip(t, testmedia.AudioM4A(t, dir, "tape.m4a"))
	vid := memoryOf(t, e.finalise(token, e.upload(token, video, clipMeta(video)), sum(video), "title", "A title"))
	aud := memoryOf(t, e.finalise(token, e.upload(token, audio, meta("sha256", sum(audio), "recorded_at_precision", "unknown", "filename", "Kassette 1987 Seite A.m4a")), sum(audio)))
	e.remove(aud.ID)

	rec, ml := e.list(token)
	if rec.Code != 200 || ml.Count != 2 || len(ml.Memories) != 2 {
		t.Fatalf("list = %d %s", rec.Code, rec.Body)
	}
	wantOrder := []string{vid.ID, aud.ID}
	sort.Strings(wantOrder)
	if ml.Memories[0].ID != wantOrder[0] || ml.Memories[1].ID != wantOrder[1] {
		t.Fatalf("not ordered by id: %s, %s", ml.Memories[0].ID, ml.Memories[1].ID)
	}
	byID := map[string]MemoryObject{ml.Memories[0].ID: ml.Memories[0], ml.Memories[1].ID: ml.Memories[1]}
	if m := byID[aud.ID]; m.LinkState.State != "removed" || m.LinkState.NoticeText == "" || m.Kind != "audio" ||
		m.ContentType != "audio/mp4" || m.RecordedAt != nil || m.RecordedAtPrecision != "unknown" || !strings.HasPrefix(m.Slug, "00000000-") {
		t.Fatalf("removed audio memory = %+v", m)
	}
	if m := byID[vid.ID]; m.LinkState.State != "active" || m.Title != "A title" {
		t.Fatalf("video memory = %+v", m)
	}

	// The exact field set of §3.6: always-present fields (null where
	// documented), optional ones only with a value, no sidecar internals.
	var raw struct {
		Count    int              `json:"count"`
		Memories []map[string]any `json:"memories"`
	}
	json.Unmarshal(rec.Body.Bytes(), &raw)
	always := []string{"id", "slug", "kind", "content_type", "title", "recorded_at", "recorded_at_precision",
		"size_bytes", "sha256", "ingested_at", "uploaded_by", "groups", "link_state", "poster", "backed_up_at", "paths"}
	for _, m := range raw.Memories {
		var keys []string
		for k := range m {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		// Both have a duration and a file name, neither a note.
		want := append([]string{"duration_seconds", "original_filename"}, always...)
		sort.Strings(want)
		if !reflect.DeepEqual(keys, want) {
			t.Errorf("memory %v has keys %v, want %v", m["id"], keys, want)
		}
		if m["backed_up_at"] != nil || !reflect.DeepEqual(m["groups"], []any{}) {
			t.Errorf("backed_up_at %v, groups %v", m["backed_up_at"], m["groups"])
		}
		paths := m["paths"].(map[string]any)
		if paths["page"] != "/m/"+m["slug"].(string) || paths["original"] != "/m/"+m["slug"].(string)+"/original" {
			t.Errorf("paths = %v", paths)
		}
	}
	for _, internal := range []string{"schema", "original_file", "probed_container", "derivative", "print_batches"} {
		if strings.Contains(rec.Body.String(), `"`+internal+`"`) {
			t.Errorf("the list exposes %s", internal)
		}
	}
}

// api.md §3.4 step 3: finalise checks the upload, takes tusd's lock of it
// (waiting for a running HEAD or DELETE), then checks it again. A DELETE
// that ran in between makes the upload unknown: 404, not a failed ingest.
func TestFinaliseUploadDeletedWhileWaiting(t *testing.T) {
	e := newEnv(t, testConfig())
	token, _ := e.device("A")
	data := []byte("0123456789")
	id := e.upload(token, data, clipMeta(data))

	// Hold the upload's lock as a running request would; the release
	// request tells when finalise waits for it, past its first check.
	lock, err := e.s.uploads.Composer().Locker.NewLock(id)
	if err != nil {
		t.Fatal(err)
	}
	waiting := make(chan struct{}, 1)
	if err := lock.Lock(context.Background(), func() {
		select {
		case waiting <- struct{}{}:
		default:
		}
	}); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- e.finalise(token, id, sum(data)) }()
	select {
	case <-waiting:
	case <-time.After(10 * time.Second):
		lock.Unlock()
		t.Fatal("finalise never asked for the upload's lock")
	}
	if err := e.s.uploads.Delete(id); err != nil { // the DELETE in between
		t.Fatal(err)
	}
	lock.Unlock()

	rec := <-done
	if code, _ := errCode(t, rec); rec.Code != 404 || code != "upload_not_found" {
		t.Fatalf("finalise of an upload deleted while it waited = %d %s", rec.Code, rec.Body)
	}
}
