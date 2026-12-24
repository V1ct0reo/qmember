package admin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/index"
	"github.com/V1ct0reo/qmember/server/internal/label"
	"github.com/V1ct0reo/qmember/server/internal/label/labeltest"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
)

func labelsOf(t *testing.T, rec *httptest.ResponseRecorder) []LabelObject {
	t.Helper()
	var lr LabelsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &lr); err != nil || rec.Code != 200 {
		t.Fatalf("not labels (%d): %.300s", rec.Code, rec.Body)
	}
	return lr.Labels
}

func item(scope, id, more string) string {
	return fmt.Sprintf(`{"target": {"scope": %q, "id": %q}%s}`, scope, id, more)
}

// The golden test (ADR 0003, ADR 0014): the one that protects printed
// paper. Every combination of dots, eyes and icon, drawn by the API as the
// app shows and prints it, is read back from the picture by a decoder that
// shares no code with the encoder, and what it reads opens the memory on
// the real viewer.
func TestGoldenEveryStyleDecodesAndRoutes(t *testing.T) {
	cfg := testConfig()
	cfg.ViewerBaseURL = "https://example.invalid"
	e := newEnv(t, cfg)
	owner := e.memberDevice("owner")
	m := e.putMemory("Grandpa tells the 1963 winter story", "owner", nil)
	v := e.viewer()
	var looks, body []string
	for _, dots := range label.DotStyles {
		for _, eyes := range label.EyeStyles {
			for _, icon := range label.Icons {
				looks = append(looks, dots+"/"+eyes+"/"+icon)
				body = append(body, item("memory", m.ID, fmt.Sprintf(`, "format": "a4-24", "look": {"dots": %q, "eyes": %q, "icon": %q, "frame": "stitch", "ink": "decade", "paper": "decade", "size": 0}`, dots, eyes, icon)))
			}
		}
	}
	var labels []LabelObject
	for len(body) > 0 {
		n := min(48, len(body))
		labels = append(labels, labelsOf(t, e.api(owner, "POST", "/api/v1/labels/render", `{"labels": [`+strings.Join(body[:n], ",")+`]}`))...)
		body = body[n:]
	}
	if len(labels) != 54 || len(looks) != 54 {
		t.Fatalf("%d labels", len(labels))
	}
	want := "HTTPS://EXAMPLE.INVALID/M/" + m.Slug
	var wg sync.WaitGroup
	slots := make(chan struct{}, 2)
	for i, l := range labels {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			if l.Problem != nil || l.CodeMM != 17 {
				t.Errorf("%s: problem %v, %v mm", looks[i], l.Problem, l.CodeMM)
			}
			// 17 mm, the smallest code there is, at 300 dpi.
			got, err := labeltest.Decode(l.SVG, 300/25.4)
			if err != nil || got != want {
				t.Errorf("%s: read %q, %v", looks[i], got, err)
				return
			}
			u, err := url.Parse(got)
			if err != nil {
				t.Errorf("%s: %v", looks[i], err)
				return
			}
			if rec := fetch(v, u.Path); rec.Code != 200 || !strings.Contains(rec.Body.String(), "1963 winter story") {
				t.Errorf("%s: %s = %d", looks[i], u.Path, rec.Code)
			}
		})
	}
	wg.Wait()
}

func TestRenderLabels(t *testing.T) {
	e := newEnv(t, testConfig())
	anna, ben := e.memberDevice("anna"), e.memberDevice("ben")
	shared := e.createAlbum(anna, "Shared", "ben")
	secret := e.createAlbum(anna, "Secret")
	m := e.putMemory("Seen", "anna", nil, shared.ID)
	hidden := e.putMemory("Hidden", "anna", nil)
	const path = "/api/v1/labels/render"
	one := func(it string) string { return `{"labels": [` + it + `]}` }

	ls := labelsOf(t, e.api(ben, "POST", path, `{"labels": [`+item("group", shared.ID, `, "format": "square"`)+`,`+item("memory", m.ID, `, "format": "roll", "look": {"ink": "#cccccc"}`)+`]}`))
	if len(ls) != 2 || ls[0].WidthMM != 62 || ls[0].HeightMM != 62 || ls[0].Problem != nil || ls[1].HeightMM != 30 || ls[1].Problem == nil || *ls[1].Problem != "contrast" {
		t.Fatalf("labels = %+v", ls)
	}
	// Without viewer_base_url the address is the one the phone uses (§1.2).
	if got, err := labeltest.Decode(ls[0].SVG, 10); err != nil || got != "HTTP://DEV.EXAMPLE.INVALID:8780/G/"+shared.Slug {
		t.Fatalf("the album's code reads %q %v", got, err)
	}
	// The own title, another one, none: three different labels.
	svg := func(more string) string {
		return labelsOf(t, e.api(ben, "POST", path, one(item("memory", m.ID, more+`, "format": "pocket"`))))[0].SVG
	}
	own := svg("")
	if own != svg(`, "title": null`) || own != svg(`, "title": "Seen"`) || own == svg(`, "title": ""`) || own == svg(`, "title": "Other"`) || own == svg(`, "line": "x"`) {
		t.Fatal("title and line don't do what the contract says")
	}
	// Nothing is recorded and the gate, on by default, doesn't matter here.
	if _, err := os.Stat(e.s.opts.Root.Abs("labels")); err == nil || e.onDisk(m).PrintBatches != nil {
		t.Fatal("a preview left something behind")
	}

	missing := e.api(ben, "POST", path, one(item("memory", "01M9NB4PXRV8N2QK4R7T1W9XAB", `, "format": "pocket"`)))
	for _, it := range []string{item("memory", hidden.ID, `, "format": "pocket"`), item("group", secret.ID, `, "format": "pocket"`),
		item("group", m.ID, `, "format": "pocket"`), item("memory", shared.ID, `, "format": "pocket"`), item("memory", "../x", `, "format": "pocket"`)} {
		if rec := e.api(ben, "POST", path, one(it)); rec.Code != 404 || rec.Body.String() != missing.Body.String() {
			t.Errorf("%s = %d %s", it, rec.Code, rec.Body)
		}
	}
	good := item("memory", m.ID, `, "format": "pocket"`)
	for body, field := range map[string]string{
		`{}`: "labels",
		`{"labels": [` + strings.Repeat(good+",", 48) + good + `]}`:                                             "labels",
		one(item("memory", m.ID, "")):                                                                           "labels[0].format",
		one(item("memory", m.ID, `, "format": "a5"`)):                                                           "labels[0].format",
		`{"labels": [` + good + `,` + item("memory", m.ID, `, "format": "roll", "look": {"ink": "#12"}`) + `]}`: "labels[1].look.ink",
		one(item("memory", m.ID, `, "format": "roll", "title": "`+strings.Repeat("x", 201)+`"`)):                "labels[0].title",
	} {
		rec := e.api(ben, "POST", path, body)
		if code, d := errCode(t, rec); rec.Code != 400 || code != "invalid_request" || d["field"] != field {
			t.Errorf("%.80s = %d %v, want %s", body, rec.Code, d, field)
		}
	}
	// An address no code can carry: refused, not guessed.
	req := httptest.NewRequest("POST", path, strings.NewReader(one(good)))
	req.Host = "[2001:db8::1]:8781"
	req.Header.Set("Authorization", "Bearer "+ben)
	req.Header.Set("Content-Type", "application/json")
	if rec := e.serve(req); rec.Code != 400 {
		t.Errorf("IPv6 host = %d", rec.Code)
	}
	if rec := e.api("", "POST", path, one(good)); rec.Code != 401 {
		t.Errorf("without a token = %d", rec.Code)
	}
}

// The words and colours of an album's label: how many memories, from when
// to when, without the removed ones.
func TestAlbumTarget(t *testing.T) {
	e := newEnv(t, testConfig())
	anna := e.memberDevice("anna")
	g := e.createAlbum(anna, "Summers")
	for i, at := range []string{"1985-07-01T00:00:00+02:00", "1987-06-01T00:00:00+02:00", "1991-01-01T00:00:00+01:00", "1950-01-01T00:00:00+01:00", ""} {
		m := e.putMemory(fmt.Sprint(i), "anna", nil, g.ID)
		if m.RecordedAt, m.RecordedAtPrecision = &at, "year"; at == "" {
			m.RecordedAt, m.RecordedAtPrecision = nil, "unknown"
		}
		if i == 3 {
			m.LinkState.State = sidecar.StateRemoved
		}
		if err := sidecar.Write(e.s.opts.Root, m); err != nil {
			t.Fatal(err)
		}
		e.ix.Upsert(context.Background(), m)
	}
	mem, _, _ := e.store.Member(context.Background(), "anna")
	v, _ := e.s.viewFor(context.Background(), mem)
	ts, ok, err := e.s.targets(context.Background(), v, []TargetRef{{"group", g.ID}})
	if err != nil || !ok || ts[0].date != "4 memories · 1985 to 1991" || ts[0].year != 1980 || len(ts[0].members) != 5 {
		t.Fatalf("target = %+v %v %v", ts, ok, err)
	}
	empty := e.createAlbum(anna, "Empty")
	if ts, _, _ := e.s.targets(context.Background(), v, []TargetRef{{"group", empty.ID}}); ts != nil {
		t.Fatal("a view knows an album made after it") // the view is of one request
	}
	v, _ = e.s.viewFor(context.Background(), mem)
	if ts, _, _ := e.s.targets(context.Background(), v, []TargetRef{{"group", empty.ID}}); ts[0].date != "0 memories" || ts[0].year != 0 {
		t.Fatalf("empty album = %+v", ts[0])
	}
}

func openGate() dataroot.Config {
	cfg := testConfig()
	cfg.PrintGate = dataroot.PrintGateOff
	return cfg
}

func (e *env) renderedPrint(token, body string) PrintRendered {
	e.t.Helper()
	rec := e.api(token, "POST", "/api/v1/prints/render", body)
	var pr PrintRendered
	if err := json.Unmarshal(rec.Body.Bytes(), &pr); err != nil || rec.Code != 200 {
		e.t.Fatalf("prints/render = %d %.300s", rec.Code, rec.Body)
	}
	return pr
}

// record adds the slugs (and more fields) to a render body and records it.
func (e *env) record(token, body string, slugs []string, more string) (*httptest.ResponseRecorder, PrintObject) {
	b, _ := json.Marshal(slugs)
	e.clock.Advance(time.Second) // the order of prints is that of their ULIDs' times
	rec := e.api(token, "POST", "/api/v1/prints", strings.TrimSuffix(body, "}")+`, "slugs": `+string(b)+more+`}`)
	var pr PrintResponse
	json.Unmarshal(rec.Body.Bytes(), &pr)
	return rec, pr.Print
}

func (e *env) prints(token string) PrintList {
	e.t.Helper()
	var pl PrintList
	rec := e.api(token, "GET", "/api/v1/prints", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &pl); err != nil || rec.Code != 200 || pl.Count != len(pl.Prints) {
		e.t.Fatalf("GET prints = %d %s", rec.Code, rec.Body)
	}
	return pl
}

// ADR 0014: with the gate on, which is the default, nothing can be printed
// while there is no backup: not a memory, not an album, not an empty one.
func TestPrintGate(t *testing.T) {
	e := newEnv(t, testConfig())
	anna := e.memberDevice("anna")
	m := e.putMemory("One", "anna", nil)
	g := e.createAlbum(anna, "Empty")
	body := `{"items": [` + item("memory", m.ID, "") + `,` + item("group", g.ID, "") + `], "format": "a4-12", "look": {}}`
	rec := e.api(anna, "POST", "/api/v1/prints/render", body)
	code, d := errCode(t, rec)
	if rec.Code != 409 || code != "not_backed_up" || !reflect.DeepEqual(d["ids"], []any{m.ID, g.ID}) {
		t.Fatalf("render = %d %s %v", rec.Code, code, d)
	}
	rec, _ = e.record(anna, body, []string{m.Slug, g.Slug}, "")
	if code, _ := errCode(t, rec); rec.Code != 409 || code != "not_backed_up" {
		t.Fatalf("record = %d %s", rec.Code, code)
	}
	if e.onDisk(m).PrintBatches != nil || e.prints(anna).Count != 0 {
		t.Fatal("a refused print left something behind")
	}
	// A config that was never validated stays closed.
	e = newEnv(t, dataroot.Config{MaxUploadGB: 1})
	if e.s.opts.Config.PrintGate != "backup" {
		t.Fatal("no print_gate means an open gate")
	}
}

// A print from the page to the ledger, with everything the files must say
// for a stranger to read them in 2046, and back through reindex.
func TestPrintLedger(t *testing.T) {
	e := newEnv(t, openGate())
	anna := e.memberDevice("anna")
	shelf := albumOf(t, e.api(anna, "POST", "/api/v1/groups", `{"title": "The red album", "shelf": true}`))
	other := albumOf(t, e.api(anna, "POST", "/api/v1/groups", `{"title": "The blue album", "shelf": true}`))
	g := e.createAlbum(anna, "Summers")
	m := e.putMemory("Low tide", "anna", nil, g.ID)
	m2 := e.putMemory("High tide", "anna", nil)
	body := `{"items": [` + item("memory", m.ID, `, "line": "Four jumpers."`) + `,` + item("group", g.ID, `, "title": "All of it"`) + `,` +
		item("memory", m2.ID, `, "title": "", "shelf_id": "`+other.ID+`"`) + `], "format": "a4-12", "look": {"template": "ticket", "dots": "soft"}}`
	pr := e.renderedPrint(anna, body)
	if pr.Pages != 1 || !reflect.DeepEqual(pr.Slugs, []string{m.Slug, g.Slug, m2.Slug}) || !strings.HasPrefix(pr.HTML, "<!doctype html>") {
		t.Fatalf("render = %d pages, %v", pr.Pages, pr.Slugs)
	}
	if e.onDisk(m).PrintBatches != nil || e.prints(anna).Count != 0 {
		t.Fatal("drawing a page recorded something")
	}
	// The page holds the very labels of the preview.
	preview := labelsOf(t, e.api(anna, "POST", "/api/v1/labels/render", `{"labels": [`+item("memory", m.ID, `, "line": "Four jumpers.", "format": "a4-12", "look": {"dots": "soft"}`)+`]}`))
	if !strings.Contains(pr.HTML, preview[0].SVG) {
		t.Fatal("the printed label isn't the previewed one")
	}

	// Somebody changes a title before the person says it came out: the
	// archive keeps the page that was printed.
	e.edit(anna, m.ID, `{"title": "Renamed"}`)
	rec, p := e.record(anna, body, pr.Slugs, `, "note": "The last pages", "shelf_id": "`+shelf.ID+`"`)
	if rec.Code != 201 || p.PrintedBy != "anna" || p.Note != "The last pages" || p.Format != "a4-12" || len(p.Items) != 3 ||
		p.Items[0].Target != (sidecar.Target{Scope: "memory", ID: m.ID, Slug: m.Slug}) || *p.Items[0].Title != "Low tide" || p.Items[0].Line != "Four jumpers." ||
		p.Items[0].ShelfID != shelf.ID || p.Items[1].ShelfID != shelf.ID || p.Items[2].ShelfID != other.ID || *p.Items[2].Title != "" {
		t.Fatalf("print = %d %s", rec.Code, rec.Body)
	}
	html, err := os.ReadFile(e.s.opts.Root.Abs("labels/batches/" + p.ID + "/sheet.html"))
	if err != nil || string(html) != pr.HTML {
		t.Fatalf("the archived page isn't the one handed out: %v", err)
	}
	labels, problems, err := sidecar.ScanLabels(e.s.opts.Root)
	if err != nil || len(problems) != 0 || len(labels) != 3 {
		t.Fatalf("labels = %v %v %v", labels, problems, err)
	}
	byTarget := map[string]*sidecar.Label{}
	for _, l := range labels {
		byTarget[l.Target.ID] = l
	}
	if l := byTarget[m.ID]; l.Encoded != "HTTP://DEV.EXAMPLE.INVALID:8780/M/"+m.Slug || l.Host != "DEV.EXAMPLE.INVALID:8780" || l.PrintBatch != p.ID || l.Status != "printed" ||
		l.Caption != "Low tide\nFour jumpers." || l.ShelfID != shelf.ID || l.QR.EC != "Q" || l.QR.Version != 4 || l.QR.ModuleMM < 0.4 || l.Manifest != nil {
		t.Fatalf("label.json = %+v", l)
	}
	if l := byTarget[g.ID]; !strings.Contains(l.Encoded, "/G/"+g.Slug) || !reflect.DeepEqual(l.Manifest, []string{m.Slug}) || l.Caption != "All of it" {
		t.Fatalf("the album's label.json = %+v", l)
	}
	// Frozen, and on the shelf.
	if sc := e.onDisk(m); !reflect.DeepEqual(sc.PrintBatches, []string{p.ID}) || !sc.InGroup(shelf.ID) {
		t.Fatalf("memory = %+v", sc)
	}
	if sc := e.onDisk(m2); !sc.InGroup(other.ID) || sc.InGroup(shelf.ID) {
		t.Fatalf("its own shelf album counts, not the print's: %v", sc.Groups)
	}
	if gr, _ := sidecar.ReadGroup(e.s.opts.Root, g.ID); !reflect.DeepEqual(gr.PrintBatches, []string{p.ID}) {
		t.Fatalf("group = %+v", gr)
	}
	if got, _ := e.edit(anna, m.ID, `{"recorded_at": "1987-06-01T00:00:00+02:00", "recorded_at_precision": "month"}`); got.Slug != m.Slug {
		t.Fatal("a printed slug was minted anew")
	}
	// A printed album stays open (ADR 0025): the page shows what is added.
	if rec := e.api(anna, "PUT", "/api/v1/groups/"+g.ID+"/memories/"+m2.ID, ""); rec.Code != 200 {
		t.Fatalf("adding to a printed album = %d", rec.Code)
	}

	// Again: the stored page, and nothing recorded. The same request once
	// more is a second print.
	var again struct{ HTML string }
	json.Unmarshal(e.api(anna, "GET", "/api/v1/prints/"+p.ID+"/html", "").Body.Bytes(), &again)
	if again.HTML != pr.HTML || e.prints(anna).Count != 1 {
		t.Fatal("printing again isn't the stored page, or recorded a print")
	}
	rec, p2 := e.record(anna, body, pr.Slugs, "")
	if rec.Code != 201 || p2.ID == p.ID || len(e.onDisk(m).PrintBatches) != 2 {
		t.Fatalf("second print = %d", rec.Code)
	}
	list := e.prints(anna)
	if list.Count != 2 || list.Prints[0].ID != p2.ID {
		t.Fatalf("newest first: %+v", list)
	}

	// reindex: the same list from the files alone.
	before := e.api(anna, "GET", "/api/v1/prints", "").Body.String()
	if _, err := e.ix.DB().Exec("DELETE FROM print_index"); err != nil {
		t.Fatal(err)
	}
	if e.prints(anna).Count != 0 {
		t.Fatal("the list doesn't come from the index")
	}
	if res, err := index.Reindex(context.Background(), e.s.opts.Root); err != nil || res.Prints != 2 {
		t.Fatalf("reindex = %+v %v", res, err)
	}
	if after := e.api(anna, "GET", "/api/v1/prints", "").Body.String(); after != before {
		t.Fatalf("after reindex:\n%s\nbefore:\n%s", after, before)
	}
	// putMemory writes no originals; everything else is sound.
	for _, p := range e.verified().Problems {
		if p.Category != "missing_original" {
			t.Errorf("verify: %v", p)
		}
	}
	for _, s := range []string{m.Slug, g.Slug} {
		if strings.Contains(e.logs.String(), s) {
			t.Fatal("a slug is in the log")
		}
	}
}

// A slug that changed between the page and "it was printed": refused whole,
// nothing frozen, nothing written.
func TestPrintConflict(t *testing.T) {
	e := newEnv(t, openGate())
	anna := e.memberDevice("anna")
	m, stays := e.putMemory("Moves", "anna", nil), e.putMemory("Stays", "anna", nil)
	body := `{"items": [` + item("memory", stays.ID, "") + `,` + item("memory", m.ID, "") + `], "format": "a4-24", "look": {}}`
	pr := e.renderedPrint(anna, body)
	moved, _ := e.edit(anna, m.ID, `{"recorded_at": "1987-06-01T00:00:00+02:00", "recorded_at_precision": "month"}`)
	untouched := func(when string) {
		t.Helper()
		if e.onDisk(stays).PrintBatches != nil || e.onDisk(m).PrintBatches != nil || e.prints(anna).Count != 0 {
			t.Fatalf("%s: a refused print left something behind", when)
		}
		if _, err := os.Stat(e.s.opts.Root.Abs("labels")); err == nil {
			t.Fatalf("%s: labels/ exists", when)
		}
	}
	rec, _ := e.record(anna, body, pr.Slugs, "")
	code, d := errCode(t, rec)
	if rec.Code != 409 || code != "conflict" || !reflect.DeepEqual(d["ids"], []any{m.ID}) || strings.Contains(rec.Body.String(), moved.Slug) {
		t.Fatalf("changed slug = %d %s", rec.Code, rec.Body)
	}
	untouched("index")
	// The sidecar decides, also when the index hasn't caught up.
	sc := e.onDisk(m)
	sc.Slug, _ = slug.Mint(sc.RecordedTime(), sc.RecordedAtPrecision, nil)
	if err := sidecar.Write(e.s.opts.Root, sc); err != nil {
		t.Fatal(err)
	}
	if rec, _ := e.record(anna, body, []string{stays.Slug, moved.Slug}, ""); rec.Code != 409 {
		t.Fatalf("stale index = %d", rec.Code)
	}
	untouched("sidecar")
	for _, slugs := range []string{`["x"]`, `"x"`, `null`} {
		rec := e.api(anna, "POST", "/api/v1/prints", strings.TrimSuffix(body, "}")+`, "slugs": `+slugs+`}`)
		if _, d := errCode(t, rec); rec.Code != 400 || d["field"] != "slugs" {
			t.Errorf("slugs %s = %d %v", slugs, rec.Code, d)
		}
	}
}

func TestPrintUnsafeLabel(t *testing.T) {
	e := newEnv(t, openGate())
	anna := e.memberDevice("anna")
	m, g := e.putMemory("One", "anna", nil), e.createAlbum(anna, "Two")
	for look, want := range map[string]string{`{"ink": "#999999"}`: "contrast", `{"size": 0, "icon": "star"}`: "too_small"} {
		body := `{"items": [` + item("memory", m.ID, "") + `,` + item("group", g.ID, "") + `], "format": "pocket", "look": ` + look + `}`
		render := e.api(anna, "POST", "/api/v1/prints/render", body)
		record, _ := e.record(anna, body, []string{m.Slug, g.Slug}, "")
		for _, rec := range []*httptest.ResponseRecorder{render, record} {
			if code, d := errCode(t, rec); rec.Code != 422 || code != "unsafe_label" || d["index"] != 0.0 || d["problem"] != want {
				t.Errorf("%s = %d %s %v", look, rec.Code, code, d)
			}
		}
	}
	if e.onDisk(m).PrintBatches != nil {
		t.Fatal("an unsafe label froze its slug")
	}
}

// Who sees, prints and changes what (api.md §3.16, §3.9).
func TestPrintVisibility(t *testing.T) {
	e := newEnv(t, openGate())
	owner, anna, ben, carla := e.memberDevice("owner"), e.memberDevice("anna"), e.memberDevice("ben"), e.memberDevice("carla")
	shared := e.createAlbum(anna, "Shared", "ben")
	shelf := albumOf(t, e.api(anna, "POST", "/api/v1/groups", `{"title": "Anna's shelf", "shelf": true}`))
	bens := albumOf(t, e.api(ben, "POST", "/api/v1/groups", `{"title": "Ben's shelf", "shelf": true}`))
	seen, hidden := e.putMemory("Seen", "anna", nil, shared.ID), e.putMemory("Hidden", "anna", nil)
	body := func(ids ...string) string {
		var items []string
		for _, id := range ids {
			items = append(items, item("memory", id, ""))
		}
		return `{"items": [` + strings.Join(items, ",") + `], "format": "a4-12", "look": {}}`
	}

	// ben can print what is shared with him, but not what isn't, and there
	// is no telling it from what doesn't exist.
	missing := e.api(ben, "POST", "/api/v1/prints/render", body("01M9NB4PXRV8N2QK4R7T1W9XAB")).Body.String()
	for _, rec := range []*httptest.ResponseRecorder{
		e.api(ben, "POST", "/api/v1/prints/render", body(seen.ID, hidden.ID)),
		e.api(ben, "POST", "/api/v1/prints", strings.TrimSuffix(body(hidden.ID), "}")+`, "slugs": ["`+hidden.Slug+`"]}`),
	} {
		if rec.Code != 404 || rec.Body.String() != missing {
			t.Fatalf("invisible target = %d %s", rec.Code, rec.Body)
		}
	}
	rec, bp := e.record(ben, body(seen.ID), []string{seen.Slug}, `, "shelf_id": "`+bens.ID+`"`)
	if rec.Code != 201 || bp.PrintedBy != "ben" {
		t.Fatalf("ben prints = %d %s", rec.Code, rec.Body)
	}
	// It isn't his upload, so it can't go into his album (§3.10): skipped.
	if e.onDisk(seen).InGroup(bens.ID) {
		t.Fatal("printing passed on a memory that was only shared")
	}

	rec, p := e.record(anna, body(seen.ID, hidden.ID), []string{seen.Slug, hidden.Slug}, `, "shelf_id": "`+shelf.ID+`"`)
	if rec.Code != 201 {
		t.Fatal(rec.Body)
	}
	for tok, want := range map[string][2]int{owner: {2, 2}, anna: {2, 2}, ben: {2, 1}, carla: {0, 0}} {
		pl := e.prints(tok)
		if pl.Count != want[0] || (pl.Count > 0 && len(pl.Prints[0].Items) != want[1]) {
			t.Errorf("list = %+v, want %v", pl, want)
		}
	}
	benSees := e.api(ben, "GET", "/api/v1/prints", "").Body.String()
	for _, secret := range []string{hidden.ID, hidden.Slug, "Hidden", shelf.ID} {
		if strings.Contains(benSees, secret) {
			t.Errorf("ben's list of prints holds %q: %s", secret, benSees)
		}
	}
	for tok, want := range map[string]int{owner: 200, anna: 200, ben: 404, carla: 404} {
		if rec := e.api(tok, "GET", "/api/v1/prints/"+p.ID+"/html", ""); rec.Code != want {
			t.Errorf("html = %d, want %d", rec.Code, want)
		}
	}
	if rec := e.api(ben, "GET", "/api/v1/prints/"+bp.ID+"/html", ""); rec.Code != 200 {
		t.Errorf("ben's own page = %d", rec.Code)
	}

	// PATCH: visible 404, allowed 403, then the body.
	for tok, want := range map[string]int{carla: 404, ben: 403} {
		for _, b := range []string{`{"note": "x"}`, `{"note": 5}`} {
			if rec := e.api(tok, "PATCH", "/api/v1/prints/"+p.ID, b); rec.Code != want {
				t.Errorf("PATCH %s = %d, want %d", b, rec.Code, want)
			}
		}
	}
	for _, id := range []string{"01M9NB4PXRV8N2QK4R7T1W9XAB", "nope"} {
		if rec := e.api(owner, "PATCH", "/api/v1/prints/"+id, `{}`); rec.Code != 404 {
			t.Errorf("PATCH %s = %d", id, rec.Code)
		}
	}
	for b, field := range map[string]string{
		`{"note": "` + strings.Repeat("x", 501) + `"}`: "note",
		`{"shelf_id": "x"}`:                            "shelf_id",
		`{"shelf_id": "` + bens.ID + `"}`:              "shelf_id", // not anna's to see
		`{"shelf_id": "` + shared.ID + `"}`:            "shelf_id", // no shelf album
	} {
		rec := e.api(anna, "PATCH", "/api/v1/prints/"+p.ID, b)
		if _, d := errCode(t, rec); rec.Code != 400 || d["field"] != field {
			t.Errorf("PATCH %.60s = %d %v", b, rec.Code, d)
		}
	}
}

// What the labels are for, said or changed later.
func TestPatchPrint(t *testing.T) {
	e := newEnv(t, openGate())
	owner, anna := e.memberDevice("owner"), e.memberDevice("anna")
	red := albumOf(t, e.api(anna, "POST", "/api/v1/groups", `{"title": "Red", "shelf": true}`))
	blue := albumOf(t, e.api(anna, "POST", "/api/v1/groups", `{"title": "Blue", "shelf": true}`))
	m, own := e.putMemory("One", "anna", nil), e.putMemory("Two", "anna", nil)
	body := `{"items": [` + item("memory", m.ID, "") + `,` + item("memory", own.ID, `, "shelf_id": "`+blue.ID+`"`) + `], "format": "a4-12", "look": {}}`
	_, p := e.record(anna, body, []string{m.Slug, own.Slug}, `, "note": "first"`)
	patch := func(token, body string) PrintObject {
		t.Helper()
		var pr PrintResponse
		rec := e.api(token, "PATCH", "/api/v1/prints/"+p.ID, body)
		if json.Unmarshal(rec.Body.Bytes(), &pr); rec.Code != 200 {
			t.Fatalf("PATCH %s = %d %s", body, rec.Code, rec.Body)
		}
		return pr.Print
	}
	got := patch(anna, `{"shelf_id": "`+red.ID+`"}`)
	if got.Note != "first" || got.Items[0].ShelfID != red.ID || got.Items[1].ShelfID != blue.ID {
		t.Fatalf("shelf = %+v", got)
	}
	if !e.onDisk(m).InGroup(red.ID) || e.onDisk(own).InGroup(red.ID) || !e.onDisk(own).InGroup(blue.ID) {
		t.Fatal("the memories are in the wrong shelf albums")
	}
	sp, err := sidecar.ReadPrint(e.s.opts.Root, p.ID)
	if err != nil {
		t.Fatal(err)
	}
	shelfOf := func(i int) string {
		l, err := sidecar.ReadLabel(e.s.opts.Root, sp.Items[i].LabelID)
		if err != nil {
			t.Fatal(err)
		}
		return l.ShelfID
	}
	if sp.ShelfID != red.ID || shelfOf(0) != red.ID || shelfOf(1) != blue.ID {
		t.Fatalf("files: %q %q %q", sp.ShelfID, shelfOf(0), shelfOf(1))
	}
	got = patch(owner, `{"note": "", "shelf_id": ""}`)
	if got.Note != "" || got.Items[0].ShelfID != "" || got.Items[1].ShelfID != blue.ID || shelfOf(0) != "" || !e.onDisk(m).InGroup(red.ID) {
		t.Fatalf("removed = %+v", got)
	}
	if got := patch(anna, `{"note": null}`); got.Items[1].ShelfID != blue.ID {
		t.Fatalf("no change = %+v", got)
	}
	if pl := e.prints(anna); pl.Prints[0].Note != "" || pl.Prints[0].Items[0].ShelfID != "" {
		t.Fatalf("the list lags behind: %+v", pl)
	}
	left, _ := filepath.Glob(e.s.opts.Root.Abs("labels/*/*.tmp"))
	if len(left) != 0 {
		t.Fatalf("left over: %v", left)
	}
}

// Two people print and edit at once: every print is on the memory, and no
// code on paper is one the memory no longer has.
func TestPrintsAndEditsRace(t *testing.T) {
	e := newEnv(t, openGate())
	anna := e.memberDevice("anna")
	m := e.putMemory("One", "anna", nil)
	body := `{"items": [` + item("memory", m.ID, "") + `], "format": "pocket", "look": {}}`
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			if i%2 == 0 {
				e.api(anna, "PATCH", "/api/v1/memories/"+m.ID, fmt.Sprintf(`{"recorded_at": "19%d-01-01T00:00:00Z", "recorded_at_precision": "year"}`, 60+i))
				return
			}
			sl := e.onDisk(m).Slug
			e.record(anna, body, []string{sl}, "")
		})
	}
	wg.Wait()
	// Once more for certain, now that nothing else runs.
	if rec, _ := e.record(anna, body, []string{e.onDisk(m).Slug}, ""); rec.Code != 201 {
		t.Fatalf("print = %d %s", rec.Code, rec.Body)
	}
	pl, sc := e.prints(anna), e.onDisk(m)
	if len(sc.PrintBatches) != pl.Count {
		t.Fatalf("%d prints, %d on the memory", pl.Count, len(sc.PrintBatches))
	}
	for _, p := range pl.Prints {
		if p.Items[0].Target.Slug != sc.Slug {
			t.Fatal("a printed slug no longer opens its memory")
		}
	}
}
