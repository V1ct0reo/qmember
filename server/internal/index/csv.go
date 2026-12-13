package index

import (
	"bytes"
	"context"
	"encoding/csv"
	"fmt"
	"sort"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
)

// CSVColumns are INDEX.csv's columns, in order. New columns are only ever
// appended (sidecar-schema §7).
var CSVColumns = []string{"slug", "recorded_at", "recorded_at_precision", "title", "kind", "link_state", "original_file", "sha256", "id"}

// EncodeCSV renders INDEX.csv: RFC 4180, CRLF, UTF-8 without BOM, a header row,
// one row per memory (removed ones included), sorted by slug.
func EncodeCSV(mems []*sidecar.Memory) ([]byte, error) {
	sorted := append([]*sidecar.Memory(nil), mems...)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].Slug != sorted[j].Slug {
			return sorted[i].Slug < sorted[j].Slug
		}
		return sorted[i].ID < sorted[j].ID
	})
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.UseCRLF = true
	if err := w.Write(CSVColumns); err != nil {
		return nil, err
	}
	for _, m := range sorted {
		recordedAt := ""
		if m.RecordedAt != nil {
			recordedAt = *m.RecordedAt
		}
		if err := w.Write([]string{m.Slug, recordedAt, m.RecordedAtPrecision, m.Title, m.Kind,
			m.LinkState.State, m.OriginalFile, m.SHA256, m.ID}); err != nil {
			return nil, err
		}
	}
	w.Flush()
	return buf.Bytes(), w.Error()
}

// WriteCSV rewrites INDEX.csv atomically from the sidecars on disk. INDEX.csv
// is derived from the sidecars and never read back as truth.
func WriteCSV(r *dataroot.Root) error {
	mems, _, err := sidecar.Scan(r)
	if err != nil {
		return err
	}
	b, err := EncodeCSV(mems)
	if err != nil {
		return err
	}
	return dataroot.WriteFileAtomic(r.Abs(dataroot.IndexCSV), b)
}

// ReindexResult reports what a rebuild found.
type ReindexResult struct {
	Memories int
	Problems []sidecar.Problem
	// Groups is the number of group sidecars indexed.
	Groups int
	// SetAside is the relative path the old database was moved to when it
	// could not be opened, else "". The auth tables (admin password, paired
	// devices) went with it: they are not rebuildable from the sidecars.
	SetAside string
}

// Reindex rebuilds the memories table, the group index and INDEX.csv from
// the sidecars alone (ADR 0005): memory.json files, group.json files, and
// album membership from each memory's groups. It rewrites only those
// tables: the auth tables in the
// same file (admin password, sessions, pairing code, members, invites,
// devices) are kept.
//
// Only a database written by a newer qmember, or one SQLite reports as
// corrupt or not a database, is moved aside as db/qmember.db.unreadable-<n>
// and rebuilt; its auth tables stay in the set-aside file
// (ReindexResult.SetAside). Any other failure to open it (a locked file, a
// permission, a full disk, a transient I/O error) is returned as it is, and
// the database stays where it was: setting it aside would cost every
// member and pairing for a problem that goes away.
func Reindex(ctx context.Context, r *dataroot.Root) (ReindexResult, error) {
	var res ReindexResult
	mems, problems, err := sidecar.Scan(r)
	if err != nil {
		return res, err
	}
	groups, gproblems, err := sidecar.ScanGroups(r)
	if err != nil {
		return res, err
	}
	res.Problems = append(problems, gproblems...)
	ix, err := Open(ctx, r)
	if err != nil {
		if !Unusable(err) {
			return res, fmt.Errorf("%w (the database was left in place; fix the cause and run reindex again)", err)
		}
		aside, err := moveAside(r)
		if err != nil {
			return res, err
		}
		res.SetAside = aside
		if ix, err = Open(ctx, r); err != nil {
			return res, err
		}
	}
	defer ix.Close()
	if err := ix.RebuildAll(ctx, mems, groups); err != nil {
		return res, err
	}
	res.Memories, res.Groups = len(mems), len(groups)
	b, err := EncodeCSV(mems)
	if err != nil {
		return res, err
	}
	return res, dataroot.WriteFileAtomic(r.Abs(dataroot.IndexCSV), b)
}
