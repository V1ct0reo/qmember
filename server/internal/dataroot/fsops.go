package dataroot

import (
	"os"
	"sync/atomic"
)

// The durable filesystem steps of ADR 0005 (write → fsync → rename → fsync
// the directory → sidecar last), and those of undoing an ingest that failed
// after its move into media/, all go through the helpers in this file, so
// a test can record their order with ObserveFS. Each helper reports its step
// only after the system call succeeded: a step that is skipped is missing
// from the record, and a test that checks the sequence fails.

// FS operation kinds reported to an observer.
const (
	OpWrite   = "write"   // WriteFileAtomic wrote all bytes of its temp file
	OpFsync   = "fsync"   // a file's data and metadata are durable
	OpSyncDir = "syncdir" // a directory's entries are durable
	OpRename  = "rename"  // Path was renamed to To
	OpMkdir   = "mkdir"   // a directory was created
	OpRemove  = "remove"  // a file or an empty directory was removed
)

// FSOp is one completed durable step. Paths are host paths, as passed to the
// system call.
type FSOp struct {
	Op   string
	Path string
	To   string // OpRename only
}

var fsObserver atomic.Pointer[func(FSOp)]

// ObserveFS makes fn see every durable step from now on, in the order they
// complete, until the returned function restores the previous observer. It
// exists for tests of the ADR 0005 ordering; fn must be safe for concurrent
// use.
func ObserveFS(fn func(FSOp)) (restore func()) {
	var p *func(FSOp)
	if fn != nil {
		p = &fn
	}
	prev := fsObserver.Swap(p)
	return func() { fsObserver.Store(prev) }
}

func observe(op FSOp) {
	if fn := fsObserver.Load(); fn != nil {
		(*fn)(op)
	}
}

// Fsync fsyncs an open file (fsync(2)), so that its data survives a power
// cut.
func Fsync(f *os.File) error {
	if err := f.Sync(); err != nil {
		return err
	}
	observe(FSOp{Op: OpFsync, Path: f.Name()})
	return nil
}

// Rename renames from to to (rename(2), atomic within one filesystem). The
// rename is durable only after SyncDir on the target's directory.
func Rename(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	observe(FSOp{Op: OpRename, Path: from, To: to})
	return nil
}

// Mkdir creates one directory with DirMode. It is durable only after
// SyncDir on its parent.
func Mkdir(dir string) error {
	if err := os.Mkdir(dir, DirMode); err != nil {
		return err
	}
	observe(FSOp{Op: OpMkdir, Path: dir})
	return nil
}

// Remove removes a file or an empty directory (remove(2)). The removal is
// durable only after SyncDir on its directory.
func Remove(p string) error {
	if err := os.Remove(p); err != nil {
		return err
	}
	observe(FSOp{Op: OpRemove, Path: p})
	return nil
}
