// Package verify is the archive scrub behind `qmember verify` (ADR 0005,
// sidecar-schema §6): it hashes every original against its sidecar and
// reports what isn't a sound memory. It only reads: it opens files for
// reading, never fsyncs, and never opens the SQLite index (a read-only
// open would still create its -wal and -shm files).
package verify

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

// Problem categories. Each makes verify fail.
const (
	// HashMismatch is the loud category of ADR 0005: a sidecar whose
	// original is zero-length, has another size, or hashes to another
	// SHA-256. It is the signature of a broken ingest ordering and of
	// dying hardware.
	HashMismatch = "hash_mismatch"
	// MissingOriginal: a sidecar without its original (a printed code
	// that has no bytes).
	MissingOriginal = "missing_original"
	// NoSidecar: a memory directory without memory.json, i.e. media
	// without a sidecar, an interrupted ingest (sidecar-schema §6 rule 6).
	NoSidecar = "no_sidecar"
	// UnreadableSidecar: memory.json that can't be read or validated.
	UnreadableSidecar = "unreadable_sidecar"
	// AbsolutePath: an absolute path stored in the data root, which must
	// hold relative paths only (sidecar-schema §6 rule 1, ADR 0022 §1).
	AbsolutePath = "absolute_path"
	// DuplicateSlug: two sidecars carry the same slug.
	DuplicateSlug = "duplicate_slug"
	// DuplicateSHA256: two sidecars carry the same SHA-256, i.e. the same
	// bytes became two memories, which finalise's idempotency (ADR 0008)
	// exists to prevent.
	DuplicateSHA256 = "duplicate_sha256"
	// UnreadableLabel and UnreadablePrint: a file of the print ledger
	// (labels/, sidecar-schema §3) that can't be read or validated, a label
	// that a print names and that is gone, or a print without its page. The
	// ledger is the only record of which codes
	// exist on paper.
	UnreadableLabel = "unreadable_label"
	UnreadablePrint = "unreadable_print"
)

// Note categories: listed, but not failures.
const (
	// UnknownFile: a file or directory readers ignore (sidecar-schema §6
	// rule 7), including a leftover *.tmp of an interrupted rewrite.
	UnknownFile = "unknown_file"
	// MissingPoster: the sidecar says the still pictures exist, but one is
	// missing. The server makes them again at its next start.
	MissingPoster = "missing_poster"
	// InterruptedPrint: a directory of the ledger without its file, or a
	// label whose print was never finished. The person never got the answer
	// that the print was recorded.
	InterruptedPrint = "interrupted_print"
)

// Finding is one problem or note. Path is relative to the data root.
type Finding struct {
	Category string
	Path     string
	Detail   string
}

// Loud reports whether the finding is in the loud category.
func (f Finding) Loud() bool { return f.Category == HashMismatch }

func (f Finding) String() string {
	if f.Detail == "" {
		return f.Category + " " + f.Path
	}
	return f.Category + " " + f.Path + ": " + f.Detail
}

// Report is the result of a run.
type Report struct {
	// Memories is the number of readable sidecars; Hashed of them had an
	// original that was read in full, HashedBytes long in total.
	Memories    int
	Hashed      int
	HashedBytes int64
	Problems    []Finding
	Notes       []Finding
}

// OK reports whether verify found no problem.
func (r *Report) OK() bool { return len(r.Problems) == 0 }

// Loud returns the problems in the loud category.
func (r *Report) Loud() []Finding {
	var out []Finding
	for _, f := range r.Problems {
		if f.Loud() {
			out = append(out, f)
		}
	}
	return out
}

type run struct {
	root   *dataroot.Root
	rep    *Report
	slugs  map[string]string // slug key → directory
	shas   map[string]string // sha256 → directory
	rootAb []byte            // the data root's absolute path, as bytes
}

// problem records a problem. The detail never names the host: error texts
// that hold the data root's location get it removed.
func (v *run) problem(cat, p, format string, a ...any) {
	detail := strings.ReplaceAll(fmt.Sprintf(format, a...), v.root.Dir()+string(filepath.Separator), "")
	v.rep.Problems = append(v.rep.Problems, Finding{Category: cat, Path: p, Detail: detail})
}

func (v *run) note(cat, p, detail string) {
	v.rep.Notes = append(v.rep.Notes, Finding{Category: cat, Path: p, Detail: detail})
}

// Run verifies the data root. An error means the walk itself failed (e.g.
// media/ unreadable); problems in the archive are in the report.
func Run(root *dataroot.Root) (*Report, error) {
	v := &run{root: root, rep: &Report{}, slugs: map[string]string{}, shas: map[string]string{}, rootAb: []byte(root.Dir())}
	if err := v.media(); err != nil {
		return nil, err
	}
	if err := v.ledger(); err != nil {
		return nil, err
	}
	v.rootFiles()
	return v.rep, nil
}

// entries lists a directory of the data root, sorted by name.
func (v *run) entries(rel string) ([]fs.DirEntry, error) {
	es, err := os.ReadDir(v.root.Abs(rel))
	if err != nil {
		return nil, err
	}
	sort.Slice(es, func(i, j int) bool { return es[i].Name() < es[j].Name() })
	return es, nil
}

func isDigits(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < n; i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// media walks media/<YYYY>/<MM>/<ULID>/.
func (v *run) media() error {
	years, err := v.entries(dataroot.MediaDir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, y := range years {
		yp := path.Join(dataroot.MediaDir, y.Name())
		if !y.IsDir() || !isDigits(y.Name(), 4) {
			v.note(UnknownFile, yp, "not a year directory")
			continue
		}
		months, err := v.entries(yp)
		if err != nil {
			return err
		}
		for _, mo := range months {
			mp := path.Join(yp, mo.Name())
			if !mo.IsDir() || !isDigits(mo.Name(), 2) {
				v.note(UnknownFile, mp, "not a month directory")
				continue
			}
			ids, err := v.entries(mp)
			if err != nil {
				return err
			}
			for _, id := range ids {
				ip := path.Join(mp, id.Name())
				if !id.IsDir() || !ulid.Valid(id.Name()) {
					v.note(UnknownFile, ip, "not a memory directory")
					continue
				}
				if err := v.memory(ip); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

// isAbsLike reports whether a stored path is absolute on any system.
func isAbsLike(p string) bool {
	return strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) || filepath.IsAbs(p) ||
		(len(p) >= 2 && p[1] == ':')
}

// memory checks one memory directory.
func (v *run) memory(dir string) error {
	es, err := v.entries(dir)
	if err != nil {
		return err
	}
	hasSidecar := false
	var originals []string
	for _, e := range es {
		switch {
		case e.Name() == sidecar.FileName && e.Type().IsRegular():
			hasSidecar = true
		case strings.HasPrefix(e.Name(), "original.") && !strings.HasSuffix(e.Name(), dataroot.TmpSuffix) && e.Type().IsRegular():
			originals = append(originals, e.Name())
		}
	}
	if !hasSidecar {
		detail := "an interrupted ingest: media without a sidecar"
		if len(originals) == 0 {
			detail = "an interrupted ingest: no memory.json and no original"
		} else {
			detail += " (" + strings.Join(originals, ", ") + ")"
		}
		v.problem(NoSidecar, dir, "%s", detail)
		v.unknown(dir, es, "")
		return nil
	}

	scPath := path.Join(dir, sidecar.FileName)
	b, err := os.ReadFile(v.root.Abs(scPath))
	if err != nil {
		v.problem(UnreadableSidecar, scPath, "%v", err)
		v.unknown(dir, es, "")
		return nil
	}
	if v.absolutePaths(scPath, b) {
		v.unknown(dir, es, "")
		return nil
	}
	m, err := sidecar.Read(v.root, dir)
	if err != nil {
		v.problem(UnreadableSidecar, scPath, "%v", err)
		v.unknown(dir, es, "")
		return nil
	}
	v.rep.Memories++
	v.unknown(dir, es, path.Base(m.OriginalFile))
	if other, dup := v.slugs[slug.Key(m.Slug)]; dup {
		v.problem(DuplicateSlug, dir, "the same slug as %s", other)
	} else {
		v.slugs[slug.Key(m.Slug)] = dir
	}
	if other, dup := v.shas[m.SHA256]; dup {
		v.problem(DuplicateSHA256, dir, "the same SHA-256 as %s: the same bytes are two memories", other)
	} else {
		v.shas[m.SHA256] = dir
	}
	v.original(m)
	if m.HasPoster() {
		for _, name := range []string{sidecar.PosterFile, sidecar.ThumbFile} {
			p := path.Join(m.DerivedDir(), name)
			if fi, err := os.Stat(v.root.Abs(p)); err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
				v.note(MissingPoster, p, "the sidecar says it exists; the server makes it again at its next start")
			}
		}
	}
	return nil
}

// ledger checks the print ledger: every label.json and print.json can be
// read and holds no host path, every print has its page and all of its
// labels. print.json is written last, so what lacks one was interrupted,
// and what a print.json names must be there.
func (v *run) ledger() error {
	hostPath := func(p string) {
		if b, err := os.ReadFile(v.root.Abs(p)); err == nil && len(v.rootAb) > 1 && bytes.Contains(b, v.rootAb) {
			v.problem(AbsolutePath, p, "holds the data root's location on this host")
		}
	}
	labels, problems, err := sidecar.ScanLabels(v.root)
	if err != nil {
		return err
	}
	known := map[string]bool{} // labels that are there, or reported already
	empty := map[string]bool{} // label directories without a label.json
	for _, p := range problems {
		id := path.Base(p.Dir)
		if p.Kind == sidecar.ProblemInterrupted {
			empty[id] = true
			continue
		}
		known[id] = true
		v.problem(UnreadableLabel, path.Join(p.Dir, sidecar.LabelFileName), "%v", p.Err)
	}
	for _, l := range labels {
		known[l.ID] = true
		hostPath(path.Join(l.Dir(), sidecar.LabelFileName))
	}
	prints, problems, err := sidecar.ScanPrints(v.root)
	if err != nil {
		return err
	}
	batches := map[string]bool{} // prints that are there, or reported already
	for _, p := range problems {
		batches[path.Base(p.Dir)] = true
		if p.Kind == sidecar.ProblemInterrupted {
			v.note(InterruptedPrint, p.Dir, "no "+sidecar.PrintFileName+": recording a print was interrupted")
			continue
		}
		v.problem(UnreadablePrint, path.Join(p.Dir, sidecar.PrintFileName), "%v", p.Err)
	}
	for _, p := range prints {
		batches[p.ID] = true
		for _, it := range p.Items {
			if !known[it.LabelID] {
				delete(empty, it.LabelID)
				v.problem(UnreadableLabel, path.Join(sidecar.LabelsDir, it.LabelID, sidecar.LabelFileName), "missing, but print %s names it", p.ID)
			}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(empty)) {
		v.note(InterruptedPrint, path.Join(sidecar.LabelsDir, id), "no "+sidecar.LabelFileName+": recording a print was interrupted")
	}
	for _, l := range labels {
		if !batches[l.PrintBatch] {
			v.note(InterruptedPrint, l.Dir(), "its print "+l.PrintBatch+" was never finished")
		}
	}
	for _, p := range prints {
		hostPath(path.Join(p.Dir(), sidecar.PrintFileName))
		sheet := path.Join(p.Dir(), sidecar.SheetFileName)
		if fi, err := os.Stat(v.root.Abs(sheet)); err != nil || !fi.Mode().IsRegular() || fi.Size() == 0 {
			v.problem(UnreadablePrint, sheet, "the page of this print is missing")
			continue
		}
		hostPath(sheet)
	}
	return nil
}

// absolutePaths reports (and records) absolute paths in a sidecar: in its
// path fields, or the data root's own location anywhere in it.
func (v *run) absolutePaths(scPath string, b []byte) bool {
	var raw struct {
		OriginalFile string `json:"original_file"`
		Derivative   *struct {
			File string `json:"file"`
		} `json:"derivative"`
	}
	found := false
	if json.Unmarshal(b, &raw) == nil {
		if isAbsLike(raw.OriginalFile) {
			v.problem(AbsolutePath, scPath, "original_file is an absolute path")
			found = true
		}
		if raw.Derivative != nil && isAbsLike(raw.Derivative.File) {
			v.problem(AbsolutePath, scPath, "derivative.file is an absolute path")
			found = true
		}
	}
	if !found && len(v.rootAb) > 1 && bytes.Contains(b, v.rootAb) {
		v.problem(AbsolutePath, scPath, "holds the data root's location on this host")
		found = true
	}
	return found
}

// unknown notes the entries of a memory directory that readers ignore.
// keep is the sidecar's original; with no readable sidecar every original.*
// is expected.
func (v *run) unknown(dir string, es []fs.DirEntry, keep string) {
	for _, e := range es {
		n := e.Name()
		switch {
		case n == sidecar.FileName && e.Type().IsRegular():
		case keep != "" && n == keep && e.Type().IsRegular():
		case keep == "" && strings.HasPrefix(n, "original.") && !strings.HasSuffix(n, dataroot.TmpSuffix) && e.Type().IsRegular():
		case strings.HasSuffix(n, dataroot.TmpSuffix):
			v.note(UnknownFile, path.Join(dir, n), "left over from an interrupted rewrite")
		default:
			v.note(UnknownFile, path.Join(dir, n), "not part of a memory")
		}
	}
}

// original hashes a memory's original against its sidecar.
func (v *run) original(m *sidecar.Memory) {
	f, err := os.Open(v.root.Abs(m.OriginalFile))
	if errors.Is(err, fs.ErrNotExist) {
		v.problem(MissingOriginal, m.OriginalFile, "the sidecar names it, the file is missing")
		return
	}
	if err != nil {
		v.problem(MissingOriginal, m.OriginalFile, "cannot be opened: %v", err)
		return
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		v.problem(MissingOriginal, m.OriginalFile, "not a regular file")
		return
	}
	if fi.Size() == 0 {
		v.problem(HashMismatch, m.OriginalFile, "zero-length, the sidecar says %d bytes", m.SizeBytes)
		return
	}
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		v.problem(HashMismatch, m.OriginalFile, "unreadable after %d bytes: %v", n, err)
		return
	}
	v.rep.Hashed++
	v.rep.HashedBytes += n
	got := hex.EncodeToString(h.Sum(nil))
	switch {
	case n != m.SizeBytes:
		v.problem(HashMismatch, m.OriginalFile, "%d bytes, the sidecar says %d", n, m.SizeBytes)
	case got != m.SHA256:
		v.problem(HashMismatch, m.OriginalFile, "SHA-256 %s, the sidecar says %s", got, m.SHA256)
	}
}

// rootFiles checks the files at the root that hold paths or could leak the
// host's: INDEX.csv (original_file column), config.toml and the database
// file, for the data root's own location.
func (v *run) rootFiles() {
	for _, rel := range []string{dataroot.IndexCSV, dataroot.ConfigFile, dataroot.DBFile} {
		b, err := os.ReadFile(v.root.Abs(rel))
		if err != nil {
			continue // absent files are fine; reindex or the server writes them
		}
		if len(v.rootAb) > 1 && bytes.Contains(b, v.rootAb) {
			v.problem(AbsolutePath, rel, "holds the data root's location on this host")
			continue
		}
		if rel != dataroot.IndexCSV {
			continue
		}
		rows, err := csv.NewReader(bytes.NewReader(b)).ReadAll()
		if err != nil || len(rows) == 0 {
			continue
		}
		col := -1
		for i, h := range rows[0] {
			if h == "original_file" {
				col = i
			}
		}
		for _, row := range rows[1:] {
			if col >= 0 && col < len(row) && isAbsLike(row[col]) {
				v.problem(AbsolutePath, rel, "an original_file is an absolute path")
				break
			}
		}
	}
}
