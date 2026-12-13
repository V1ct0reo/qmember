package index

import (
	"errors"
	"fmt"
	"os"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
)

// Unusable reports whether err from Open means the database itself can't be
// used by this binary: it was written by a newer qmember (ErrNewerSchema), or
// SQLite reports it as corrupt (SQLITE_CORRUPT) or as not a database at all
// (SQLITE_NOTADB). Only then may it be set aside and rebuilt. Every other
// error (busy, locked, read-only, permission, I/O, a full disk) is about the
// circumstances, not the file, and must not cost the auth tables.
func Unusable(err error) bool {
	if errors.Is(err, ErrNewerSchema) {
		return true
	}
	var se *sqlite.Error
	if errors.As(err, &se) {
		switch se.Code() & 0xff { // the primary result code
		case sqlite3.SQLITE_CORRUPT, sqlite3.SQLITE_NOTADB:
			return true
		}
	}
	return false
}

// moveAside renames an unusable database (and its -wal/-shm files) to
// db/qmember.db.unreadable-<n>, keeping it for inspection, so a fresh index
// can be built in its place. It returns the new relative path.
func moveAside(r *dataroot.Root) (string, error) {
	base := r.Abs(dataroot.DBFile)
	for n := 1; n < 1000; n++ {
		rel := fmt.Sprintf("%s.unreadable-%d", dataroot.DBFile, n)
		target := r.Abs(rel)
		if _, err := os.Stat(target); err == nil {
			continue
		}
		for _, suffix := range []string{"", "-wal", "-shm"} {
			err := os.Rename(base+suffix, target+suffix)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return "", err
			}
		}
		return rel, dataroot.SyncDir(r.Abs(dataroot.DBDir))
	}
	return "", errors.New("index: too many unreadable databases set aside in db/")
}
