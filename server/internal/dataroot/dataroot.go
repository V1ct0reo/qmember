// Package dataroot knows the layout of the data root (sidecar-schema §6,
// ADR 0005, ADR 0022 §1): where things live, how to create the M1 entries,
// how to rewrite a file atomically, and how much space is left.
//
// The data root's location is the --data argument and nothing else. Every path
// stored inside it is relative to it, uses '/', and never starts with '/'.
package dataroot

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// Relative paths of the M1 entries (sidecar-schema §6).
const (
	ConfigDir   = "config"
	ConfigFile  = "config/config.toml"
	MediaDir    = "media"
	DerivedDir  = "derived"
	DBDir       = "db"
	DBFile      = "db/qmember.db"
	IncomingDir = "var/incoming"
	IndexCSV    = "INDEX.csv"
)

// Root is an opened data root.
type Root struct {
	dir string // absolute, cleaned; never written into the data root
}

// Open returns the data root at dir without creating anything. The directory
// must exist.
func Open(dir string) (*Root, error) {
	if dir == "" {
		return nil, errors.New("dataroot: no data root given (use --data <dir>)")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return nil, fmt.Errorf("dataroot: %w", err)
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("dataroot: %s is not a directory", dir)
	}
	return &Root{dir: abs}, nil
}

// Init opens the data root at dir, creating it and the M1 layout if missing:
// config/ (with a default config.toml), media/, db/, var/incoming/. Existing
// files are never touched.
func Init(dir string) (*Root, error) {
	if dir == "" {
		return nil, errors.New("dataroot: no data root given (use --data <dir>)")
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	if err := MkdirAllSynced(abs); err != nil {
		return nil, err
	}
	r := &Root{dir: abs}
	for _, d := range []string{ConfigDir, MediaDir, DBDir, IncomingDir} {
		if err := MkdirAllSynced(r.Abs(d)); err != nil {
			return nil, err
		}
	}
	if _, err := os.Stat(r.Abs(ConfigFile)); errors.Is(err, os.ErrNotExist) {
		if err := WriteFileAtomic(r.Abs(ConfigFile), []byte(DefaultConfigTOML)); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	return r, nil
}

// Dir returns the absolute path of the data root. It is for opening files only
// and must never be written into the data root.
func (r *Root) Dir() string { return r.dir }

// Abs turns a data-root-relative path into an absolute host path.
func (r *Root) Abs(rel string) string {
	return filepath.Join(r.dir, filepath.FromSlash(rel))
}

// Rel turns an absolute path inside the data root into the relative,
// '/'-separated form that may be stored.
func (r *Root) Rel(abs string) (string, error) {
	rel, err := filepath.Rel(r.dir, abs)
	if err != nil {
		return "", err
	}
	rel = filepath.ToSlash(rel)
	if err := CheckRel(rel); err != nil {
		return "", err
	}
	return rel, nil
}

// CheckRel verifies that p is a storable data-root-relative path: non-empty,
// '/'-separated, not absolute, no '.', '..' or empty segments.
func CheckRel(p string) error {
	if p == "" {
		return errors.New("dataroot: empty path")
	}
	if strings.HasPrefix(p, "/") || strings.Contains(p, `\`) || filepath.IsAbs(p) || (len(p) >= 2 && p[1] == ':') {
		return fmt.Errorf("dataroot: %q is not a relative path", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("dataroot: %q has an empty, '.' or '..' segment", p)
		}
	}
	if path.Clean(p) != p {
		return fmt.Errorf("dataroot: %q is not clean", p)
	}
	return nil
}

// MemoryDir returns the relative directory of a memory: media/<YYYY>/<MM>/<ULID>,
// where YYYY/MM is the UTC year and month of the ULID's timestamp (its ingest
// month), never recorded_at (sidecar-schema §6 rule 4).
func MemoryDir(id string, ulidTime time.Time) string {
	u := ulidTime.UTC()
	return fmt.Sprintf("%s/%04d/%02d/%s", MediaDir, u.Year(), int(u.Month()), id)
}
