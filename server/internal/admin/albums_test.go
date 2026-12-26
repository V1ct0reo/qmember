package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/auth"
	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
	"github.com/V1ct0reo/qmember/server/internal/testmedia"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

// api sends a bearer request with an optional JSON body.
func (e *env) api(token, method, target, body string) *httptest.ResponseRecorder {
	var req = httptest.NewRequest(method, target, strings.NewReader(body))
	req.Host = adminHost
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	return e.serve(req)
}

// memberDevice creates a member (unless it is the owner) and pairs a device
// of theirs with a typed code; it returns the device token.
func (e *env) memberDevice(handle string) string {
	e.t.Helper()
	ctx := context.Background()
	if handle != auth.OwnerHandle {
		if _, found, _ := e.store.Member(ctx, handle); !found {
			if _, err := e.store.CreateMember(ctx, handle, strings.ToUpper(handle[:1])+handle[1:], e.clock.Now()); err != nil {
				e.t.Fatal(err)
			}
		}
	}
	code, _, err := e.store.MintPairingCodeFor(ctx, handle, e.clock.Now())
	if err != nil {
		e.t.Fatal(err)
	}
	var pr PairResponse
	rec := e.pair(code, handle+"'s phone")
	if err := json.Unmarshal(rec.Body.Bytes(), &pr); err != nil || pr.Token == "" || pr.Member.Handle != handle {
		e.t.Fatalf("pairing for %s: %d %s", handle, rec.Code, rec.Body)
	}
	return pr.Token
}

// putMemory writes a memory's sidecar (no original: the album routes only
// read sidecars) and its index row.
func (e *env) putMemory(title, uploadedBy string, also []string, groups ...string) *sidecar.Memory {
	e.t.Helper()
	now := e.clock.Now()
	id, _ := ulid.New(now, nil)
	sl, _ := slug.Mint(&now, slug.PrecisionDay, nil)
	at := sidecar.FormatTime(now)
	dir := dataroot.MemoryDir(id, now)
	m := &sidecar.Memory{
		Schema: sidecar.SchemaMemoryV1, ID: id, Slug: sl,
		SHA256:       sum([]byte(id)),
		OriginalFile: dir + "/original.mp4", Kind: "video", ContentType: "video/mp4", ProbedContainer: "mp4/mpeg4/aac",
		SizeBytes: 100, Title: title, RecordedAt: &at, RecordedAtPrecision: "exact", IngestedAt: at,
		UploadedBy: uploadedBy, AlsoUploadedBy: also, Groups: append([]string{}, groups...),
		LinkState: sidecar.LinkState{State: sidecar.StateActive, ChangedAt: at},
	}
	if err := dataroot.MkdirAllSynced(e.s.opts.Root.Abs(dir)); err != nil {
		e.t.Fatal(err)
	}
	if err := sidecar.Write(e.s.opts.Root, m); err != nil {
		e.t.Fatal(err)
	}
	if err := e.ix.Upsert(context.Background(), m); err != nil {
		e.t.Fatal(err)
	}
	e.clock.Advance(time.Second)
	return m
}

func albumOf(t *testing.T, rec *httptest.ResponseRecorder) AlbumObject {
	t.Helper()
	var ar AlbumResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &ar); err != nil || ar.Group.ID == "" {
		t.Fatalf("not an album response (%d): %s", rec.Code, rec.Body)
	}
	return ar.Group
}

// createAlbum creates an album as token's member and shares it.
func (e *env) createAlbum(token, title string, shareWith ...string) AlbumObject {
	e.t.Helper()
	rec := e.api(token, "POST", "/api/v1/groups", fmt.Sprintf(`{"title": %q}`, title))
	if rec.Code != 201 {
		e.t.Fatalf("create album = %d %s", rec.Code, rec.Body)
	}
	a := albumOf(e.t, rec)
	if len(shareWith) > 0 {
		b, _ := json.Marshal(map[string]any{"shared_with": shareWith})
		if rec := e.api(token, "PATCH", "/api/v1/groups/"+a.ID, string(b)); rec.Code != 200 {
			e.t.Fatalf("share album = %d %s", rec.Code, rec.Body)
		}
	}
	return a
}

func ids[T any](items []T, id func(T) string) []string {
	out := []string{}
	for _, it := range items {
		out = append(out, id(it))
	}
	sort.Strings(out)
	return out
}

func sorted(s ...string) []string {
	out := append([]string{}, s...)
	sort.Strings(out)
	return out
}

// The M1b acceptance criterion (ADR 0023 §4, api.md §3.9): the visibility
// rule on every /api/v1 route that names or lists memories or albums, for
// the owner and two members.
//
//	mO   uploaded by owner, put by anna into gA2 (anna's, not shared)
//	mA   uploaded by anna, in gA (anna's, shared with ben)
//	mB   uploaded by ben, put by the owner into gO (the owner's, not shared)
//	mAB  uploaded by anna, also uploaded by ben, in no album
//	mC   uploaded by carla, in no album
func TestVisibilityMatrix(t *testing.T) {
	e := newEnv(t, testConfig())
	tok := map[string]string{"owner": e.memberDevice("owner"), "anna": e.memberDevice("anna"),
		"ben": e.memberDevice("ben"), "carla": e.memberDevice("carla")}

	gA := e.createAlbum(tok["anna"], "Anna's shared", "ben")
	gA2 := e.createAlbum(tok["anna"], "Anna's private")
	gO := e.createAlbum(tok["owner"], "The owner's private")
	mO := e.putMemory("mO", "owner", nil)
	mA := e.putMemory("mA", "anna", nil)
	mB := e.putMemory("mB", "ben", nil)
	mAB := e.putMemory("mAB", "anna", []string{"ben"})
	mC := e.putMemory("mC", "carla", nil)
	// Anna can see mO through... nothing yet: putting it into her album is
	// the owner's right (anyone's memory), not hers.
	if rec := e.api(tok["anna"], "PUT", "/api/v1/groups/"+gA2.ID+"/memories/"+mO.ID, ""); rec.Code != 404 {
		t.Fatalf("anna puts an invisible memory = %d %s", rec.Code, rec.Body)
	}
	for _, step := range []struct{ who, album, mem string }{
		{"owner", gA2.ID, mO.ID}, {"anna", gA.ID, mA.ID}, {"owner", gO.ID, mB.ID},
	} {
		if rec := e.api(tok[step.who], "PUT", "/api/v1/groups/"+step.album+"/memories/"+step.mem, ""); rec.Code != 200 {
			t.Fatalf("%s puts %s into %s = %d %s", step.who, step.mem, step.album, rec.Code, rec.Body)
		}
	}

	all := []*sidecar.Memory{mO, mA, mB, mAB, mC}
	name := map[string]string{mO.ID: "mO", mA.ID: "mA", mB.ID: "mB", mAB.ID: "mAB", mC.ID: "mC",
		gA.ID: "gA", gA2.ID: "gA2", gO.ID: "gO"}
	names := func(idList []string) []string {
		out := []string{}
		for _, id := range idList {
			out = append(out, name[id])
		}
		sort.Strings(out)
		return out
	}
	want := map[string]struct {
		memories, albums []string
		groupsOf         map[string][]string // memory → albums its object lists
	}{
		"owner": {sorted("mO", "mA", "mB", "mAB", "mC"), sorted("gA", "gA2", "gO"),
			map[string][]string{"mO": {"gA2"}, "mA": {"gA"}, "mB": {"gO"}, "mAB": {}, "mC": {}}},
		"anna": {sorted("mO", "mA", "mAB"), sorted("gA", "gA2"),
			map[string][]string{"mO": {"gA2"}, "mA": {"gA"}, "mAB": {}}},
		"ben": {sorted("mA", "mB", "mAB"), sorted("gA"),
			map[string][]string{"mA": {"gA"}, "mB": {}, "mAB": {}}},
		"carla": {sorted("mC"), []string{}, map[string][]string{"mC": {}}},
	}
	for who, w := range want {
		// GET /api/v1/memories: only the visible memories, groups filtered.
		rec, ml := e.list(tok[who])
		if rec.Code != 200 || ml.Count != len(ml.Memories) {
			t.Fatalf("%s: list = %d %s", who, rec.Code, rec.Body)
		}
		if got := names(ids(ml.Memories, func(m MemoryObject) string { return m.ID })); !reflect.DeepEqual(got, w.memories) {
			t.Errorf("%s sees memories %v, want %v", who, got, w.memories)
		}
		for _, m := range ml.Memories {
			if got := names(m.Groups); !reflect.DeepEqual(got, sorted(w.groupsOf[name[m.ID]]...)) {
				t.Errorf("%s: %s lists albums %v, want %v", who, name[m.ID], got, w.groupsOf[name[m.ID]])
			}
		}
		// GET /api/v1/groups: only the visible albums.
		var al AlbumList
		rec = e.api(tok[who], "GET", "/api/v1/groups", "")
		if json.Unmarshal(rec.Body.Bytes(), &al); rec.Code != 200 || al.Count != len(al.Groups) {
			t.Fatalf("%s: albums = %d %s", who, rec.Code, rec.Body)
		}
		if got := names(ids(al.Groups, func(a AlbumObject) string { return a.ID })); !reflect.DeepEqual(got, w.albums) {
			t.Errorf("%s sees albums %v, want %v", who, got, w.albums)
		}
		// GET /api/v1/groups/{id}: 200 for a visible album, the same 404 as
		// for a nonexistent one otherwise.
		for _, g := range []AlbumObject{gA, gA2, gO} {
			visible := contains(w.albums, name[g.ID])
			rec := e.api(tok[who], "GET", "/api/v1/groups/"+g.ID, "")
			if visible && rec.Code != 200 || !visible && !sameAsMissing(t, e, tok[who], rec) {
				t.Errorf("%s: GET %s = %d %s", who, name[g.ID], rec.Code, rec.Body)
			}
			// Every memory in a visible album is visible to the caller.
			if visible {
				for _, id := range albumOf(t, rec).MemoryIDs {
					if !contains(w.memories, name[id]) {
						t.Errorf("%s sees album %s holding invisible %s", who, name[g.ID], name[id])
					}
				}
			}
		}
		// PUT and DELETE name a memory: an invisible one is 404 even in a
		// visible album; an invisible album is 404 whatever the memory.
		for _, g := range []AlbumObject{gA, gA2, gO} {
			for _, m := range all {
				for _, method := range []string{"PUT", "DELETE"} {
					rec := e.api(tok[who], method, "/api/v1/groups/"+g.ID+"/memories/"+m.ID, "")
					albumVisible, memVisible := contains(w.albums, name[g.ID]), contains(w.memories, name[m.ID])
					if (!albumVisible || !memVisible) && !sameAsMissing(t, e, tok[who], rec) {
						t.Errorf("%s: %s %s/%s = %d, want the 404 of a missing one", who, method, name[g.ID], name[m.ID], rec.Code)
					}
					if albumVisible && memVisible && rec.Code == 404 {
						t.Errorf("%s: %s %s/%s = 404 although both are visible", who, method, name[g.ID], name[m.ID])
					}
					// Undo any change, so every cell starts from the setup.
					if rec.Code == 200 {
						e.resetMembership(m, name, map[string]string{"mO": gA2.ID, "mA": gA.ID, "mB": gO.ID})
					}
				}
			}
		}
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// sameAsMissing reports whether rec is exactly the answer for an album that
// doesn't exist.
func sameAsMissing(t *testing.T, e *env, token string, rec *httptest.ResponseRecorder) bool {
	t.Helper()
	missing := e.api(token, "GET", "/api/v1/groups/01M9QC0000000000000000000Z", "")
	return rec.Code == 404 && missing.Code == 404 && rec.Body.String() == missing.Body.String()
}

// resetMembership puts a memory back into the setup's album, and only that.
func (e *env) resetMembership(m *sidecar.Memory, name map[string]string, home map[string]string) {
	e.t.Helper()
	back, err := sidecar.Read(e.s.opts.Root, m.Dir())
	if err != nil {
		e.t.Fatal(err)
	}
	back.Groups = []string{}
	if g, ok := home[name[m.ID]]; ok {
		back.Groups = []string{g}
	}
	if err := sidecar.Write(e.s.opts.Root, back); err != nil {
		e.t.Fatal(err)
	}
	if err := e.ix.Upsert(context.Background(), back); err != nil {
		e.t.Fatal(err)
	}
}

// Who may do what (ADR 0023 §5, api.md §3.10): 404 for what the caller
// can't see, 403 for what they see but may not change.
func TestAlbumPermissions(t *testing.T) {
	e := newEnv(t, testConfig())
	owner, anna, ben := e.memberDevice("owner"), e.memberDevice("anna"), e.memberDevice("ben")
	g := e.createAlbum(anna, "Christmas 2026", "ben")
	if g.Owner != "anna" || !reflect.DeepEqual(g.SharedWith, []string{}) || !slug.Valid(g.Slug) ||
		!strings.HasPrefix(g.Slug, "20261212-") || g.LinkState.State != "active" || len(g.MemoryIDs) != 0 {
		t.Fatalf("created album = %+v", g)
	}
	mA := e.putMemory("anna's", "anna", nil)
	mB := e.putMemory("ben's", "ben", nil)
	mO := e.putMemory("owner's", "owner", nil)
	put := func(tok, mem string) int {
		return e.api(tok, "PUT", "/api/v1/groups/"+g.ID+"/memories/"+mem, "").Code
	}
	del := func(tok, mem string) int {
		return e.api(tok, "DELETE", "/api/v1/groups/"+g.ID+"/memories/"+mem, "").Code
	}
	// Ben sees the album and puts in his own upload; not anna's, which he
	// can see only through the album once it is in.
	if c := put(ben, mB.ID); c != 200 {
		t.Fatalf("ben puts his own = %d", c)
	}
	if c := put(anna, mA.ID); c != 200 {
		t.Fatalf("anna puts her own = %d", c)
	}
	if c := put(ben, mA.ID); c != 403 { // visible (in the album), not his
		t.Fatalf("ben puts anna's (visible) = %d", c)
	}
	rec := e.api(ben, "PUT", "/api/v1/groups/"+g.ID+"/memories/"+mA.ID, "")
	if code, _ := errCode(t, rec); code != "forbidden" {
		t.Fatalf("403 code = %s", code)
	}
	if c := put(anna, mO.ID); c != 404 { // the owner's memory is invisible to anna
		t.Fatalf("anna puts the owner's = %d", c)
	}
	if c := put(owner, mO.ID); c != 200 { // the archive's owner puts in anything
		t.Fatalf("owner puts = %d", c)
	}
	if c := put(owner, mO.ID); c != 200 { // idempotent
		t.Fatalf("owner puts again = %d", c)
	}
	// Now anna sees mO through her album; she still may not put it
	// elsewhere, but it is listed for her.
	_, ml := e.list(anna)
	if len(ml.Memories) != 3 {
		t.Fatalf("anna sees %d memories", len(ml.Memories))
	}
	// Taking out: the album's owner and the archive's owner, not ben.
	if c := del(ben, mB.ID); c != 403 {
		t.Fatalf("ben takes out his own = %d", c)
	}
	if c := del(anna, mB.ID); c != 200 {
		t.Fatalf("anna takes out ben's = %d", c)
	}
	// mB was visible to anna only through the album: now it is gone for
	// her, like a memory that doesn't exist.
	if c := del(anna, mB.ID); c != 404 {
		t.Fatalf("anna takes out again = %d", c)
	}
	if c := del(owner, mO.ID); c != 200 {
		t.Fatalf("owner takes out = %d", c)
	}
	if c := del(owner, mO.ID); c != 200 { // idempotent
		t.Fatalf("owner takes out again = %d", c)
	}
	got := albumOf(t, e.api(anna, "GET", "/api/v1/groups/"+g.ID, ""))
	if !reflect.DeepEqual(got.MemoryIDs, []string{mA.ID}) {
		t.Fatalf("memory_ids = %v", got.MemoryIDs)
	}
	// The sidecar is the record: mB's groups lost the album, mA's has it.
	if back, _ := sidecar.Read(e.s.opts.Root, mB.Dir()); back.InGroup(g.ID) {
		t.Fatal("mB's sidecar still names the album")
	}
	if back, _ := sidecar.Read(e.s.opts.Root, mA.Dir()); !back.InGroup(g.ID) {
		t.Fatal("mA's sidecar lost the album")
	}

	// PATCH: anna and the owner; ben sees it but may not (403).
	if rec := e.api(ben, "PATCH", "/api/v1/groups/"+g.ID, `{"title": "Mine now"}`); rec.Code != 403 {
		t.Fatalf("ben renames = %d %s", rec.Code, rec.Body)
	}
	rec = e.api(anna, "PATCH", "/api/v1/groups/"+g.ID, `{"title": "  Christmas at Grandma's ", "description": "All of us.", "shared_with": ["ben", "owner", "ben", "anna"]}`)
	got = albumOf(t, rec)
	if rec.Code != 200 || got.Title != "Christmas at Grandma's" || got.Description != "All of us." ||
		!reflect.DeepEqual(got.SharedWith, []string{"ben", "owner"}) {
		t.Fatalf("anna's patch = %d %+v", rec.Code, got)
	}
	gs, err := sidecar.ReadGroup(e.s.opts.Root, g.ID)
	if err != nil || gs.Title != "Christmas at Grandma's" || !reflect.DeepEqual(gs.SharedWith, []string{"ben", "owner"}) || gs.Owner != "anna" {
		t.Fatalf("group.json = %+v %v", gs, err)
	}
	rec = e.api(owner, "PATCH", "/api/v1/groups/"+g.ID, `{"description": "", "shared_with": []}`)
	if got = albumOf(t, rec); got.Description != "" || len(got.SharedWith) != 0 {
		t.Fatalf("owner's patch = %+v", got)
	}
	// Unshared: ben no longer sees it, and the answers are 404.
	if rec := e.api(ben, "GET", "/api/v1/groups/"+g.ID, ""); !sameAsMissing(t, e, ben, rec) {
		t.Fatalf("ben after unsharing = %d", rec.Code)
	}
	if rec := e.api(ben, "PATCH", "/api/v1/groups/"+g.ID, `{"title": "x"}`); !sameAsMissing(t, e, ben, rec) {
		t.Fatalf("ben patches an invisible album = %d", rec.Code)
	}

	// Validation.
	for _, c := range []struct{ body, field string }{
		{`{"title": ""}`, "title"},
		{`{"title": 5}`, "title"},
		{`{"title": "` + strings.Repeat("x", 201) + `"}`, "title"},
		{`{"description": "` + strings.Repeat("x", 4001) + `"}`, "description"},
		{`{"shared_with": "ben"}`, "shared_with"},
		{`{"shared_with": ["nobody"]}`, "shared_with"},
		{`{"shared_with": ["Ben"]}`, "shared_with"},
	} {
		rec := e.api(anna, "PATCH", "/api/v1/groups/"+g.ID, c.body)
		code, details := errCode(t, rec)
		if rec.Code != 400 || code != "invalid_request" || details["field"] != c.field {
			t.Errorf("patch %s = %d %s %v", c.body, rec.Code, code, details)
		}
	}
	for _, body := range []string{`{}`, `{"title": "   "}`, `{"description": "no title"}`} {
		if rec := e.api(anna, "POST", "/api/v1/groups", body); rec.Code != 400 {
			t.Errorf("create %s = %d", body, rec.Code)
		}
	}
	// Bad IDs are plain 404s; wrong methods 405.
	for _, p := range []string{"/api/v1/groups/nope", "/api/v1/groups/" + g.ID + "/memories/nope", "/api/v1/groups/01M9QC0000000000000000000Z/memories/" + mA.ID} {
		method := "GET"
		if strings.Contains(p, "/memories/") {
			method = "PUT"
		}
		if rec := e.api(anna, method, p, ""); rec.Code != 404 {
			t.Errorf("%s %s = %d", method, p, rec.Code)
		}
	}
	for _, c := range []struct{ method, path, allow string }{
		{"DELETE", "/api/v1/groups", "GET, HEAD, POST"},
		{"POST", "/api/v1/groups/" + g.ID, "GET, HEAD, PATCH"},
		{"GET", "/api/v1/groups/" + g.ID + "/memories/" + mA.ID, "PUT, DELETE"},
		{"POST", "/api/v1/me", "GET, HEAD"},
		{"POST", "/api/v1/members", "GET, HEAD"},
	} {
		if rec := e.api(anna, c.method, c.path, ""); rec.Code != 405 || rec.Header().Get("Allow") != c.allow {
			t.Errorf("%s %s = %d Allow=%q", c.method, c.path, rec.Code, rec.Header().Get("Allow"))
		}
	}
	// No token: 401 everywhere.
	for _, p := range []string{"/api/v1/groups", "/api/v1/groups/" + g.ID, "/api/v1/me", "/api/v1/members"} {
		if rec := e.api("", "GET", p, ""); rec.Code != 401 {
			t.Errorf("GET %s without a token = %d", p, rec.Code)
		}
	}
}

// An album with the app's own ID (feature album_ids, ADR 0026 §7): sending it
// again changes nothing, and nobody gets at somebody else's album with it.
func TestCreateAlbumWithOwnID(t *testing.T) {
	e := newEnv(t, testConfig())
	anna, ben := e.memberDevice("anna"), e.memberDevice("ben")
	id, _ := ulid.New(e.clock.Now(), nil)
	create := func(tok, id, title string) *httptest.ResponseRecorder {
		return e.api(tok, "POST", "/api/v1/groups", fmt.Sprintf(`{"title": %q, "id": %q}`, title, id))
	}
	rec := create(anna, id, "Lake")
	if rec.Code != 201 {
		t.Fatalf("create = %d %s", rec.Code, rec.Body)
	}
	first := albumOf(t, rec)
	if first.ID != id || first.Title != "Lake" || first.Owner != "anna" {
		t.Fatalf("created = %+v", first)
	}
	// Renamed meanwhile: the late repeat answers with the album as it is.
	if rec := e.api(anna, "PATCH", "/api/v1/groups/"+id, `{"title": "The lake"}`); rec.Code != 200 {
		t.Fatal(rec.Code)
	}
	m := e.putMemory("anna's", "anna", nil, id)
	rec = create(anna, id, "Lake")
	if again := albumOf(t, rec); rec.Code != 200 || again.Title != "The lake" || again.Slug != first.Slug ||
		!reflect.DeepEqual(again.MemoryIDs, []string{m.ID}) {
		t.Fatalf("repeat = %d %+v", rec.Code, again)
	}
	rec = create(ben, id, "Mine now")
	if code, _ := errCode(t, rec); rec.Code != 400 || code != "invalid_request" || strings.Contains(rec.Body.String(), "lake") {
		t.Fatalf("somebody else's ID = %d %s", rec.Code, rec.Body)
	}
	for _, bad := range []string{"", "x", "../../" + id, strings.ToLower(id), id + "0"} {
		if rec := create(anna, bad, "Bad"); rec.Code != 400 {
			t.Errorf("id %q = %d %s", bad, rec.Code, rec.Body)
		}
	}
	// The first call wrote the file but not the index row: the repeat makes up for it, so that a
	// memory can go in.
	half, _ := ulid.New(e.clock.Now(), nil)
	if rec := create(anna, half, "Half"); rec.Code != 201 {
		t.Fatal(rec.Code)
	}
	if _, err := e.ix.DB().Exec(`DELETE FROM group_index WHERE id = ?`, half); err != nil {
		t.Fatal(err)
	}
	if rec := create(anna, half, "Half"); rec.Code != 200 {
		t.Fatalf("repeat without a row = %d %s", rec.Code, rec.Body)
	}
	if rec := e.api(anna, "GET", "/api/v1/groups/"+half, ""); rec.Code != 200 {
		t.Fatalf("the album after the repeat = %d", rec.Code)
	}
	// Two sends at once, as after a timeout, still make one album.
	twice, _ := ulid.New(e.clock.Now(), nil)
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i := range codes {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = create(anna, twice, "Twice").Code
		}()
	}
	wg.Wait()
	sort.Ints(codes)
	if !reflect.DeepEqual(codes, []int{200, 201}) {
		t.Fatalf("two at once = %v", codes)
	}
}

// Two members changing one memory's sidecar at once (an album membership
// and a second album) never lose each other's change.
func TestConcurrentMembershipChanges(t *testing.T) {
	e := newEnv(t, testConfig())
	owner := e.memberDevice("owner")
	m := e.putMemory("shared", "owner", nil)
	var albums []AlbumObject
	for i := 0; i < 8; i++ {
		albums = append(albums, e.createAlbum(owner, fmt.Sprintf("Album %d", i)))
	}
	var wg sync.WaitGroup
	for _, a := range albums {
		wg.Add(1)
		go func(a AlbumObject) {
			defer wg.Done()
			if rec := e.api(owner, "PUT", "/api/v1/groups/"+a.ID+"/memories/"+m.ID, ""); rec.Code != 200 {
				t.Errorf("PUT = %d", rec.Code)
			}
		}(a)
	}
	wg.Wait()
	back, err := sidecar.Read(e.s.opts.Root, m.Dir())
	if err != nil || len(back.Groups) != len(albums) {
		t.Fatalf("groups after concurrent adds = %v %v", back.Groups, err)
	}
}

// GET /api/v1/me and GET /api/v1/members (api.md §3.8).
func TestMeAndMembers(t *testing.T) {
	e := newEnv(t, testConfig())
	anna := e.memberDevice("anna")
	e.memberDevice("ben")
	ctx := context.Background()
	e.store.RenameMember(ctx, "owner", "Grandpa's archive")
	e.store.CreateMember(ctx, "carla", "Carla", e.clock.Now())
	e.store.RevokeMember(ctx, "carla", e.clock.Now())

	rec := e.api(anna, "GET", "/api/v1/me", "")
	var me MeResponse
	if json.Unmarshal(rec.Body.Bytes(), &me); rec.Code != 200 || me.Member != (MemberObject{"anna", "Anna", "member"}) ||
		me.Device.Name != "anna's phone" || !ulid.Valid(me.Device.ID) || !offsetTime.MatchString(me.Device.PairedAt) {
		t.Fatalf("me = %d %s", rec.Code, rec.Body)
	}
	rec = e.api(anna, "GET", "/api/v1/members", "")
	var ms MembersResponse
	json.Unmarshal(rec.Body.Bytes(), &ms)
	want := []MemberObject{{"owner", "Grandpa's archive", "owner"}, {"anna", "Anna", "member"}, {"ben", "Ben", "member"}}
	if rec.Code != 200 || !reflect.DeepEqual(ms.Members, want) {
		t.Fatalf("members = %d %s", rec.Code, rec.Body)
	}
	var raw map[string]any
	json.Unmarshal(e.api(anna, "GET", "/api/v1/me", "").Body.Bytes(), &raw)
	for _, k := range []string{"member", "device"} {
		if raw[k] == nil {
			t.Errorf("me lacks %q", k)
		}
	}
}

// Finalise of bytes another member already uploaded (ADR 0023 §6, api.md
// §3.4 step 2): 200 with that memory, the caller added to also_uploaded_by
// (sidecar and index), so it becomes visible to them; nothing else changes.
func TestFinaliseDuplicateAcrossMembers(t *testing.T) {
	e := newEnv(t, testConfig())
	anna, ben := e.memberDevice("anna"), e.memberDevice("ben")
	data := readClip(t, testmedia.Video(t, t.TempDir(), "clip.mp4"))
	sha := sum(data)

	rec := e.finalise(anna, e.upload(anna, data, clipMeta(data)), sha, "title", "Anna's title")
	if rec.Code != 201 {
		t.Fatalf("anna's finalise = %d %s", rec.Code, rec.Body)
	}
	first := memoryOf(t, rec)
	if first.UploadedBy != "anna" || first.AlsoUploadedBy != nil {
		t.Fatalf("anna's memory = %+v", first)
	}
	var raw map[string]any
	json.Unmarshal(rec.Body.Bytes(), &raw)
	if _, ok := raw["memory"].(map[string]any)["also_uploaded_by"]; ok {
		t.Fatal("also_uploaded_by is present although empty")
	}
	if _, ml := e.list(ben); len(ml.Memories) != 0 {
		t.Fatalf("ben sees anna's memory before uploading it: %+v", ml.Memories)
	}

	rec = e.finalise(ben, e.upload(ben, data, clipMeta(data)), sha, "title", "Ben's title")
	if rec.Code != 200 {
		t.Fatalf("ben's finalise = %d %s", rec.Code, rec.Body)
	}
	dup := memoryOf(t, rec)
	if dup.ID != first.ID || dup.Title != "Anna's title" || dup.UploadedBy != "anna" || !reflect.DeepEqual(dup.AlsoUploadedBy, []string{"ben"}) {
		t.Fatalf("ben's answer = %+v", dup)
	}
	if _, ml := e.list(ben); len(ml.Memories) != 1 || ml.Memories[0].ID != first.ID {
		t.Fatalf("ben's list = %+v", ml.Memories)
	}
	sc, err := sidecar.Read(e.s.opts.Root, dataroot.MemoryDir(first.ID, mustULIDTime(t, first.ID)))
	if err != nil || !reflect.DeepEqual(sc.AlsoUploadedBy, []string{"ben"}) || sc.UploadedBy != "anna" {
		t.Fatalf("sidecar = %+v %v", sc, err)
	}
	// Again (a retry, or anna, the uploader): nothing more is added.
	for _, tok := range []string{ben, anna} {
		rec = e.finalise(tok, "gone", sha)
		if got := memoryOf(t, rec); rec.Code != 200 || !reflect.DeepEqual(got.AlsoUploadedBy, []string{"ben"}) {
			t.Fatalf("repeat = %d %+v", rec.Code, got)
		}
	}
	// The owner's duplicate makes the owner an uploader too (a fact, though
	// the owner sees everything anyway).
	owner := e.memberDevice("owner")
	if got := memoryOf(t, e.finalise(owner, "gone", sha)); !reflect.DeepEqual(got.AlsoUploadedBy, []string{"ben", "owner"}) {
		t.Fatalf("owner's duplicate = %+v", got)
	}
	if len(e.memoryDirs()) != 1 {
		t.Fatalf("%d memory directories", len(e.memoryDirs()))
	}
	// Ben can now put it into an album of his own (his upload, too).
	g := e.createAlbum(ben, "Ben's")
	if rec := e.api(ben, "PUT", "/api/v1/groups/"+g.ID+"/memories/"+first.ID, ""); rec.Code != 200 {
		t.Fatalf("ben puts the shared upload = %d", rec.Code)
	}
}

func mustULIDTime(t *testing.T, id string) time.Time {
	t.Helper()
	ts, err := ulid.Time(id)
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

// A memory finalised by a member names that member as its uploader, and is
// invisible to the others until shared.
func TestFinaliseRecordsTheMember(t *testing.T) {
	e := newEnv(t, testConfig())
	anna, ben := e.memberDevice("anna"), e.memberDevice("ben")
	data := readClip(t, testmedia.Video(t, t.TempDir(), "clip.mp4"))
	rec := e.finalise(anna, e.upload(anna, data, clipMeta(data)), sum(data))
	m := memoryOf(t, rec)
	if rec.Code != 201 || m.UploadedBy != "anna" || !reflect.DeepEqual(m.Groups, []string{}) {
		t.Fatalf("finalise = %d %+v", rec.Code, m)
	}
	if _, ml := e.list(ben); len(ml.Memories) != 0 {
		t.Fatal("ben sees anna's upload")
	}
	g := e.createAlbum(anna, "For Ben", "ben")
	if rec := e.api(anna, "PUT", "/api/v1/groups/"+g.ID+"/memories/"+m.ID, ""); rec.Code != 200 {
		t.Fatalf("put = %d", rec.Code)
	}
	_, ml := e.list(ben)
	if len(ml.Memories) != 1 || !reflect.DeepEqual(ml.Memories[0].Groups, []string{g.ID}) {
		t.Fatalf("ben's list after sharing = %+v", ml.Memories)
	}
	// A device of a revoked member gets 401 on its next request.
	e.store.RevokeMember(context.Background(), "ben", e.clock.Now())
	if rec, _ := e.list(ben); rec.Code != 401 {
		t.Fatalf("revoked member's device = %d", rec.Code)
	}
}
