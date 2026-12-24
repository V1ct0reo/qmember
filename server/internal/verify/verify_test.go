package verify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/index"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
)

// The ADR 0003 vectors and the sidecar-schema worked example's IDs.
const (
	slugA = "20261212-7Q2M9XHP4RT0M"
	idA   = "01M9NB4PXRV8N2QK4R7T1W9XAB"
	slugB = "19870600-4K8D2W5NB3XG4"
	idB   = "01M9QATDR5B4C6D8E2F1G3H5J7"
)

func strp(s string) *string { return &s }

// archive is a data root with two sound memories, an index and INDEX.csv.
func archive(t *testing.T) *dataroot.Root {
	t.Helper()
	r, err := dataroot.Init(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	add(t, r, idA, slugA, 4096)
	add(t, r, idB, slugB, 1500)
	if _, err := index.Reindex(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	return r
}

func add(t *testing.T, r *dataroot.Root, id, s string, size int) *sidecar.Memory {
	t.Helper()
	data := make([]byte, size)
	for i := range data {
		data[i] = byte(i*7 + len(id) + int(id[len(id)-1]))
	}
	sum := sha256.Sum256(data)
	dir := "media/2026/12/" + id
	m := &sidecar.Memory{
		Schema: sidecar.SchemaMemoryV1, ID: id, Slug: s, SHA256: hex.EncodeToString(sum[:]),
		OriginalFile: dir + "/original.mp4", Kind: "video", ContentType: "video/mp4", ProbedContainer: "mp4/mpeg4/aac",
		SizeBytes: int64(size), Title: "A memory", RecordedAt: strp("2026-12-12T15:04:12+01:00"), RecordedAtPrecision: "exact",
		IngestedAt: "2026-12-12T15:40:03+01:00", UploadedBy: "owner", Groups: []string{},
		LinkState: sidecar.LinkState{State: "active", ChangedAt: "2026-12-12T15:40:03+01:00"},
	}
	if err := dataroot.MkdirAllSynced(r.Abs(dir)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(r.Abs(m.OriginalFile), data, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := sidecar.Write(r, m); err != nil {
		t.Fatal(err)
	}
	return m
}

func dirOf(id string) string { return "media/2026/12/" + id }

// tree lists every file and directory of the data root with its size, mode
// and modification time.
func tree(t *testing.T, r *dataroot.Root) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(r.Dir(), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(r.Dir(), p)
		out = append(out, fmt.Sprintf("%s %d %v %d", rel, fi.Size(), fi.Mode(), fi.ModTime().UnixNano()))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

func categories(fs []Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.Category+" "+f.Path)
	}
	sort.Strings(out)
	return out
}

func TestSoundArchive(t *testing.T) {
	r := archive(t)
	before := tree(t, r)
	rep, err := Run(r)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK() || rep.Memories != 2 || rep.Hashed != 2 || rep.HashedBytes != 4096+1500 || len(rep.Notes) != 0 {
		t.Fatalf("report = %+v", rep)
	}
	// verify writes nothing: not a file, not a directory, not a timestamp.
	if after := tree(t, r); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Fatalf("verify changed the data root:\nbefore %v\nafter  %v", before, after)
	}
}

// Each damage is found, in its own category; only a mismatching original
// is loud (ADR 0005).
func TestFindsDamage(t *testing.T) {
	cases := []struct {
		name   string
		damage func(t *testing.T, r *dataroot.Root)
		want   []string
		loud   bool
	}{
		{"a flipped byte", func(t *testing.T, r *dataroot.Root) {
			p := r.Abs(dirOf(idA) + "/original.mp4")
			b, _ := os.ReadFile(p)
			b[100] ^= 0xff
			os.WriteFile(p, b, 0o640)
		}, []string{HashMismatch + " " + dirOf(idA) + "/original.mp4"}, true},
		{"zero-length original", func(t *testing.T, r *dataroot.Root) {
			os.Truncate(r.Abs(dirOf(idB)+"/original.mp4"), 0)
		}, []string{HashMismatch + " " + dirOf(idB) + "/original.mp4"}, true},
		{"a truncated original", func(t *testing.T, r *dataroot.Root) {
			os.Truncate(r.Abs(dirOf(idB)+"/original.mp4"), 1000)
		}, []string{HashMismatch + " " + dirOf(idB) + "/original.mp4"}, true},
		{"sidecar without media", func(t *testing.T, r *dataroot.Root) {
			os.Remove(r.Abs(dirOf(idA) + "/original.mp4"))
		}, []string{MissingOriginal + " " + dirOf(idA) + "/original.mp4"}, false},
		{"media without sidecar", func(t *testing.T, r *dataroot.Root) {
			os.Remove(r.Abs(dirOf(idB) + "/memory.json"))
		}, []string{NoSidecar + " " + dirOf(idB)}, false},
		{"an empty memory directory", func(t *testing.T, r *dataroot.Root) {
			os.MkdirAll(r.Abs("media/2026/11/01M9NAMB64H3M6P0R2S8T4V5W7"), 0o750)
		}, []string{NoSidecar + " media/2026/11/01M9NAMB64H3M6P0R2S8T4V5W7"}, false},
		{"broken sidecar JSON", func(t *testing.T, r *dataroot.Root) {
			os.WriteFile(r.Abs(dirOf(idA)+"/memory.json"), []byte(`{"schema": "qmember/memory/v1", "id": `), 0o640)
		}, []string{UnreadableSidecar + " " + dirOf(idA) + "/memory.json"}, false},
		{"unknown schema", func(t *testing.T, r *dataroot.Root) {
			p := r.Abs(dirOf(idA) + "/memory.json")
			b, _ := os.ReadFile(p)
			os.WriteFile(p, []byte(strings.Replace(string(b), "qmember/memory/v1", "qmember/memory/v9", 1)), 0o640)
		}, []string{UnreadableSidecar + " " + dirOf(idA) + "/memory.json"}, false},
		{"absolute original_file", func(t *testing.T, r *dataroot.Root) {
			p := r.Abs(dirOf(idA) + "/memory.json")
			b, _ := os.ReadFile(p)
			os.WriteFile(p, []byte(strings.Replace(string(b), `"original_file": "media/`, `"original_file": "/srv/qmember/media/`, 1)), 0o640)
		}, []string{AbsolutePath + " " + dirOf(idA) + "/memory.json"}, false},
		{"the host path in a sidecar", func(t *testing.T, r *dataroot.Root) {
			m, _ := sidecar.Read(r, dirOf(idB))
			m.Note = "copied from " + r.Dir() + "/import"
			sidecar.Write(r, m)
		}, []string{AbsolutePath + " " + dirOf(idB) + "/memory.json"}, false},
		{"an absolute path in INDEX.csv", func(t *testing.T, r *dataroot.Root) {
			p := r.Abs("INDEX.csv")
			b, _ := os.ReadFile(p)
			os.WriteFile(p, []byte(strings.Replace(string(b), ",media/", ",/srv/qmember/media/", 1)), 0o640)
		}, []string{AbsolutePath + " INDEX.csv"}, false},
		{"two sidecars, one slug", func(t *testing.T, r *dataroot.Root) {
			add(t, r, "01M9NAMB64H3M6P0R2S8T4V5W7", slugA, 10)
			// Reported at the second directory in walk order.
		}, []string{DuplicateSlug + " " + dirOf(idA)}, false},
		{"two sidecars, one sha256", func(t *testing.T, r *dataroot.Root) {
			// A's bytes again, as a second memory with its own id and slug.
			m, err := sidecar.Read(r, dirOf(idA))
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(r.Abs(m.OriginalFile))
			if err != nil {
				t.Fatal(err)
			}
			m.ID, m.Slug = "01M9NAMB64H3M6P0R2S8T4V5W7", "20261212-1RWP8EXBQFZC8"
			m.OriginalFile = dirOf(m.ID) + "/original.mp4"
			if err := os.MkdirAll(r.Abs(dirOf(m.ID)), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(r.Abs(m.OriginalFile), b, 0o640); err != nil {
				t.Fatal(err)
			}
			if err := sidecar.Write(r, m); err != nil {
				t.Fatal(err)
			}
			// Reported at the second directory in walk order.
		}, []string{DuplicateSHA256 + " " + dirOf(idA)}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := archive(t)
			c.damage(t, r)
			before := tree(t, r)
			rep, err := Run(r)
			if err != nil {
				t.Fatal(err)
			}
			if got := categories(rep.Problems); strings.Join(got, "\n") != strings.Join(c.want, "\n") {
				t.Fatalf("problems = %v, want %v", rep.Problems, c.want)
			}
			if rep.OK() || (len(rep.Loud()) > 0) != c.loud {
				t.Fatalf("OK %v, loud %v", rep.OK(), rep.Loud())
			}
			if after := tree(t, r); strings.Join(after, "\n") != strings.Join(before, "\n") {
				t.Fatal("verify changed the data root")
			}
		})
	}
}

// Files readers ignore are listed as notes and don't fail verify
// (sidecar-schema §6 rules 5 and 7).
func TestNotes(t *testing.T) {
	r := archive(t)
	os.WriteFile(r.Abs(dirOf(idA)+"/thumbs.db"), []byte("x"), 0o640)
	os.WriteFile(r.Abs(dirOf(idA)+"/memory.json.tmp"), []byte("{"), 0o640)
	os.WriteFile(r.Abs(dirOf(idB)+"/original.mov"), []byte("x"), 0o640)
	os.WriteFile(r.Abs("media/2026/README"), []byte("x"), 0o640)
	os.MkdirAll(r.Abs("media/misc"), 0o750)
	rep, err := Run(r)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		UnknownFile + " " + dirOf(idA) + "/memory.json.tmp",
		UnknownFile + " " + dirOf(idA) + "/thumbs.db",
		UnknownFile + " " + dirOf(idB) + "/original.mov",
		UnknownFile + " " + path.Join("media/2026", "README"),
		UnknownFile + " media/misc",
	}
	sort.Strings(want)
	if !rep.OK() || strings.Join(categories(rep.Notes), "\n") != strings.Join(want, "\n") {
		t.Fatalf("problems %v, notes %v", rep.Problems, categories(rep.Notes))
	}
}

// The M1b additions are sound: a memory with uploaded_by naming a member,
// also_uploaded_by and a group in groups, and the album's groups/<ULID>/
// group.json, give no problem and no note.
func TestMembersAndAlbumsAreSound(t *testing.T) {
	r, err := dataroot.Init(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	m := add(t, r, idA, slugA, 4096)
	m.UploadedBy, m.AlsoUploadedBy, m.Groups = "anna", []string{"ben"}, []string{"01M9QBZ3K4D7N8P2R5S6T9V0WX"}
	if err := sidecar.Write(r, m); err != nil {
		t.Fatal(err)
	}
	g := &sidecar.Group{Schema: sidecar.SchemaGroupV1, ID: "01M9QBZ3K4D7N8P2R5S6T9V0WX", Slug: "20261213-2VB5DNH6AWH0D",
		Title: "Christmas 2026", CreatedAt: "2026-12-13T18:02:41+01:00", Owner: "anna", SharedWith: []string{"ben"},
		LinkState: sidecar.LinkState{State: "active", ChangedAt: "2026-12-13T18:02:41+01:00"}}
	if err := sidecar.WriteGroup(r, g); err != nil {
		t.Fatal(err)
	}
	if _, err := index.Reindex(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	rep, err := Run(r)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK() || rep.Memories != 1 || len(rep.Notes) != 0 {
		t.Fatalf("report = %+v", rep)
	}
}

// The print ledger and the still pictures (ADR 0025): a damaged ledger file
// is damage, a lost picture is only a note, because the server makes it
// again.
func TestLedgerAndPosters(t *testing.T) {
	r := archive(t)
	m := add(t, r, "01M9NB4PXRV8N2QK4R7T1W9XAB", "20261212-7Q2M9XHP4RT0M", 100)
	m.Poster = &sidecar.Poster{Status: sidecar.PosterDone, Width: 4, Height: 3, Attempts: 1}
	if err := sidecar.Write(r, m); err != nil {
		t.Fatal(err)
	}
	const label, batch = "01M9QBZ3K4D7N8P2R5S6T9V0WX", "01M9QBZ3K4D7N8P2R5S6T9V0WY"
	at := "2026-12-24T18:00:00+01:00"
	target := sidecar.Target{Scope: "memory", ID: m.ID, Slug: m.Slug}
	l := &sidecar.Label{Schema: sidecar.SchemaLabelV1, ID: label, Encoded: "HTTPS://EXAMPLE.INVALID/M/" + m.Slug, Host: "EXAMPLE.INVALID",
		Target: target, PrintBatch: batch, PrintedAt: at, Status: "printed"}
	p := &sidecar.Print{Schema: sidecar.SchemaPrintV1, ID: batch, PrintedAt: at, PrintedBy: "anna", Format: "pocket", Look: []byte("{}"),
		Base: "https://example.invalid", Items: []sidecar.PrintItem{{LabelID: label, Target: target}}}
	write := func(rel, content string) {
		t.Helper()
		if err := dataroot.MkdirAllSynced(filepath.Dir(r.Abs(rel))); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(r.Abs(rel), []byte(content), 0o640); err != nil {
			t.Fatal(err)
		}
	}
	if err := sidecar.WriteLabel(r, l); err != nil {
		t.Fatal(err)
	}
	if err := sidecar.WritePrint(r, p); err != nil {
		t.Fatal(err)
	}
	only := func(fs []Finding) string {
		var out []string
		for _, f := range fs {
			out = append(out, f.Category)
		}
		sort.Strings(out)
		return strings.Join(out, " ")
	}
	check := func(when string, problems, notes []string) {
		t.Helper()
		rep, err := Run(r)
		if err != nil {
			t.Fatal(err)
		}
		if only(rep.Problems) != strings.Join(problems, " ") {
			t.Errorf("%s: problems %v, want %v", when, rep.Problems, problems)
		}
		if only(rep.Notes) != strings.Join(notes, " ") {
			t.Errorf("%s: notes %v, want %v", when, rep.Notes, notes)
		}
	}
	check("without page and pictures", []string{UnreadablePrint}, []string{MissingPoster, MissingPoster})
	write(p.Dir()+"/sheet.html", "<!doctype html>")
	write(m.DerivedDir()+"/poster.jpg", "x")
	write(m.DerivedDir()+"/thumb.jpg", "x")
	check("complete", nil, nil)

	// A label the print names is gone, with its directory or without.
	kept, _ := os.ReadFile(r.Abs(l.Dir() + "/label.json"))
	os.Remove(r.Abs(l.Dir() + "/label.json"))
	check("label.json gone", []string{UnreadableLabel}, nil)
	os.Remove(r.Abs(l.Dir()))
	check("label directory gone", []string{UnreadableLabel}, nil)
	write(l.Dir()+"/label.json", string(kept))
	// Stopped between the labels and the print: the label has no batch.
	os.Rename(r.Abs(p.Dir()), r.Abs("moved"))
	check("print never finished", nil, []string{InterruptedPrint})
	os.Rename(r.Abs("moved"), r.Abs(p.Dir()))
	check("complete again", nil, nil)

	os.Mkdir(r.Abs("labels/01M9QBZ3K4D7N8P2R5S6T9V0WZ"), 0o750)
	check("interrupted", nil, []string{InterruptedPrint})
	write(p.Dir()+"/sheet.html", "<!-- "+r.Dir()+" -->")
	check("host path", []string{AbsolutePath}, []string{InterruptedPrint})
	write(l.Dir()+"/label.json", "{")
	write(p.Dir()+"/print.json", `{"schema": "qmember/print/v1"}`)
	check("damaged", []string{UnreadableLabel, UnreadablePrint}, []string{InterruptedPrint})
}
