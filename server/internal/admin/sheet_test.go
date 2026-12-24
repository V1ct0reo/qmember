package admin

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/testmedia"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

func sheetOf(t *testing.T, rec *httptest.ResponseRecorder) Sheet {
	t.Helper()
	var sh Sheet
	if err := json.Unmarshal(rec.Body.Bytes(), &sh); err != nil || rec.Code != 200 {
		t.Fatalf("not a sheet (%d): %s", rec.Code, rec.Body)
	}
	return sh
}

func TestSheet(t *testing.T) {
	e := newEnv(t, testConfig())
	anna, ben := e.memberDevice("anna"), e.memberDevice("ben")
	shared := e.createAlbum(anna, "Shared", "ben")
	secret := e.createAlbum(anna, "Secret")
	m := e.putMemory("Seen", "anna", nil, shared.ID)
	own := e.putMemory("Ben's own", "ben", nil)
	hidden := e.putMemory("Hidden", "anna", nil)
	const path = "/api/v1/me/sheet"

	empty := e.api(ben, "GET", path, "").Body.String()
	if empty != `{"items":[],"format":"a4-12","look":null,"paper":"pocket","last_look":null}` {
		t.Fatalf("a new member's sheet = %s", empty)
	}
	shelf := albumOf(t, e.api(ben, "POST", "/api/v1/groups", `{"title": "Ben's shelf", "shelf": true}`))
	item := func(scope, id, more string) string {
		return fmt.Sprintf(`{"target": {"scope": %q, "id": %q}%s}`, scope, id, more)
	}
	body := `{"items": [` + strings.Join([]string{
		item("memory", m.ID, `, "title": "", "line": "He was twelve.", "shelf_id": "`+shelf.ID+`"`),
		item("memory", hidden.ID, ""),
		item("group", secret.ID, ""),
		item("memory", "01M9NB4PXRV8N2QK4R7T1W9XAB", ""),
		item("group", shared.ID, ""),
		item("memory", own.ID, `, "shelf_id": "`+secret.ID+`"`),
	}, ",") + `], "format": "a4-24", "look": {"dots": "round", "ink": "DECADE", "future": 1}, "paper": "mini", "last_look": {"template": "ticket"}}`
	put := sheetOf(t, e.api(ben, "PUT", path, strings.Replace(body, "DECADE", "decade", 1)))
	if len(put.Items) != 3 || put.Items[0].Target.ID != m.ID || *put.Items[0].Title != "" || put.Items[0].Line != "He was twelve." || put.Items[0].ShelfID != shelf.ID ||
		put.Items[1].Target.ID != shared.ID || put.Items[1].Title != nil || put.Items[2].ShelfID != "" ||
		put.Format != "a4-24" || put.Paper != "mini" || put.Look.Dots != "round" || put.Look.Ink != "decade" || put.Look.Size != 0.75 || put.LastLook.Template != "ticket" {
		t.Fatalf("PUT = %+v look %+v", put, put.Look)
	}
	// The same on every phone of the member, and nobody else's.
	raw := e.api(e.memberDevice("ben"), "GET", path, "").Body.String()
	if got := sheetOf(t, e.api(ben, "GET", path, "")); len(got.Items) != 3 || strings.Contains(raw, hidden.ID) || strings.Contains(raw, secret.ID) {
		t.Fatalf("GET = %s", raw)
	}
	if e.api(anna, "GET", path, "").Body.String() != empty {
		t.Fatal("anna sees ben's sheet")
	}
	// Unshared: what ben can't see any more is gone from his sheet.
	e.api(anna, "PATCH", "/api/v1/groups/"+shared.ID, `{"shared_with": []}`)
	if got := sheetOf(t, e.api(ben, "GET", path, "")); len(got.Items) != 1 || got.Items[0].Target.ID != own.ID {
		t.Fatalf("after unsharing = %+v", got)
	}
	// An empty sheet has no look; the look used last stays.
	if got := sheetOf(t, e.api(ben, "PUT", path, `{"items": [], "look": {}, "last_look": {}}`)); got.Look != nil || got.LastLook == nil || got.Format != "a4-12" {
		t.Fatalf("emptied = %+v", got)
	}

	// 200 items with long words fit, although they are far above 64 KiB.
	var many []string
	now := e.clock.Now()
	for i := 0; i < 201; i++ {
		id, _ := ulid.New(now, nil)
		many = append(many, item("memory", id, `, "title": "`+strings.Repeat("ä", 200)+`", "line": "`+strings.Repeat("ö", 200)+`"`))
	}
	if rec := e.api(ben, "PUT", path, `{"items": [`+strings.Join(many[:200], ",")+`]}`); rec.Code != 200 {
		t.Fatalf("200 items = %d %s", rec.Code, rec.Body)
	}
	for body, field := range map[string]string{
		`{"items": [` + strings.Join(many, ",") + `]}`:                                            "items",
		`{"items": [{"target": {"scope": "share", "id": "x"}}]}`:                                  "items[0].target",
		`{"items": [{"title": "x"}]}`:                                                             "items[0].target",
		`{"items": [` + item("memory", own.ID, "") + `,` + item("memory", own.ID, "") + `]}`:      "items[1].target",
		`{"items": [` + item("memory", own.ID, `, "title": 1`) + `]}`:                             "items[0].title",
		`{"items": [` + item("memory", own.ID, `, "line": "`+strings.Repeat("x", 201)+`"`) + `]}`: "items[0].line",
		`{"items": [` + item("memory", own.ID, `, "shelf_id": "x"`) + `]}`:                        "items[0].shelf_id",
		`{"format": "pocket"}`:                 "format",
		`{"format": "a5"}`:                     "format",
		`{"paper": "a4-12"}`:                   "paper",
		`{"look": {"ink": "red\"/><script>"}}`: "look.ink",
		`{"look": {"size": 1.5}}`:              "look.size",
		`{"look": {"show_date": "yes"}}`:       "look.show_date",
		`{"look": []}`:                         "look",
		`{"last_look": {"dots": "heart"}}`:     "last_look.dots",
	} {
		rec := e.api(ben, "PUT", path, body)
		if code, details := errCode(t, rec); rec.Code != 400 || code != "invalid_request" || details["field"] != field {
			t.Errorf("%.90s = %d %s %v, want %s", body, rec.Code, code, details, field)
		}
	}
	if rec := e.api("", "GET", path, ""); rec.Code != 401 {
		t.Fatalf("without a token = %d", rec.Code)
	}
}

// Finalise's groups (api.md §3.4): the memory goes into each album the
// caller can see, on 201 and on 200; other IDs never block an upload.
func TestFinaliseIntoAlbums(t *testing.T) {
	e := newEnv(t, testConfig())
	anna, ben := e.memberDevice("anna"), e.memberDevice("ben")
	mine := e.createAlbum(ben, "Mine")
	shared := e.createAlbum(anna, "Shared", "ben")
	secret := e.createAlbum(anna, "Secret")
	data := readClip(t, testmedia.AudioM4A(t, t.TempDir(), "a.m4a"))
	body := func(id string, groups ...string) map[string]any {
		return map[string]any{"upload_id": id, "sha256": sum(data), "groups": groups}
	}
	rec := e.finaliseBody(ben, body(e.upload(ben, data, clipMeta(data)), shared.ID, secret.ID, "nonsense", shared.ID, "01M9NB4PXRV8N2QK4R7T1W9XAB"))
	got := memoryOf(t, rec)
	if rec.Code != 201 || len(got.Groups) != 1 || got.Groups[0] != shared.ID {
		t.Fatalf("201 = %d %+v", rec.Code, got.Groups)
	}
	sc, err := sidecar.Read(e.s.opts.Root, strings.TrimPrefix(e.memoryDirs()[0], e.s.opts.Root.Dir()+"/"))
	if err != nil || len(sc.Groups) != 1 {
		t.Fatalf("sidecar groups = %v %v", sc, err)
	}
	// The retry, and an album the first request didn't name.
	rec = e.finaliseBody(ben, body("gone", mine.ID, shared.ID))
	if got := memoryOf(t, rec); rec.Code != 200 || len(got.Groups) != 2 {
		t.Fatalf("200 = %d %+v", rec.Code, got.Groups)
	}
	// anna finalises the same bytes: she becomes an uploader and may then put it into her own album.
	rec = e.finaliseBody(anna, body("gone", secret.ID, mine.ID))
	if got := memoryOf(t, rec); rec.Code != 200 || len(got.Groups) != 2 || len(got.AlsoUploadedBy) != 1 {
		t.Fatalf("anna's = %d %+v", rec.Code, got)
	}
	sc, _ = sidecar.Read(e.s.opts.Root, strings.TrimPrefix(e.memoryDirs()[0], e.s.opts.Root.Dir()+"/"))
	if len(sc.Groups) != 3 {
		t.Fatalf("sidecar groups = %v", sc.Groups)
	}
	for _, groups := range []any{"x", []int{1}, make([]string, 21)} {
		rec := e.finaliseBody(ben, map[string]any{"upload_id": "x", "sha256": sum(data), "groups": groups})
		if code, d := errCode(t, rec); rec.Code != 400 || code != "invalid_request" || d["field"] != "groups" {
			t.Errorf("groups %v = %d %v", groups, rec.Code, d)
		}
	}
}
