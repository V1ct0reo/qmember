package index

import (
	"errors"
	"fmt"
	"os"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
)

// moveAside renames an unusable database (and its -wal/-shm files) to
// db/qmember.db.unreadable-<n>, keeping it for inspection, so a fresh index
// can be built in its place.
func moveAside(r *dataroot.Root) error {
	base := r.Abs(dataroot.DBFile)
	for n := 1; n < 1000; n++ {
		target := fmt.Sprintf("%s.unreadable-%d", base, n)
		if _, err := os.Stat(target); err == nil {
			continue
		}
		for _, suffix := range []string{"", "-wal", "-shm"} {
			err := os.Rename(base+suffix, target+suffix)
			if err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		return dataroot.SyncDir(r.Abs(dataroot.DBDir))
	}
	return errors.New("index: too many unreadable databases set aside in db/")
}
