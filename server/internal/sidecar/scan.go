package sidecar

import (
	"errors"
	"fmt"
	"os"
	"path"
	"sort"
	"strings"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

// Problem is something a tree walk found that is not a readable memory.
type Problem struct {
	Dir  string // relative to the data root
	Kind string // ProblemInterrupted or ProblemUnreadable
	Err  error
}

// Problem kinds.
const (
	// ProblemInterrupted: a memory directory without memory.json, i.e. an
	// interrupted ingest (sidecar-schema §6 rule 6). Never served.
	ProblemInterrupted = "interrupted_ingest"
	// ProblemUnreadable: memory.json exists but can't be read or validated
	// (unknown schema, broken JSON, wrong directory). Never served.
	ProblemUnreadable = "unreadable_sidecar"
)

func (p Problem) String() string {
	if p.Err != nil {
		return fmt.Sprintf("%s: %s: %v", p.Kind, p.Dir, p.Err)
	}
	return fmt.Sprintf("%s: %s", p.Kind, p.Dir)
}

// Scan walks media/<YYYY>/<MM>/<ULID>/ and returns every readable memory,
// sorted by id, plus the problems it found. Unknown files and *.tmp files are
// ignored (sidecar-schema §6 rules 5 and 7).
func Scan(r *dataroot.Root) ([]*Memory, []Problem, error) {
	var mems []*Memory
	var problems []Problem
	years, err := readDirs(r, dataroot.MediaDir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	for _, y := range years {
		if !isDigits(y, 4) {
			continue
		}
		months, err := readDirs(r, path.Join(dataroot.MediaDir, y))
		if err != nil {
			return nil, nil, err
		}
		for _, mo := range months {
			if !isDigits(mo, 2) {
				continue
			}
			ids, err := readDirs(r, path.Join(dataroot.MediaDir, y, mo))
			if err != nil {
				return nil, nil, err
			}
			for _, id := range ids {
				if !ulid.Valid(id) {
					continue
				}
				dir := path.Join(dataroot.MediaDir, y, mo, id)
				m, err := Read(r, dir)
				switch {
				case errors.Is(err, os.ErrNotExist):
					problems = append(problems, Problem{Dir: dir, Kind: ProblemInterrupted})
				case err != nil:
					problems = append(problems, Problem{Dir: dir, Kind: ProblemUnreadable, Err: err})
				default:
					mems = append(mems, m)
				}
			}
		}
	}
	sort.Slice(mems, func(i, j int) bool { return mems[i].ID < mems[j].ID })
	return mems, problems, nil
}

func readDirs(r *dataroot.Root, rel string) ([]string, error) {
	entries, err := os.ReadDir(r.Abs(rel))
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() && !strings.HasSuffix(e.Name(), dataroot.TmpSuffix) {
			out = append(out, e.Name())
		}
	}
	return out, nil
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
