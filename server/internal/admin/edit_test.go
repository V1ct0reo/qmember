package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
)

// onDisk reads a memory's sidecar, the system of record.
func (e *env) onDisk(m *sidecar.Memory) *sidecar.Memory {
	e.t.Helper()
	got, err := sidecar.Read(e.s.opts.Root, m.Dir())
	if err != nil {
		e.t.Fatal(err)
	}
	return got
}

func (e *env) edit(token, id, body string) (MemoryObject, int) {
	e.t.Helper()
	rec := e.api(token, "PATCH", "/api/v1/memories/"+id, body)
	if rec.Code != 200 {
		return MemoryObject{}, rec.Code
	}
	return memoryOf(e.t, rec), 200
}

// Who may write on the back (api.md §3.12): whoever can see the memory. For
// everybody else it doesn't exist, whatever the body says.
func TestEditWhoMay(t *testing.T) {
	e := newEnv(t, testConfig())
	owner, anna, ben, carla := e.memberDevice("owner"), e.memberDevice("anna"), e.memberDevice("ben"), e.memberDevice("carla")
	g := e.createAlbum(anna, "Shared", "ben")
	m := e.putMemory("Before", "anna", nil, g.ID)

	for tok, who := range map[string]string{owner: "owner", anna: "anna", ben: "ben"} {
		got, code := e.edit(tok, m.ID, `{"title": "By `+who+`", "note": "Told by `+who+`"}`)
		if code != 200 || got.Title != "By "+who || got.NoteBy != who {
			t.Fatalf("%s: %d %+v", who, code, got)
		}
		if sc := e.onDisk(m); sc.Title != "By "+who || sc.NoteBy != who || sc.UploadedBy != "anna" {
			t.Fatalf("%s: sidecar %+v", who, sc)
		}
	}
	missing := e.api(carla, "PATCH", "/api/v1/memories/01M9NB4PXRV8N2QK4R7T1W9XAB", `{"title": "x"}`)
	for _, body := range []string{`{"title": "x"}`, `{"title": 5}`, `nonsense`} {
		rec := e.api(carla, "PATCH", "/api/v1/memories/"+m.ID, body)
		if rec.Code != 404 || rec.Body.String() != missing.Body.String() {
			t.Fatalf("carla with %s = %d %s", body, rec.Code, rec.Body)
		}
	}
	for _, id := range []string{"nope", strings.ToLower(m.ID), g.ID} {
		if rec := e.api(owner, "PATCH", "/api/v1/memories/"+id, `{"title": "x"}`); rec.Code != 404 {
			t.Fatalf("id %q = %d", id, rec.Code)
		}
	}
	if rec := e.api("", "PATCH", "/api/v1/memories/"+m.ID, `{"title": "x"}`); rec.Code != 401 {
		t.Fatalf("without a token = %d", rec.Code)
	}
	if rec := e.api(owner, "DELETE", "/api/v1/memories/"+m.ID, ""); rec.Code != 405 || rec.Header().Get("Allow") != "PATCH" {
		t.Fatalf("DELETE = %d %v", rec.Code, rec.Header())
	}
	if e.onDisk(m).LinkState.State != sidecar.StateActive {
		t.Fatal("an edit changed the link state")
	}
}

func TestEditFields(t *testing.T) {
	e := newEnv(t, testConfig())
	anna, ben := e.memberDevice("anna"), e.memberDevice("ben")
	g := e.createAlbum(anna, "Shared", "ben")
	m := e.putMemory("Before", "anna", nil, g.ID)

	got, code := e.edit(anna, m.ID, `{"title": "  Low tide ", "note": "Four jumpers.\r\nIn July.", "people": ["Elsa", " Karl ", "Elsa"],
		"tags": ["Lake", "lake", "BOAT"], "note_by": "ben", "slug": "x", "link_state": {"state": "removed"}, "uploaded_by": "ben"}`)
	if code != 200 || got.Title != "Low tide" || got.Note != "Four jumpers.\nIn July." || got.NoteBy != "anna" ||
		!reflect.DeepEqual(got.People, []string{"Elsa", "Karl"}) || !reflect.DeepEqual(got.Tags, []string{"lake", "boat"}) ||
		got.Slug != m.Slug || got.LinkState.State != "active" || got.UploadedBy != "anna" {
		t.Fatalf("edit = %d %+v", code, got)
	}
	// ben tags it: the story stays anna's.
	if got, _ = e.edit(ben, m.ID, `{"tags": [], "note": null, "title": "Ebb"}`); got.NoteBy != "anna" || got.Tags != nil || got.Note == "" {
		t.Fatalf("a tag change touched the note: %+v", got)
	}
	// The same words again are no change of writer, and write nothing.
	before, _ := os.Stat(e.s.opts.Root.Abs(m.Dir() + "/memory.json"))
	csvBefore, _ := os.Stat(e.s.opts.Root.Abs(dataroot.IndexCSV))
	if got, _ = e.edit(ben, m.ID, `{"note": "Four jumpers.\nIn July.", "title": "Ebb", "people": ["Elsa", "Karl"]}`); got.NoteBy != "anna" {
		t.Fatalf("note_by = %q", got.NoteBy)
	}
	e.edit(ben, m.ID, `{}`)
	after, _ := os.Stat(e.s.opts.Root.Abs(m.Dir() + "/memory.json"))
	csvAfter, _ := os.Stat(e.s.opts.Root.Abs(dataroot.IndexCSV))
	if !os.SameFile(before, after) || !os.SameFile(csvBefore, csvAfter) {
		t.Fatal("an edit that changes nothing rewrote a file")
	}
	// INDEX.csv follows a title.
	if b, _ := os.ReadFile(e.s.opts.Root.Abs(dataroot.IndexCSV)); !bytes.Contains(b, []byte(m.Slug)) || !bytes.Contains(b, []byte(",Ebb,")) {
		t.Fatalf("INDEX.csv = %s", b)
	}
	// Removing the note removes its writer.
	if got, _ = e.edit(ben, m.ID, `{"note": ""}`); got.Note != "" || got.NoteBy != "" {
		t.Fatalf("removed note = %+v", got)
	}
	if b, _ := os.ReadFile(e.s.opts.Root.Abs(m.Dir() + "/memory.json")); bytes.Contains(b, []byte("note")) || bytes.Contains(b, []byte("tags")) {
		t.Fatalf("empty fields are written: %s", b)
	}
	// The list and the sidecar agree.
	if _, ml := e.list(ben); len(ml.Memories) != 1 || ml.Memories[0].Title != "Ebb" {
		t.Fatalf("list = %+v", ml)
	}

	long := func(n int) string { return strings.Repeat("ä", n) }
	many := func(n int) string {
		var l []string
		for i := 0; i < n; i++ {
			l = append(l, strings.Repeat("x", i+1))
		}
		b, _ := json.Marshal(l)
		return string(b)
	}
	for body, field := range map[string]string{
		`{"title": 5}`:                                 "title",
		`{"title": "` + long(201) + `"}`:               "title",
		`{"note": "` + long(4001) + `"}`:               "note",
		`{"people": "Elsa"}`:                           "people",
		`{"people": [""]}`:                             "people",
		`{"people": ["` + long(101) + `"]}`:            "people",
		`{"people": ` + many(51) + `}`:                 "people",
		`{"tags": ["` + long(61) + `"]}`:               "tags",
		`{"tags": ` + many(51) + `}`:                   "tags",
		`{"tags": [null]}`:                             "tags",
		`{"recorded_at": "1987-06-01T00:00:00+02:00"}`: "recorded_at_precision",
		`{"date_label": "Summer 1987"}`:                "recorded_at_precision",
		`{"recorded_at_precision": "season"}`:          "recorded_at_precision",
		`{"recorded_at_precision": "year"}`:            "recorded_at",
		`{"recorded_at_precision": "unknown", "recorded_at": "1987-06-01T00:00:00+02:00"}`:                            "recorded_at",
		`{"recorded_at_precision": "year", "recorded_at": "1987"}`:                                                    "recorded_at",
		`{"recorded_at_precision": "year", "recorded_at": "0000-01-01T00:00:00Z"}`:                                    "recorded_at",
		`{"recorded_at_precision": "year", "recorded_at": "1987-01-01T00:00:00Z", "date_label": "` + long(101) + `"}`: "date_label",
	} {
		rec := e.api(anna, "PATCH", "/api/v1/memories/"+m.ID, body)
		code, details := errCode(t, rec)
		if rec.Code != 400 || code != "invalid_request" || details["field"] != field {
			t.Errorf("%.80s = %d %s %v, want field %s", body, rec.Code, code, details, field)
		}
	}
}

// ADR 0003: a corrected date re-mints the slug until the first print; from
// then on the slug is frozen and only the date changes.
func TestEditDateReminting(t *testing.T) {
	e := newEnv(t, testConfig())
	anna := e.memberDevice("anna")
	m := e.putMemory("Swim", "anna", nil)
	page := func(sl string) bool {
		_, found, err := e.ix.LookupKey(context.Background(), slug.Key(sl))
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	// The same day at another precision, and a label: the date part stays.
	got, code := e.edit(anna, m.ID, `{"recorded_at": "2026-12-12T00:00:00+01:00", "recorded_at_precision": "day", "date_label": "The third Advent"}`)
	if code != 200 || got.Slug != m.Slug || got.DateLabel != "The third Advent" || got.RecordedAtPrecision != "day" {
		t.Fatalf("same day = %d %+v", code, got)
	}
	// Another date: a new slug, in the answer, the paths, the index and INDEX.csv.
	got, _ = e.edit(anna, m.ID, `{"recorded_at": "1987-06-01T00:00:00.5+02:00", "recorded_at_precision": "month", "date_label": "Summer 1987"}`)
	if got.Slug == m.Slug || !strings.HasPrefix(got.Slug, "19870600-") || !slug.Valid(got.Slug) || got.Paths.Page != "/m/"+got.Slug ||
		*got.RecordedAt != "1987-06-01T00:00:00+02:00" || got.DateLabel != "Summer 1987" {
		t.Fatalf("re-minted = %+v", got)
	}
	if sc := e.onDisk(m); sc.Slug != got.Slug || sc.ID != m.ID {
		t.Fatalf("sidecar = %+v", sc)
	}
	if page(m.Slug) || !page(got.Slug) {
		t.Fatal("the index still knows the old slug, or not the new one")
	}
	if b, _ := os.ReadFile(e.s.opts.Root.Abs(dataroot.IndexCSV)); bytes.Contains(b, []byte(m.Slug)) || !bytes.Contains(b, []byte(got.Slug)) {
		t.Fatalf("INDEX.csv = %s", b)
	}
	// The date is replaced as a whole: without a label the old one goes.
	second, _ := e.edit(anna, m.ID, `{"recorded_at_precision": "unknown"}`)
	if !strings.HasPrefix(second.Slug, "00000000-") || second.RecordedAt != nil || second.DateLabel != "" {
		t.Fatalf("unknown date = %+v", second)
	}

	// Printed: the date still changes, the slug never again.
	sc := e.onDisk(m)
	sc.PrintBatches = []string{"01M9QBZ3K4D7N8P2R5S6T9V0WX"}
	if err := sidecar.Write(e.s.opts.Root, sc); err != nil {
		t.Fatal(err)
	}
	got, _ = e.edit(anna, m.ID, `{"recorded_at": "1975-01-01T00:00:00+01:00", "recorded_at_precision": "year", "date_label": "Around 1975"}`)
	if got.Slug != second.Slug || *got.RecordedAt != "1975-01-01T00:00:00+01:00" {
		t.Fatalf("a printed memory's slug changed: %+v", got)
	}
	if e.onDisk(m).PrintBatches == nil {
		t.Fatal("the edit lost print_batches")
	}
	if strings.Contains(e.logs.String(), got.Slug) || strings.Contains(e.logs.String(), m.Slug) {
		t.Fatal("a slug is in the log")
	}
}

// An edit whose index row could not be written answers 500; the retry finds
// the sidecar already changed and still has to repair the row.
func TestEditRepairsTheIndex(t *testing.T) {
	e := newEnv(t, testConfig())
	anna := e.memberDevice("anna")
	m := e.putMemory("Before", "anna", nil)
	sc := e.onDisk(m)
	sc.Title = "After"
	if err := sidecar.Write(e.s.opts.Root, sc); err != nil {
		t.Fatal(err)
	}
	e.edit(anna, m.ID, `{"title": "After"}`)
	if _, ml := e.list(anna); ml.Memories[0].Title != "After" {
		t.Fatalf("the list still says %q", ml.Memories[0].Title)
	}
}

// Shelf albums (ADR 0025): ordinary albums with a mark and a source, which
// is named only to those who can see it.
func TestShelfAlbums(t *testing.T) {
	e := newEnv(t, testConfig())
	anna, ben, carla := e.memberDevice("anna"), e.memberDevice("ben"), e.memberDevice("carla")
	src := e.createAlbum(anna, "Christmas")
	rec := e.api(anna, "POST", "/api/v1/groups", `{"title": "The red album", "shelf": true, "source_id": "`+src.ID+`"}`)
	shelf := albumOf(t, rec)
	if rec.Code != 201 || !shelf.Shelf || shelf.SourceID != src.ID || shelf.Owner != "anna" {
		t.Fatalf("shelf album = %d %+v", rec.Code, shelf)
	}
	if g, err := sidecar.ReadGroup(e.s.opts.Root, shelf.ID); err != nil || !g.Shelf || g.SourceID != src.ID {
		t.Fatalf("group.json = %+v %v", g, err)
	}
	if strings.Contains(e.api(anna, "GET", "/api/v1/groups/"+src.ID, "").Body.String(), "shelf") {
		t.Fatal("an ordinary album mentions the shelf")
	}
	// Shared like any other; the source stays anna's secret.
	if rec := e.api(ben, "GET", "/api/v1/groups/"+shelf.ID, ""); rec.Code != 404 {
		t.Fatalf("unshared shelf album = %d", rec.Code)
	}
	e.api(anna, "PATCH", "/api/v1/groups/"+shelf.ID, `{"shared_with": ["ben"], "shelf": false, "title": "Red"}`)
	got := albumOf(t, e.api(ben, "GET", "/api/v1/groups/"+shelf.ID, ""))
	if !got.Shelf || got.SourceID != "" || got.Title != "Red" {
		t.Fatalf("ben sees %+v", got)
	}
	if body := e.api(ben, "GET", "/api/v1/groups", "").Body.String(); strings.Contains(body, src.ID) {
		t.Fatalf("ben's list names an album he can't see: %s", body)
	}
	for body, field := range map[string]string{
		`{"title": "x", "shelf": "yes"}`:                                           "shelf",
		`{"title": "x", "shelf": true, "source_id": 5}`:                            "source_id",
		`{"title": "x", "shelf": true, "source_id": "` + shelf.ID + `"}`:           "source_id",
		`{"title": "x", "shelf": true, "source_id": "01M9NB4PXRV8N2QK4R7T1W9XAB"}`: "source_id",
		`{"title": "x", "source_id": "` + src.ID + `"}`:                            "source_id",
	} {
		rec := e.api(carla, "POST", "/api/v1/groups", body)
		if code, details := errCode(t, rec); rec.Code != 400 || code != "invalid_request" || details["field"] != field {
			t.Errorf("%s = %d %s %v", body, rec.Code, code, details)
		}
	}
}

func TestHealthPrinting(t *testing.T) {
	read := func(cfg dataroot.Config, features ...string) Health {
		e := newEnv(t, cfg, func(o *Options) { o.Features = features })
		var h Health
		json.Unmarshal(e.api("", "GET", "/api/v1/health", "").Body.Bytes(), &h)
		return h
	}
	cfg := testConfig()
	if h := read(cfg, "labels"); h.Printing == nil || h.Printing.Gate != "backup" || h.Printing.Permanent {
		t.Errorf("default = %+v", h.Printing)
	}
	cfg.PrintGate, cfg.ViewerBaseURL = "off", "https://example.invalid"
	if h := read(cfg, "labels"); h.Printing == nil || h.Printing.Gate != "off" || !h.Printing.Permanent {
		t.Errorf("https = %+v", h.Printing)
	}
	cfg.ViewerBaseURL = "http://dev.example.invalid:8780"
	if h := read(cfg, "labels"); h.Printing.Permanent {
		t.Error("a plain http address is called permanent")
	}
	if h := read(cfg, "memories"); h.Printing != nil {
		t.Error("printing without the feature labels")
	}
}
