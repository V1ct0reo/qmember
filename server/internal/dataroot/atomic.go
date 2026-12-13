package dataroot

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// TmpSuffix marks a file being rewritten. Readers, reindex and verify ignore
// files with this suffix (sidecar-schema §6 rule 5).
const TmpSuffix = ".tmp"

// File and directory modes for everything qmember writes into the data root.
// The data root holds capability slugs, so it is not world-readable.
const (
	DirMode  os.FileMode = 0o750
	FileMode os.FileMode = 0o640
)

// SyncDir fsyncs a directory so that entries created, renamed or removed in it
// are durable.
func SyncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	err = d.Sync()
	if cerr := d.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return fmt.Errorf("fsync dir %s: %w", filepath.Base(dir), err)
	}
	observe(FSOp{Op: OpSyncDir, Path: dir})
	return nil
}

// SyncFile fsyncs a file by path.
func SyncFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	err = Fsync(f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// WriteFileAtomic writes data to path through <path>.tmp: write, fsync,
// rename over path, fsync the directory (sidecar-schema §6 rule 5). A reader
// sees either the old or the new file, never a mix, and after it returns the
// new file survives a power cut.
func WriteFileAtomic(path string, data []byte) (err error) {
	if strings.HasSuffix(path, TmpSuffix) {
		return errors.New("dataroot: refusing to write a file named *.tmp atomically")
	}
	dir := filepath.Dir(path)
	tmp := path + TmpSuffix
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, FileMode)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(tmp)
		}
	}()
	if _, err = f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	observe(FSOp{Op: OpWrite, Path: tmp})
	if err = Fsync(f); err != nil {
		_ = f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	if err = Rename(tmp, path); err != nil {
		return err
	}
	return SyncDir(dir)
}

// MkdirAllSynced creates dir and any missing parents, fsyncing each parent
// whose entries changed, so the new directories survive a power cut.
func MkdirAllSynced(dir string) error {
	dir = filepath.Clean(dir)
	if fi, err := os.Stat(dir); err == nil {
		if !fi.IsDir() {
			return fmt.Errorf("dataroot: %s exists and is not a directory", filepath.Base(dir))
		}
		return nil
	}
	parent := filepath.Dir(dir)
	if parent != dir {
		if err := MkdirAllSynced(parent); err != nil {
			return err
		}
	}
	if err := Mkdir(dir); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	return SyncDir(parent)
}
