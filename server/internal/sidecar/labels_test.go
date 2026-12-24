package sidecar

import (
	"bytes"
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
)

const exampleLabel = `{
  "schema": "qmember/label/v1", "id": "01M9QBZ3K4D7N8P2R5S6T9V0WX",
  "encoded": "HTTPS://EXAMPLE.INVALID/M/20261212-7Q2M9XHP4RT0M", "host": "EXAMPLE.INVALID",
  "target": {"scope": "memory", "slug": "20261212-7Q2M9XHP4RT0M", "id": "01M9NB4PXRV8N2QK4R7T1W9XAB"},
  "print_batch": "01M9QBZ3K4D7N8P2R5S6T9V0WY", "printed_at": "2026-12-24T18:00:00+01:00",
  "qr": {"version": 4, "ec": "Q", "module_mm": 0.78}, "status": "glued",
  "placement": {"album": "Family album 2026", "page": "14", "future": 1}, "caption": "Tom & Jerry",
  "shelf_id": "01M9NPQTFTC9D1E5F7G3H8J2K4", "colour": "red"}`

const examplePrint = `{
  "schema": "qmember/print/v1", "id": "01M9QBZ3K4D7N8P2R5S6T9V0WY", "printed_at": "2026-12-24T18:00:00+01:00",
  "printed_by": "anna", "note": "The last pages", "shelf_id": "01M9NPQTFTC9D1E5F7G3H8J2K4", "format": "a4-12",
  "look": {"dots": "round"}, "base": "https://example.invalid",
  "items": [{"label_id": "01M9QBZ3K4D7N8P2R5S6T9V0WX",
    "target": {"scope": "memory", "slug": "20261212-7Q2M9XHP4RT0M", "id": "01M9NB4PXRV8N2QK4R7T1W9XAB"}, "title": "", "line": "x"}],
  "future": [1, 2]}`

// The ledger's files come back as they were written, a newer writer's
// fields included, and a damaged one is a problem, never a panic.
func TestLedgerFiles(t *testing.T) {
	r, err := dataroot.Init(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if ls, ps, err := ScanLabels(r); ls != nil || ps != nil || err != nil {
		t.Fatalf("no labels/ = %v %v %v", ls, ps, err)
	}
	var l Label
	if err := json.Unmarshal([]byte(exampleLabel), &l); err != nil {
		t.Fatal(err)
	}
	p, err := DecodePrint([]byte(examplePrint))
	if err != nil {
		t.Fatal(err)
	}
	if err := WriteLabel(r, &l); err != nil {
		t.Fatal(err)
	}
	if err := WritePrint(r, p); err != nil {
		t.Fatal(err)
	}
	for file, want := range map[string]string{l.Dir() + "/label.json": exampleLabel, p.Dir() + "/print.json": examplePrint} {
		b, err := os.ReadFile(r.Abs(file))
		if err != nil || !reflect.DeepEqual(asMap(t, b), asMap(t, []byte(want))) {
			t.Fatalf("%s = %s %v", file, b, err)
		}
		if strings.Contains(string(b), `\u0026`) || !bytes.HasSuffix(b, []byte("}\n")) {
			t.Fatalf("%s isn't written like the other sidecars: %s", file, b)
		}
	}
	labels, problems, err := ScanLabels(r)
	if err != nil || len(problems) != 0 || len(labels) != 1 || labels[0].ShelfID != l.ShelfID {
		t.Fatalf("ScanLabels = %v %v %v (batches/ is not a label)", labels, problems, err)
	}
	prints, problems, err := ScanPrints(r)
	if err != nil || len(problems) != 0 || len(prints) != 1 || prints[0].Items[0].Title == nil {
		t.Fatalf("ScanPrints = %v %v %v", prints, problems, err)
	}

	os.WriteFile(r.Abs(l.Dir()+"/label.json"), []byte(strings.Replace(exampleLabel, "label/v1", "label/v9", 1)), 0o640)
	os.Mkdir(r.Abs(BatchesDir+"/01M9QBZ3K4D7N8P2R5S6T9V0WZ"), 0o750)
	os.Mkdir(r.Abs(LabelsDir+"/01M9QBZ3K4D7N8P2R5S6T9V0WZ"), 0o750)
	_, problems, _ = ScanLabels(r)
	if len(problems) != 2 || problems[0].Kind != ProblemUnreadable || problems[1].Kind != ProblemInterrupted {
		t.Fatalf("label problems = %v", problems)
	}
	if _, problems, _ = ScanPrints(r); len(problems) != 1 || problems[0].Kind != ProblemInterrupted {
		t.Fatalf("print problems = %v", problems)
	}
	for name, spoil := range map[string]func(*Print){
		"id": func(p *Print) { p.ID = "x" }, "no items": func(p *Print) { p.Items = nil },
		"target": func(p *Print) { p.Items[0].Target.Slug = "../../x" }, "time": func(p *Print) { p.PrintedAt = "today" },
	} {
		p, _ := DecodePrint([]byte(examplePrint))
		spoil(p)
		if WritePrint(r, p) == nil {
			t.Errorf("a print with a bad %s was written", name)
		}
	}
}

// ADR 0025's fields are known fields: read into their place, written once,
// in order; and a value this version doesn't expect never makes a memory
// unreadable, because that would break a printed code.
func TestADR0025Fields(t *testing.T) {
	ex := strings.Replace(exampleM1, `"groups": [],`, `"groups": [], "note_by": "anna", "tags": ["lake"],
		"poster": {"status": "done", "width": 4032, "height": 3024, "ffmpeg_version": "6.1.1", "attempts": 1},`, 1)
	m, err := Decode([]byte(ex))
	if err != nil || m.NoteBy != "anna" || len(m.Tags) != 1 || !m.HasPoster() || m.Poster.Width != 4032 || m.Extra != nil {
		t.Fatalf("decoded %+v %v", m, err)
	}
	out, _ := Encode(m)
	for _, k := range []string{`"note_by"`, `"tags"`, `"poster"`} {
		if bytes.Count(out, []byte(k)) != 1 {
			t.Errorf("%s is written %d times", k, bytes.Count(out, []byte(k)))
		}
	}
	if m, err := Decode([]byte(strings.Replace(ex, `"done"`, `"sketched"`, 1))); err != nil || m.HasPoster() {
		t.Errorf("an unknown poster status: %v", err)
	}
	g := `{"schema": "qmember/group/v1", "id": "01M9QBZ3K4D7N8P2R5S6T9V0WX", "slug": "20261213-2VB5DNH6AWH0D", "title": "Red",
		"created_at": "2026-12-13T18:02:41+01:00", "link_state": {"state": "active", "changed_at": "2026-12-13T18:02:41+01:00"},
		"shelf": true, "source_id": "01M9NPQTFTC9D1E5F7G3H8J2K4"}`
	gr, err := DecodeGroup([]byte(g))
	if err != nil || !gr.Shelf || gr.SourceID == "" || gr.Extra != nil {
		t.Fatalf("group %+v %v", gr, err)
	}
	out, _ = EncodeGroup(gr)
	if bytes.Count(out, []byte(`"shelf"`)) != 1 || bytes.Count(out, []byte(`"source_id"`)) != 1 {
		t.Errorf("group fields written twice: %s", out)
	}
}
