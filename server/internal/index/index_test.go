package index

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
)

func ptr[T any](v T) *T { return &v }

// The two worked examples of sidecar-schema.md §1.5 (the fields INDEX.csv uses).
func exampleMemories() []*sidecar.Memory {
	return []*sidecar.Memory{
		{
			Schema: sidecar.SchemaMemoryV1, ID: "01M9NB4PXRV8N2QK4R7T1W9XAB", Slug: "20261212-7Q2M9XHP4RT0M",
			SHA256:       "26b6da4aac54c89cc177f7fa80c006b4cb584fee539aa0b80b5f57f7916b1c07",
			OriginalFile: "media/2026/12/01M9NB4PXRV8N2QK4R7T1W9XAB/original.mp4",
			Kind:         "video", ContentType: "video/mp4", ProbedContainer: "mp4/hevc/aac", SizeBytes: 6913442816,
			Title: "Grandpa tells the 1963 winter story", RecordedAt: ptr("2026-12-12T15:04:12+01:00"),
			RecordedAtPrecision: "exact", IngestedAt: "2026-12-12T15:40:03+01:00", UploadedBy: "owner",
			Groups:    []string{},
			LinkState: sidecar.LinkState{State: "active", ChangedAt: "2026-12-12T15:40:03+01:00"},
		},
		{
			Schema: sidecar.SchemaMemoryV1, ID: "01M9QATDR5B4C6D8E2F1G3H5J7", Slug: "19870600-4K8D2W5NB3XG4",
			SHA256:       "a45c752bf627e429e5508fb6b4ddcaa7f8c8119457fdb1dde29f8233ecb18c7f",
			OriginalFile: "media/2026/12/01M9QATDR5B4C6D8E2F1G3H5J7/original.m4a",
			Kind:         "audio", ContentType: "audio/mp4", ProbedContainer: "mp4/none/aac", SizeBytes: 28710512,
			Title: "Cassette 1987, side A", RecordedAt: ptr("1987-06-01T00:00:00+02:00"),
			RecordedAtPrecision: "month", IngestedAt: "2026-12-13T10:12:55+01:00", UploadedBy: "owner",
			Groups:    []string{},
			LinkState: sidecar.LinkState{State: "active", ChangedAt: "2026-12-13T10:12:55+01:00"},
		},
	}
}

// The INDEX.csv example of sidecar-schema.md §7, verbatim (CRLF line endings).
const exampleCSV = "slug,recorded_at,recorded_at_precision,title,kind,link_state,original_file,sha256,id\r\n" +
	"19870600-4K8D2W5NB3XG4,1987-06-01T00:00:00+02:00,month,\"Cassette 1987, side A\",audio,active,media/2026/12/01M9QATDR5B4C6D8E2F1G3H5J7/original.m4a,a45c752bf627e429e5508fb6b4ddcaa7f8c8119457fdb1dde29f8233ecb18c7f,01M9QATDR5B4C6D8E2F1G3H5J7\r\n" +
	"20261212-7Q2M9XHP4RT0M,2026-12-12T15:04:12+01:00,exact,Grandpa tells the 1963 winter story,video,active,media/2026/12/01M9NB4PXRV8N2QK4R7T1W9XAB/original.mp4,26b6da4aac54c89cc177f7fa80c006b4cb584fee539aa0b80b5f57f7916b1c07,01M9NB4PXRV8N2QK4R7T1W9XAB\r\n"

func TestCSVMatchesSchemaExample(t *testing.T) {
	b, err := EncodeCSV(exampleMemories())
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != exampleCSV {
		t.Fatalf("INDEX.csv differs from sidecar-schema §7:\n%q\nwant\n%q", b, exampleCSV)
	}
	// unknown precision: recorded_at is empty.
	m := exampleMemories()[1]
	m.RecordedAt, m.RecordedAtPrecision = nil, "unknown"
	b, _ = EncodeCSV([]*sidecar.Memory{m})
	if !strings.Contains(string(b), "19870600-4K8D2W5NB3XG4,,unknown,") {
		t.Fatalf("null recorded_at must be an empty field: %q", b)
	}
}

func writeSidecars(t *testing.T, r *dataroot.Root, mems []*sidecar.Memory) {
	t.Helper()
	for _, m := range mems {
		if err := dataroot.MkdirAllSynced(r.Abs(m.Dir())); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(r.Abs(m.OriginalFile), []byte("media bytes"), 0o640); err != nil {
			t.Fatal(err)
		}
		if err := sidecar.Write(r, m); err != nil {
			t.Fatal(err)
		}
	}
}

func TestIndexBasics(t *testing.T) {
	ctx := context.Background()
	r, err := dataroot.Init(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ix, err := Open(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	if v, _ := ix.Version(ctx); v != Latest() || v < 1 {
		t.Fatalf("user_version = %d, latest %d", v, Latest())
	}
	for _, m := range exampleMemories() {
		if err := ix.Upsert(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	dir, found, err := ix.LookupKey(ctx, "202612127Q2M9XHP4RT0M")
	if err != nil || !found || dir != "media/2026/12/01M9NB4PXRV8N2QK4R7T1W9XAB" {
		t.Fatalf("LookupKey = %q, %v, %v", dir, found, err)
	}
	if _, found, _ := ix.LookupKey(ctx, "20261212-7Q2M9XHP4RT0M"); found {
		t.Fatal("lookups use the 21-symbol key, not the canonical form")
	}
	m, found, err := ix.BySHA256(ctx, "a45c752bf627e429e5508fb6b4ddcaa7f8c8119457fdb1dde29f8233ecb18c7f")
	if err != nil || !found || m.ID != "01M9QATDR5B4C6D8E2F1G3H5J7" {
		t.Fatalf("BySHA256 = %v, %v, %v", m, found, err)
	}
	list, err := ix.List(ctx)
	if err != nil || len(list) != 2 || list[0].ID > list[1].ID {
		t.Fatalf("List = %v, %v", list, err)
	}

	// Reopening is idempotent; a newer database is refused.
	ix.Close()
	if ix, err = Open(ctx, r); err != nil {
		t.Fatal(err)
	}
	if _, err := ix.db.ExecContext(ctx, "PRAGMA user_version = 99"); err != nil {
		t.Fatal(err)
	}
	ix.Close()
	if _, err := Open(ctx, r); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("newer schema: err = %v", err)
	}
	if _, err := OpenReadOnly(ctx, r); !errors.Is(err, ErrNotMigrated) {
		t.Fatalf("read-only open of a newer schema: err = %v", err)
	}
}

func TestReadOnlyOpenSeesWrites(t *testing.T) {
	ctx := context.Background()
	r, _ := dataroot.Init(t.TempDir())
	if _, err := OpenReadOnly(ctx, r); err == nil {
		t.Fatal("read-only open of a missing database must fail (the viewer then falls back to the sidecars)")
	}
	if _, err := os.Stat(r.Abs(dataroot.DBFile)); err == nil {
		t.Fatal("a read-only open must not create the database")
	}
	rw, err := Open(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	defer rw.Close()
	ro, err := OpenReadOnly(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	defer ro.Close()
	if err := rw.Upsert(ctx, exampleMemories()[0]); err != nil {
		t.Fatal(err)
	}
	if _, found, err := ro.LookupKey(ctx, "202612127Q2M9XHP4RT0M"); err != nil || !found {
		t.Fatalf("read-only handle does not see a later write: %v %v", found, err)
	}
	if _, err := ro.db.ExecContext(ctx, "DELETE FROM memories"); err == nil {
		t.Fatal("read-only handle could write")
	}
}

// ROADMAP M1 acceptance: `qmember reindex` rebuilds the SQLite index from
// sidecars alone, and a removed memory stays removed (02-containers §2.10).
func TestReindexFromSidecarsAlone(t *testing.T) {
	ctx := context.Background()
	r, _ := dataroot.Init(t.TempDir())
	mems := exampleMemories()
	mems[1].LinkState = sidecar.LinkState{State: "removed", ChangedAt: "2026-12-13T11:00:00+01:00", NoticeText: "This memory was removed by the family."}
	writeSidecars(t, r, mems)

	// An interrupted ingest next to them is not indexed.
	if err := dataroot.MkdirAllSynced(r.Abs("media/2026/12/01M9QB0000000000000000000A")); err != nil {
		t.Fatal(err)
	}

	// No database at all, then reindex.
	for _, s := range []string{"", "-wal", "-shm"} {
		os.Remove(r.Abs(dataroot.DBFile) + s)
	}
	res, err := Reindex(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	if res.Memories != 2 || len(res.Problems) != 1 || res.Problems[0].Kind != sidecar.ProblemInterrupted {
		t.Fatalf("Reindex = %+v", res)
	}
	ix, err := Open(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	got, err := ix.List(ctx)
	ix.Close()
	if err != nil {
		t.Fatal(err)
	}
	want, _, _ := sidecar.Scan(r)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rebuilt index differs from the sidecars:\n%+v\n%+v", got, want)
	}
	if got[1].LinkState.State != "removed" || got[1].LinkState.NoticeText == "" {
		t.Fatalf("reindex lost the removal: %+v", got[1].LinkState)
	}
	csv, err := os.ReadFile(r.Abs(dataroot.IndexCSV))
	if err != nil || !strings.Contains(string(csv), ",audio,removed,") {
		t.Fatalf("INDEX.csv = %q, %v", csv, err)
	}

	// Reindex over a garbage database sets it aside and rebuilds.
	for _, s := range []string{"", "-wal", "-shm"} {
		os.Remove(r.Abs(dataroot.DBFile) + s)
	}
	if err := os.WriteFile(r.Abs(dataroot.DBFile), []byte("not a database, just junk bytes that fill a page"), 0o640); err != nil {
		t.Fatal(err)
	}
	if res, err = Reindex(ctx, r); err != nil || res.Memories != 2 {
		t.Fatalf("Reindex over junk = %+v, %v", res, err)
	}
	if _, err := os.Stat(r.Abs(dataroot.DBFile) + ".unreadable-1"); err != nil {
		t.Fatalf("junk database not set aside: %v", err)
	}

	// Duplicate slugs are refused loudly.
	dup := exampleMemories()[0]
	dup.ID = "01M9QB0000000000000000000A"
	dup.OriginalFile = "media/2026/12/01M9QB0000000000000000000A/original.mp4"
	writeSidecars(t, r, []*sidecar.Memory{dup})
	if _, err := Reindex(ctx, r); err == nil || !strings.Contains(err.Error(), "same slug") {
		t.Fatalf("duplicate slug: err = %v", err)
	}
}

// A database that can't be opened for a reason other than its own content
// (here: the path is a directory, so SQLite can't open it) is not set aside:
// reindex fails loudly and leaves it where it is, because setting it aside
// would lose the members and pairings for a problem that goes away. Only a
// newer schema or a corrupt file is set aside.
func TestReindexKeepsADatabaseItCannotOpen(t *testing.T) {
	ctx := context.Background()
	r, err := dataroot.Init(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	writeSidecars(t, r, exampleMemories())
	if err := os.Mkdir(r.Abs(dataroot.DBFile), 0o750); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(r.Abs(dataroot.DBFile), "keep")
	if err := os.WriteFile(marker, []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	res, err := Reindex(ctx, r)
	if err == nil || res.SetAside != "" || !strings.Contains(err.Error(), "left in place") {
		t.Fatalf("Reindex over an unopenable database = %+v, %v", res, err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("the database was moved: %v", err)
	}
	if m, _ := filepath.Glob(r.Abs(dataroot.DBFile) + ".unreadable-*"); len(m) != 0 {
		t.Fatalf("set aside: %v", m)
	}
	if Unusable(err) {
		t.Fatal("Unusable says yes to a database that only couldn't be opened")
	}
	if !Unusable(fmt.Errorf("wrapped: %w", ErrNewerSchema)) {
		t.Fatal("Unusable says no to a newer schema")
	}
}

func exampleGroup(id, s string) *sidecar.Group {
	return &sidecar.Group{Schema: sidecar.SchemaGroupV1, ID: id, Slug: s, Title: "Christmas 2026",
		CreatedAt: "2026-12-13T18:02:41+01:00", Owner: "anna",
		LinkState: sidecar.LinkState{State: "active", ChangedAt: "2026-12-13T18:02:41+01:00"}}
}

// Reindex rebuilds the group index from group.json alone, membership comes
// from the memories' groups, and memory and group slugs share one namespace.
func TestReindexGroups(t *testing.T) {
	ctx := context.Background()
	r, err := dataroot.Init(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	g := exampleGroup("01M9QBZ3K4D7N8P2R5S6T9V0WX", "20261213-2VB5DNH6AWH0D")
	if err := sidecar.WriteGroup(r, g); err != nil {
		t.Fatal(err)
	}
	mems := exampleMemories()
	mems[0].Groups = []string{g.ID}
	writeSidecars(t, r, mems)
	res, err := Reindex(ctx, r)
	if err != nil || res.Memories != 2 || res.Groups != 1 || len(res.Problems) != 0 {
		t.Fatalf("Reindex = %+v, %v", res, err)
	}
	ix, err := Open(ctx, r)
	if err != nil {
		t.Fatal(err)
	}
	defer ix.Close()
	gs, err := ix.Groups(ctx)
	if err != nil || len(gs) != 1 || gs[0].ID != g.ID || gs[0].Owner != "anna" {
		t.Fatalf("groups = %+v, %v", gs, err)
	}
	list, _ := ix.List(ctx)
	if !list[0].InGroup(g.ID) || list[1].InGroup(g.ID) {
		t.Fatal("membership not rebuilt from the memories")
	}
	if dir, found, err := ix.MemoryDir(ctx, mems[1].ID); !found || err != nil || dir != mems[1].Dir() {
		t.Fatalf("MemoryDir = %q %v %v", dir, found, err)
	}
	// A group's slug is taken for memories too.
	if taken, err := ix.SlugTaken(ctx, slug.Key(g.Slug)); !taken || err != nil {
		t.Fatalf("group slug not taken: %v", err)
	}
	if taken, _ := ix.SlugTaken(ctx, slug.Key(mems[0].Slug)); !taken {
		t.Fatal("memory slug not taken")
	}
	// Rebuild (memories only) keeps the groups.
	if err := ix.Rebuild(ctx, mems); err != nil {
		t.Fatal(err)
	}
	if gs, _ := ix.Groups(ctx); len(gs) != 1 {
		t.Fatal("Rebuild dropped the groups")
	}
	ix.Close()

	// A group carrying a memory's slug is refused.
	dup := exampleGroup("01M9QBZ3K4D7N8P2R5S6T9V0WY", mems[0].Slug)
	if err := sidecar.WriteGroup(r, dup); err != nil {
		t.Fatal(err)
	}
	if _, err := Reindex(ctx, r); err == nil || !strings.Contains(err.Error(), "same slug") {
		t.Fatalf("group with a memory's slug: %v", err)
	}
}

// Migration 0004 (ADR 0025) on a database of the version before it: the
// members, their phones and invites are not rebuildable, so they must come
// through untouched, and reindex must leave them and the sheets alone.
func TestMigrationTo0004KeepsMembersAndDevices(t *testing.T) {
	ctx := context.Background()
	r, err := dataroot.Init(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	ms, err := loadMigrations()
	if err != nil || len(ms) < 4 {
		t.Fatalf("migrations = %d, %v", len(ms), err)
	}
	db, err := sql.Open("sqlite", dsn(r.Abs(dataroot.DBFile)))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range ms[:3] {
		if _, err := db.Exec(m.sql); err != nil {
			t.Fatalf("%s: %v", m.name, err)
		}
	}
	for _, q := range []string{
		"PRAGMA user_version = 3",
		`INSERT INTO members (handle, display_name, role, created_at) VALUES ('anna', 'Anna', 'member', 5)`,
		`INSERT INTO devices (id, name, token_sha256, paired_at, member) VALUES ('01M9NAMB64H3M6P0R2S8T4V5W7', 'Pixel 8', 'ab', 6, 'anna')`,
		`INSERT INTO invites (id, token_sha256, member, created_at, expires_at) VALUES ('01M9NAMB64H3M6P0R2S8T4V5W8', 'cd', 'anna', 7, 8)`,
	} {
		if _, err := db.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	db.Close()

	check := func(when string) {
		t.Helper()
		ix, err := Open(ctx, r)
		if err != nil {
			t.Fatalf("%s: %v", when, err)
		}
		defer ix.Close()
		if v, _ := ix.Version(ctx); v != Latest() {
			t.Fatalf("%s: user_version = %d", when, v)
		}
		var member, device, invite string
		var paired int
		if err := ix.db.QueryRow(`SELECT m.display_name, d.name, d.paired_at, i.token_sha256 FROM members m
			JOIN devices d ON d.member = m.handle JOIN invites i ON i.member = m.handle WHERE m.handle = 'anna'`).Scan(&member, &device, &paired, &invite); err != nil ||
			member != "Anna" || device != "Pixel 8" || paired != 6 || invite != "cd" {
			t.Fatalf("%s: %q %q %d %q %v", when, member, device, paired, invite, err)
		}
	}
	check("migrated")
	ix, _ := Open(ctx, r)
	if _, err := ix.db.Exec(`INSERT INTO member_sheets VALUES ('anna', '{}', 9)`); err != nil {
		t.Fatal(err)
	}
	ix.Close()
	if _, err := Reindex(ctx, r); err != nil {
		t.Fatal(err)
	}
	check("reindexed")
	ix, _ = Open(ctx, r)
	defer ix.Close()
	var n int
	if ix.db.QueryRow("SELECT count(*) FROM member_sheets").Scan(&n); n != 1 {
		t.Fatal("reindex dropped a member's sheet")
	}
}
