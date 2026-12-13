package uploads

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/tus/tusd/v2/pkg/filestore"
	"github.com/tus/tusd/v2/pkg/handler"
	"github.com/tus/tusd/v2/pkg/memorylocker"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
)

// DefaultExpiry: an upload that isn't finalised is deleted this long after
// its last activity (api.md §3.3).
const DefaultExpiry = 7 * 24 * time.Hour

// ErrNotFound: no such upload, or it expired. Callers answer an upload of
// another device the same way.
var ErrNotFound = errors.New("uploads: no such upload")

// Store is var/incoming/ of one data root, as tusd's file store sees it:
// <id> holds the bytes received so far, <id>.info tusd's JSON (the declared
// length and the metadata). tusd writes the host path of <id> into the
// .info file, which sidecar-schema §6 rule 1 allows for var/incoming/ only.
//
// The data root is one filesystem (rule 2), so finalise moves <id> into
// media/ with rename(2).
type Store struct {
	dir    string // absolute var/incoming
	fs     filestore.FileStore
	locker *memorylocker.MemoryLocker

	// Expiry is how long an upload may sit without activity. Default
	// DefaultExpiry.
	Expiry time.Duration
	// Now is the clock. Default time.Now.
	Now func() time.Time
	Log *slog.Logger
}

// New opens the upload area of root, creating var/incoming/ if needed.
func New(root *dataroot.Root) (*Store, error) {
	dir := root.Abs(dataroot.IncomingDir)
	if err := dataroot.MkdirAllSynced(dir); err != nil {
		return nil, err
	}
	fstore := filestore.New(dir)
	fstore.DirModePerm = dataroot.DirMode
	fstore.FileModePerm = dataroot.FileMode
	return &Store{dir: dir, fs: fstore, locker: memorylocker.New(), Expiry: DefaultExpiry, Now: time.Now}, nil
}

func (s *Store) log() *slog.Logger {
	if s.Log != nil {
		return s.Log
	}
	return slog.Default()
}

// Composer is the tusd store composer: the core protocol, termination and
// in-process locks. Nothing else: no concatenation, no deferred length, no
// download (api.md §3.3).
func (s *Store) Composer() *handler.StoreComposer {
	c := handler.NewStoreComposer()
	c.UseCore(s.fs)
	c.UseTerminater(s.fs)
	s.locker.UseIn(c)
	return c
}

// idRe is the form of the IDs tusd's file store mints: 16 random bytes in
// lowercase hex. Nothing else names an upload, so no ID can reach outside
// var/incoming/.
var idRe = regexp.MustCompile(`^[0-9a-f]{32}$`)

// ValidID reports whether id has the form of an upload ID.
func ValidID(id string) bool { return idRe.MatchString(id) }

// Upload is one upload as finalise and the ownership check see it.
type Upload struct {
	ID string
	// Device is the ID of the device that created it.
	Device string
	Size   int64
	// Offset is how many bytes have arrived.
	Offset int64
	// Meta is the metadata declared at creation; MetaErr is set instead
	// when the stored metadata no longer validates.
	Meta         Metadata
	MetaErr      *MetadataError
	LastActivity time.Time
}

// Complete reports whether all declared bytes have arrived.
func (u *Upload) Complete() bool { return u.Offset == u.Size }

// Path returns the absolute path of the upload's bytes.
func (s *Store) Path(id string) string { return filepath.Join(s.dir, id) }

func (s *Store) infoPath(id string) string { return s.Path(id) + ".info" }

func (s *Store) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Store) expired(last time.Time) bool { return s.now().Sub(last) > s.Expiry }

// lastActivity is the latest modification of the upload's files: creation
// writes both, every PATCH appends to the bytes.
func (s *Store) lastActivity(id string) (time.Time, bool) {
	var last time.Time
	found := false
	for _, p := range []string{s.Path(id), s.infoPath(id)} {
		if fi, err := os.Stat(p); err == nil {
			found = true
			if fi.ModTime().After(last) {
				last = fi.ModTime()
			}
		}
	}
	return last, found
}

// Get returns the upload with this ID. A malformed ID, an unknown upload
// and an expired one are all ErrNotFound; an expired upload is deleted on
// the way (api.md §3.3: after expiry HEAD, PATCH and finalise answer 404,
// whether or not the sweep has run yet).
func (s *Store) Get(ctx context.Context, id string) (*Upload, error) {
	if !ValidID(id) {
		return nil, ErrNotFound
	}
	last, found := s.lastActivity(id)
	if !found {
		return nil, ErrNotFound
	}
	if s.expired(last) {
		if err := s.Delete(id); err != nil {
			s.log().Warn("removing an expired upload failed", "upload", id, "err", err)
		}
		return nil, ErrNotFound
	}
	up, err := s.fs.GetUpload(ctx, id)
	if errors.Is(err, handler.ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	info, err := up.GetInfo(ctx)
	if err != nil {
		return nil, err
	}
	// The bytes must be where this data root keeps them. An .info file that
	// names another place (a data root copied while uploads were open) is
	// not an upload of this store.
	if info.ID != id || info.Storage[filestore.StorageKeyPath] != s.Path(id) || info.SizeIsDeferred {
		return nil, ErrNotFound
	}
	u := &Upload{
		ID:           id,
		Device:       info.MetaData[keyDevice],
		Size:         info.Size,
		Offset:       info.Offset,
		LastActivity: last,
	}
	u.Meta, u.MetaErr = FromMap(info.MetaData)
	return u, nil
}

// Delete removes an upload's files. Missing files are not an error.
func (s *Store) Delete(id string) error {
	if !ValidID(id) {
		return ErrNotFound
	}
	var errs []error
	for _, p := range []string{s.Path(id), s.infoPath(id)} {
		if err := os.Remove(p); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Lock takes tusd's lock of the upload, so no HEAD, PATCH or DELETE runs on
// it until the returned function is called. Whoever holds it is asked to
// let go (a running PATCH stops and keeps its bytes); ctx bounds the wait.
func (s *Store) Lock(ctx context.Context, id string) (unlock func(), err error) {
	l, err := s.locker.NewLock(id)
	if err != nil {
		return nil, err
	}
	if err := l.Lock(ctx, func() {}); err != nil {
		return nil, err
	}
	return func() { l.Unlock() }, nil
}

// Sweep deletes every upload whose last activity is older than the
// expiry, complete or not (api.md §3.3), and returns how many it deleted.
// It looks only at names of the form tusd's file store writes (<id> and
// <id>.info) and leaves anything else in var/incoming/ alone.
func (s *Store) Sweep(ctx context.Context) (int, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return 0, err
	}
	ids := map[string]bool{}
	for _, e := range entries {
		id := strings.TrimSuffix(e.Name(), ".info")
		if e.Type().IsRegular() && ValidID(id) {
			ids[id] = true
		}
	}
	removed := 0
	var errs []error
	for id := range ids {
		last, found := s.lastActivity(id)
		if !found || !s.expired(last) {
			continue
		}
		lctx, cancel := context.WithTimeout(ctx, time.Second)
		unlock, err := s.Lock(lctx, id)
		cancel()
		if err != nil {
			continue // in use right now; the next sweep sees it again
		}
		// Activity may have happened while we waited for the lock.
		if last, found := s.lastActivity(id); found && s.expired(last) {
			if err := s.Delete(id); err != nil {
				errs = append(errs, fmt.Errorf("upload %s: %w", id, err))
			} else {
				removed++
			}
		}
		unlock()
	}
	return removed, errors.Join(errs...)
}
