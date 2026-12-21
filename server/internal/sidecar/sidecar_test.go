package sidecar

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path"
	"reflect"
	"strings"
	"testing"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
)

// The two worked examples of sidecar-schema.md §1.5, verbatim.
const exampleLater = `{
  "schema": "qmember/memory/v1",
  "id": "01M9NB4PXRV8N2QK4R7T1W9XAB",
  "slug": "20261212-7Q2M9XHP4RT0M",
  "sha256": "26b6da4aac54c89cc177f7fa80c006b4cb584fee539aa0b80b5f57f7916b1c07",
  "original_file": "media/2026/12/01M9NB4PXRV8N2QK4R7T1W9XAB/original.mp4",
  "original_filename": "VID_20261212_150412.mp4",
  "kind": "video",
  "content_type": "video/mp4",
  "probed_container": "mp4/hevc/aac",
  "size_bytes": 6913442816,
  "duration_seconds": 1187.4,
  "title": "Grandpa tells the 1963 winter story",
  "note": "Recorded in the garden after Sunday lunch.",
  "recorded_at": "2026-12-12T15:04:12+01:00",
  "recorded_at_precision": "exact",
  "people": ["Grandpa", "Grandma"],
  "place": "Grandma's garden",
  "owner_note": "Ask about the second half of the story.",
  "ingested_at": "2026-12-12T15:40:03+01:00",
  "uploaded_by": "owner",
  "groups": ["01M9NPQTFTC9D1E5F7G3H8J2K4"],
  "link_state": { "state": "active", "changed_at": "2026-12-12T15:40:03+01:00" },
  "derivative": { "status": "done",
                  "file": "derived/01M9NB4PXRV8N2QK4R7T1W9XAB/web.mp4",
                  "ffmpeg_version": "6.1.1", "attempts": 1 },
  "print_batches": ["2027-01-batch-01"]
}`

const exampleM1 = `{
  "schema": "qmember/memory/v1",
  "id": "01M9QATDR5B4C6D8E2F1G3H5J7",
  "slug": "19870600-4K8D2W5NB3XG4",
  "sha256": "a45c752bf627e429e5508fb6b4ddcaa7f8c8119457fdb1dde29f8233ecb18c7f",
  "original_file": "media/2026/12/01M9QATDR5B4C6D8E2F1G3H5J7/original.m4a",
  "original_filename": "Kassette 1987 Seite A.m4a",
  "kind": "audio",
  "content_type": "audio/mp4",
  "probed_container": "mp4/none/aac",
  "size_bytes": 28710512,
  "duration_seconds": 1794.2,
  "title": "Cassette 1987, side A",
  "recorded_at": "1987-06-01T00:00:00+02:00",
  "recorded_at_precision": "month",
  "ingested_at": "2026-12-13T10:12:55+01:00",
  "uploaded_by": "owner",
  "groups": [],
  "link_state": { "state": "active", "changed_at": "2026-12-13T10:12:55+01:00" }
}`

func asMap(t *testing.T, b []byte) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestWorkedExamplesRoundTrip(t *testing.T) {
	for _, ex := range []string{exampleLater, exampleM1} {
		m, err := Decode([]byte(ex))
		if err != nil {
			t.Fatalf("worked example does not decode: %v", err)
		}
		out, err := Encode(m)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(asMap(t, out), asMap(t, []byte(ex))) {
			t.Errorf("round trip changed the sidecar:\n%s", out)
		}
		if !bytes.HasSuffix(out, []byte("}\n")) || bytes.Contains(out, []byte("\r")) || bytes.HasPrefix(out, []byte("\xef\xbb\xbf")) {
			t.Error("encoding must be LF, newline-terminated, no BOM")
		}
		if !bytes.Contains(out, []byte("\n  \"schema\": ")) {
			t.Error("encoding must be 2-space indented")
		}
	}
	// Known keys come out in the schema's order.
	m, _ := Decode([]byte(exampleM1))
	out, _ := Encode(m)
	order := []string{`"schema"`, `"id"`, `"slug"`, `"sha256"`, `"original_file"`, `"kind"`, `"title"`, `"recorded_at"`, `"ingested_at"`, `"groups"`, `"link_state"`}
	last := -1
	for _, k := range order {
		i := bytes.Index(out, []byte(k))
		if i <= last {
			t.Fatalf("%s out of order in\n%s", k, out)
		}
		last = i
	}
	// M1 writes groups as [] (never null) and omits derivative.
	if !bytes.Contains(out, []byte(`"groups": []`)) || bytes.Contains(out, []byte("derivative")) {
		t.Fatalf("unexpected M1 encoding:\n%s", out)
	}
}

// A sidecar is read by people in a text editor (sidecar-schema intro): & < >
// are written as themselves, never as \u0026, \u003c, \u003e, in known
// fields, unknown fields and their keys alike, and read back unchanged.
func TestEncodeKeepsHTMLCharactersLiteral(t *testing.T) {
	m, err := Decode([]byte(strings.Replace(exampleM1, `"groups": [],`, `"groups": [], "future <&> key": "R&D <tape>",`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	m.Title = "Tom & Jerry <3 > all"
	m.Note = "<b>not bold</b> & so on"
	m.People = []string{"Ann & Bob", "<Carol>"}
	m.Place = "Smith & Sons, Main St. > 3rd floor"
	m.LinkState.NoticeText = "Removed <for now> & kept"
	out, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"title": "Tom & Jerry <3 > all"`,
		`"note": "<b>not bold</b> & so on"`,
		`"Ann & Bob"`, `"<Carol>"`,
		`"place": "Smith & Sons, Main St. > 3rd floor"`,
		`"notice_text": "Removed <for now> & kept"`,
		`"future <&> key": "R&D <tape>"`,
	} {
		if !bytes.Contains(out, []byte(want)) {
			t.Errorf("encoding lacks %s", want)
		}
	}
	for _, esc := range []string{`\u0026`, `\u003c`, `\u003e`} {
		if bytes.Contains(out, []byte(esc)) {
			t.Errorf("encoding escapes HTML characters (%s):\n%s", esc, out)
		}
	}
	back, err := Decode(out)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back, m) {
		t.Errorf("round trip changed the memory:\n%+v\n%+v", back, m)
	}
	again, err := Encode(back)
	if err != nil || !bytes.Equal(again, out) {
		t.Errorf("encoding is not stable (err %v):\n%s\n%s", err, out, again)
	}
}

func TestRejectsUnknownSchema(t *testing.T) {
	for _, s := range []string{"qmember/memory/v2", "qmember/group/v1", ""} {
		ex := strings.Replace(exampleM1, `"qmember/memory/v1"`, `"`+s+`"`, 1)
		if _, err := Decode([]byte(ex)); !errors.Is(err, ErrUnknownSchema) {
			t.Errorf("schema %q: err = %v, want ErrUnknownSchema", s, err)
		}
	}
	noSchema := strings.Replace(exampleM1, `"schema": "qmember/memory/v1",`, "", 1)
	if _, err := Decode([]byte(noSchema)); !errors.Is(err, ErrUnknownSchema) {
		t.Errorf("missing schema: err = %v", err)
	}
}

func TestUnknownFieldsArePreserved(t *testing.T) {
	ex := strings.Replace(exampleM1, `"groups": [],`, `"groups": [], "future_field": {"a": [1, 2]}, "another": "x",`, 1)
	m, err := Decode([]byte(ex))
	if err != nil {
		t.Fatal(err)
	}
	m.LinkState = LinkState{State: StateRemoved, ChangedAt: "2026-12-13T11:00:00+01:00", NoticeText: "This memory was removed by the family."}
	out, err := Encode(m)
	if err != nil {
		t.Fatal(err)
	}
	got := asMap(t, out)
	if got["another"] != "x" || got["future_field"] == nil {
		t.Fatalf("unknown fields dropped:\n%s", out)
	}
	if got["link_state"].(map[string]any)["state"] != "removed" {
		t.Fatal("edit lost")
	}
}

func TestPrecisionDefaultsToExact(t *testing.T) {
	ex := strings.Replace(exampleLater, `"recorded_at_precision": "exact",`, "", 1)
	m, err := Decode([]byte(ex))
	if err != nil {
		t.Fatal(err)
	}
	if m.RecordedAtPrecision != "exact" {
		t.Fatalf("precision = %q", m.RecordedAtPrecision)
	}
}

// kindType is the kind and content_type lines as the worked examples write
// them.
func kindType(kind, contentType string) string {
	return `"kind": "` + kind + `",` + "\n" + `  "content_type": "` + contentType + `"`
}

func TestValidation(t *testing.T) {
	bad := map[string][2]string{
		"null recorded_at with month precision": {`"recorded_at": "1987-06-01T00:00:00+02:00"`, `"recorded_at": null`},
		"unknown precision with a date":         {`"recorded_at_precision": "month"`, `"recorded_at_precision": "unknown"`},
		"absolute original_file":                {`"original_file": "media/`, `"original_file": "/srv/qmember/media/`},
		"original_file in another dir":          {`01M9QATDR5B4C6D8E2F1G3H5J7/original.m4a`, `01M9NB4PXRV8N2QK4R7T1W9XAB/original.m4a`},
		"original_file not named original":      {`/original.m4a"`, `/cassette.m4a"`},
		"bad check character":                   {`"slug": "19870600-4K8D2W5NB3XG4"`, `"slug": "19870600-4K8D2W5NB3XG5"`},
		"non-canonical slug":                    {`"slug": "19870600-4K8D2W5NB3XG4"`, `"slug": "198706004K8D2W5NB3XG4"`},
		"uppercase sha256":                      {`"sha256": "a45c`, `"sha256": "A45C`},
		"missing link state":                    {`"link_state": { "state": "active",`, `"link_state": { "state": "",`},
		"audio served as html":                  {`"content_type": "audio/mp4"`, `"content_type": "text/html"`},
		"audio with a video type":               {`"content_type": "audio/mp4"`, `"content_type": "video/mp4"`},
		"audio with a parameter":                {`"content_type": "audio/mp4"`, `"content_type": "audio/mp4; codecs=mp4a.40.2"`},
		"video with an audio type":              {kindType("audio", "audio/mp4"), kindType("video", "audio/mp4")},
		"video served as svg":                   {kindType("audio", "audio/mp4"), kindType("video", "image/svg+xml")},
	}
	for name, rep := range bad {
		ex := strings.Replace(exampleM1, rep[0], rep[1], 1)
		if ex == exampleM1 {
			t.Fatalf("%s: replacement did not apply", name)
		}
		if _, err := Decode([]byte(ex)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// The unknown precision with a null date is valid (slug date 00000000).
	ex := strings.NewReplacer(
		`"recorded_at": "1987-06-01T00:00:00+02:00"`, `"recorded_at": null`,
		`"recorded_at_precision": "month"`, `"recorded_at_precision": "unknown"`,
	).Replace(exampleM1)
	if _, err := Decode([]byte(ex)); err != nil {
		t.Errorf("unknown precision with null recorded_at refused: %v", err)
	}
	// Every cell of the whitelist (sidecar-schema §1.2) is accepted.
	for kind, types := range map[string][]string{
		"video": {"video/mp4", "video/webm", "video/ogg"},
		"audio": {"audio/mp4", "audio/webm", "audio/mpeg", "audio/wav", "audio/flac", "audio/ogg"},
	} {
		for _, ct := range types {
			ex := strings.Replace(exampleM1, kindType("audio", "audio/mp4"), kindType(kind, ct), 1)
			if !strings.Contains(ex, kindType(kind, ct)) {
				t.Fatalf("%s %s: replacement did not apply", kind, ct)
			}
			m, err := Decode([]byte(ex))
			if err != nil {
				t.Errorf("%s %s refused: %v", kind, ct, err)
			} else if !m.Inline() {
				t.Errorf("%s %s is not inline", kind, ct)
			}
		}
	}
	// A kind this version doesn't know is readable with any type, and is
	// never inline: it is offered as a download only (sidecar-schema §4).
	ex = strings.Replace(exampleM1, kindType("audio", "audio/mp4"), kindType("hologram", "text/html"), 1)
	if m, err := Decode([]byte(ex)); err != nil || m.Inline() {
		t.Errorf("unknown kind: err %v, inline %v", err, m != nil && m.Inline())
	}
	// Unknown values of extensible enums are readable (and fail closed later).
	ex = strings.Replace(exampleM1, `"state": "active"`, `"state": "gated"`, 1)
	m, err := Decode([]byte(ex))
	if err != nil {
		t.Fatalf("unknown link state must be readable: %v", err)
	}
	if m.LinkState.Playable() {
		t.Fatal("unknown link state must not be playable")
	}
}

func TestWriteReadScan(t *testing.T) {
	r, err := dataroot.Init(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	m, err := Decode([]byte(exampleM1))
	if err != nil {
		t.Fatal(err)
	}
	if err := dataroot.MkdirAllSynced(r.Abs(m.Dir())); err != nil {
		t.Fatal(err)
	}
	if err := Write(r, m); err != nil {
		t.Fatal(err)
	}
	got, err := Read(r, m.Dir())
	if err != nil {
		t.Fatal(err)
	}
	if got.Slug != m.Slug || got.Title != m.Title {
		t.Fatalf("read back %+v", got)
	}

	// An interrupted ingest, an unreadable sidecar, a stray tmp file and
	// unknown files are not memories.
	interrupted := "media/2026/12/01M9QB0000000000000000000A"
	if err := dataroot.MkdirAllSynced(r.Abs(interrupted)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.Abs(path.Join(interrupted, "original.mp4")), []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.Abs(path.Join(interrupted, "memory.json.tmp")), []byte("{"), 0o640); err != nil {
		t.Fatal(err)
	}
	broken := "media/2026/12/01M9QB0000000000000000000B"
	if err := dataroot.MkdirAllSynced(r.Abs(broken)); err != nil {
		t.Fatal(err)
	}
	v2 := strings.Replace(exampleM1, "qmember/memory/v1", "qmember/memory/v2", 1)
	if err := os.WriteFile(r.Abs(path.Join(broken, "memory.json")), []byte(v2), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.Abs("media/2026/12/notes.txt"), []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := dataroot.MkdirAllSynced(r.Abs("media/misc")); err != nil {
		t.Fatal(err)
	}
	mems, problems, err := Scan(r)
	if err != nil {
		t.Fatal(err)
	}
	if len(mems) != 1 || mems[0].ID != m.ID {
		t.Fatalf("Scan memories = %v", mems)
	}
	kinds := map[string]string{}
	for _, p := range problems {
		kinds[p.Dir] = p.Kind
	}
	if kinds[interrupted] != ProblemInterrupted || kinds[broken] != ProblemUnreadable || len(kinds) != 2 {
		t.Fatalf("problems = %v", problems)
	}
}
