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

// An album as M1b writes it: the frozen v1 fields plus owner and shared_with
// (sidecar-schema §2, v1.x).
const exampleAlbum = `{
  "schema": "qmember/group/v1",
  "id": "01M9QBZ3K4D7N8P2R5S6T9V0WX",
  "slug": "20261213-2VB5DNH6AWH0D",
  "title": "Christmas 2026",
  "created_at": "2026-12-13T18:02:41+01:00",
  "link_state": {
    "state": "active",
    "changed_at": "2026-12-13T18:02:41+01:00"
  },
  "description": "The whole family at Grandma's.",
  "owner": "anna",
  "shared_with": [
    "ben"
  ]
}
`

func TestGroupRoundTrip(t *testing.T) {
	g, err := DecodeGroup([]byte(exampleAlbum))
	if err != nil {
		t.Fatal(err)
	}
	if g.OwnerHandle() != "anna" || !g.SharedWithHandle("ben") || g.SharedWithHandle("anna") || g.Dir() != "groups/01M9QBZ3K4D7N8P2R5S6T9V0WX" {
		t.Fatalf("group = %+v", g)
	}
	b, err := EncodeGroup(g)
	if err != nil || string(b) != exampleAlbum {
		t.Fatalf("re-encoded:\n%s\n%v", b, err)
	}
	// An album that isn't shared still writes shared_with: [].
	g.SharedWith = nil
	b, _ = EncodeGroup(g)
	if !strings.Contains(string(b), `"shared_with": []`) {
		t.Fatalf("no empty shared_with:\n%s", b)
	}
	// A group without owner (as M2 might write one) belongs to the archive's
	// owner and carries no shared_with.
	g.Owner = ""
	b, _ = EncodeGroup(g)
	g2, err := DecodeGroup(b)
	if err != nil || g2.OwnerHandle() != "owner" || strings.Contains(string(b), "shared_with") || strings.Contains(string(b), `"owner"`) {
		t.Fatalf("ownerless group:\n%s\n%v", b, err)
	}
}

func TestGroupUnknownFieldsArePreserved(t *testing.T) {
	in := strings.Replace(exampleAlbum, `"owner": "anna",`, `"owner": "anna", "zz_future": {"a": 1}, "aa_future": true,`, 1)
	g, err := DecodeGroup([]byte(in))
	if err != nil {
		t.Fatal(err)
	}
	g.Title = "Renamed"
	b, _ := EncodeGroup(g)
	again, err := DecodeGroup(b)
	var zz bytes.Buffer
	json.Compact(&zz, again.Extra["zz_future"])
	if err != nil || zz.String() != `{"a":1}` || string(again.Extra["aa_future"]) != "true" || again.Title != "Renamed" {
		t.Fatalf("unknown fields lost:\n%s", b)
	}
}

func TestGroupValidation(t *testing.T) {
	for name, edit := range map[string]func(string) string{
		"schema":     func(s string) string { return strings.Replace(s, "qmember/group/v1", "qmember/group/v2", 1) },
		"id":         func(s string) string { return strings.Replace(s, "01M9QBZ3K4D7N8P2R5S6T9V0WX", "nope", 1) },
		"slug":       func(s string) string { return strings.Replace(s, "2VB5DNH6AWH0D", "2VB5DNH6AWH0E", 1) },
		"title":      func(s string) string { return strings.Replace(s, `"Christmas 2026"`, `""`, 1) },
		"created_at": func(s string) string { return strings.Replace(s, `"2026-12-13T18:02:41+01:00",`, `"yesterday",`, 1) },
	} {
		if _, err := DecodeGroup([]byte(edit(exampleAlbum))); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := DecodeGroup([]byte(strings.Replace(exampleAlbum, "qmember/group/v1", "qmember/group/v2", 1))); !errors.Is(err, ErrUnknownSchema) {
		t.Errorf("unknown schema: %v", err)
	}
}

func TestWriteReadScanGroups(t *testing.T) {
	r, err := dataroot.Init(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if gs, ps, err := ScanGroups(r); err != nil || len(gs) != 0 || len(ps) != 0 {
		t.Fatalf("scan without groups/ = %v %v %v", gs, ps, err)
	}
	g, _ := DecodeGroup([]byte(exampleAlbum))
	if err := WriteGroup(r, g); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(r.Abs(path.Join(g.Dir(), GroupFileName)))
	if string(b) != exampleAlbum {
		t.Fatalf("written:\n%s", b)
	}
	back, err := ReadGroup(r, g.ID)
	if err != nil || !reflect.DeepEqual(back, g) {
		t.Fatalf("read back %+v %v", back, err)
	}
	// An interrupted directory and a broken file are problems, not groups.
	os.MkdirAll(r.Abs("groups/01M9QC0000000000000000000A"), 0o750)
	os.MkdirAll(r.Abs("groups/01M9QC0000000000000000000B"), 0o750)
	os.WriteFile(r.Abs("groups/01M9QC0000000000000000000B/group.json"), []byte("{"), 0o640)
	os.MkdirAll(r.Abs("groups/not-a-ulid"), 0o750)
	gs, ps, err := ScanGroups(r)
	if err != nil || len(gs) != 1 || gs[0].ID != g.ID || len(ps) != 2 ||
		ps[0].Kind != ProblemInterrupted || ps[1].Kind != ProblemUnreadable {
		t.Fatalf("scan = %v %v %v", gs, ps, err)
	}
}

func TestDisplayOrder(t *testing.T) {
	at := func(s string) *string { return &s }
	mem := func(id string, rec *string) *Memory { return &Memory{ID: id, RecordedAt: rec} }
	members := []*Memory{
		mem("01M9QC00000000000000000001", at("2026-12-24T18:00:00+01:00")),
		mem("01M9QC00000000000000000002", nil),
		mem("01M9QC00000000000000000003", at("1987-06-01T00:00:00+02:00")),
		mem("01M9QC00000000000000000004", at("2026-12-24T18:00:00+01:00")),
		mem("01M9QC00000000000000000005", at("2000-01-01T00:00:00Z")),
	}
	g := &Group{Order: []string{"01M9QC00000000000000000005", "01M9QC0000000000000000000Z", "01M9QC00000000000000000005"}}
	got := g.DisplayOrder(members)
	want := []string{
		"01M9QC00000000000000000005", // from order; a non-member and a repeat are ignored
		"01M9QC00000000000000000003", // then by recorded_at
		"01M9QC00000000000000000001", // equal times: by id
		"01M9QC00000000000000000004",
		"01M9QC00000000000000000002", // unknown date last
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("order = %v", got)
	}
}

// also_uploaded_by is a known v1.x field: decoded, written back in schema
// order, never in Extra, omitted when empty.
func TestAlsoUploadedBy(t *testing.T) {
	m, err := Decode([]byte(strings.Replace(exampleM1, `"uploaded_by": "owner",`, `"uploaded_by": "anna", "also_uploaded_by": ["ben"],`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Extra) != 0 || !m.UploadedByHandle("anna") || !m.UploadedByHandle("ben") || m.UploadedByHandle("owner") {
		t.Fatalf("memory = %+v", m)
	}
	b, _ := Encode(m)
	if !strings.Contains(string(b), "\"uploaded_by\": \"anna\",\n  \"also_uploaded_by\": [\n    \"ben\"\n  ],\n  \"groups\"") {
		t.Fatalf("encoded:\n%s", b)
	}
	m.AlsoUploadedBy = nil
	b, _ = Encode(m)
	if strings.Contains(string(b), "also_uploaded_by") {
		t.Fatal("an empty also_uploaded_by is written")
	}
}
