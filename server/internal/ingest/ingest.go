// Package ingest turns a complete file in var/incoming/ into a memory: hash
// check, ffprobe type gate, slug minting and the fsync-ordered write of
// ADR 0005 (write → fsync → rename into media/ → fsync dir → sidecar last).
// tus finalise (api.md §3.4) and `qmember import` both call it.
package ingest

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/index"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

// HashMismatchError: the received bytes don't hash to the declared SHA-256
// (api.md 422 hash_mismatch).
type HashMismatchError struct {
	Declared, Received string
}

func (e *HashMismatchError) Error() string {
	return fmt.Sprintf("sha256 mismatch: declared %s, received %s", e.Declared, e.Received)
}

// ErrInvalidRequest wraps request validation failures.
var ErrInvalidRequest = errors.New("invalid ingest request")

// ErrUploadConsumed: the ingest failed after it had moved the file into
// media/, and putting it back failed too. The file is no longer at
// Request.Path: it is in its memory directory without a sidecar, which
// `qmember verify` reports as no_sidecar. Only this error means that; after
// any other error the file is where it was.
var ErrUploadConsumed = errors.New("the file was moved into media/ and could not be put back")

// Request describes one complete file to ingest.
type Request struct {
	// Path is the complete file, inside var/incoming/ of the same data root
	// (one filesystem, so the move into media/ is an atomic rename).
	Path string
	// DeclaredSHA256 is the client's hash (lowercase hex). Empty: not checked.
	DeclaredSHA256 string
	// RecordedAt is when the memory happened, in the client's offset. Nil
	// exactly when Precision is "unknown".
	RecordedAt *time.Time
	// Precision is recorded_at_precision; "" means "exact".
	Precision string
	// OriginalFilename is the client's file name (metadata only).
	OriginalFilename string
	Title            string
	Note             string
	// UploadedBy is the uploader's member handle (ADR 0023 §3). Empty means
	// the owner, as for `qmember import`.
	UploadedBy string
	// Groups are the albums the memory starts in (api.md §3.4). The caller
	// has checked that the uploader may put it there.
	Groups []string
}

// Result is the memory a request ended in.
type Result struct {
	Memory *sidecar.Memory
	// Created is false when a memory with the same SHA-256 already existed
	// (the idempotent 200 of api.md §3.4).
	Created bool
	// Warnings are non-fatal problems after the sidecar was written (index or
	// INDEX.csv not updated; `qmember reindex` repairs both).
	Warnings []string
	// IndexErr is set when the memory was created but its index row could
	// not be written. Until the row exists the memory list and the viewer
	// don't show it; Existing for its SHA-256 (a retry) writes the row, and
	// so does `qmember reindex`.
	IndexErr error
}

// Ingester ingests files into one data root.
type Ingester struct {
	Root   *dataroot.Root
	Index  *index.Index // read-write
	Prober Prober
	// Now and Rand may be replaced in tests.
	Now  func() time.Time
	Rand io.Reader
	Log  *slog.Logger

	// failpoint, when set, is called at the named steps (tests only; see
	// SetFailpoint).
	failpoint func(step string) error

	locks keyedMutex
}

// Steps at which a failpoint runs, in order. At the crash points
// (StepBeforeRename, StepAfterRename, StepAfterSidecar) a failpoint error
// stops the ingest at once, without any cleanup, as a crash would. At
// StepWriteSidecar and StepSyncSidecar it stands for an I/O error of the
// sidecar write and is handled like a real one.
const (
	StepBeforeRename = "before-rename" // incoming file fsync'd, not yet moved
	StepAfterRename  = "after-rename"  // original durable in media/, no sidecar yet
	// StepWriteSidecar: writing memory.json fails before it is in place
	// (e.g. ENOSPC).
	StepWriteSidecar = "write-sidecar"
	// StepSyncSidecar: memory.json is in place, but the fsync of its
	// directory fails, so the write as a whole failed.
	StepSyncSidecar   = "sync-sidecar"
	StepAfterSidecar  = "after-sidecar" // sidecar durable, index not yet updated
	maxSlugCollisions = 8
)

// SetFailpoint makes fn run at each step of every ingest (see the Step
// constants). It exists for tests, including those of the packages that
// call the ingester, and must not be called while an ingest runs.
func (in *Ingester) SetFailpoint(fn func(step string) error) { in.failpoint = fn }

func (in *Ingester) now() time.Time {
	if in.Now != nil {
		return in.Now()
	}
	return time.Now()
}

func (in *Ingester) fail(step string) error {
	if in.failpoint != nil {
		return in.failpoint(step)
	}
	return nil
}

func (in *Ingester) log() *slog.Logger {
	if in.Log != nil {
		return in.Log
	}
	return slog.Default()
}

// Existing returns the memory with this SHA-256, if any (the idempotency
// check of api.md §3.4 step 2). The index answers first. When it has no
// such row the sidecars answer, because they are the archive and the index
// is only their cache (ADR 0005): a memory whose index write failed, or
// whose ingest stopped between its sidecar and the index, still exists, and
// a retry must get it rather than ingest the same bytes again (ADR 0008).
// Such a memory's row is written on the way.
func (in *Ingester) Existing(ctx context.Context, sha string) (*sidecar.Memory, bool, error) {
	sha = strings.ToLower(sha)
	if m, ok, err := in.Index.BySHA256(ctx, sha); err != nil || ok {
		return m, ok, err
	}
	mems, _, err := sidecar.Scan(in.Root)
	if err != nil {
		return nil, false, fmt.Errorf("looking for the sha256 in the sidecars: %w", err)
	}
	for _, m := range mems { // oldest first, as BySHA256
		if m.SHA256 != sha {
			continue
		}
		if err := in.Index.Upsert(context.WithoutCancel(ctx), m); err != nil {
			in.log().Warn("ingest: a memory is missing from the index and could not be added (run qmember reindex)", "id", m.ID, "err", err)
		} else {
			in.log().Warn("ingest: added a memory that was missing from the index", "id", m.ID)
		}
		return m, true, nil
	}
	return nil, false, nil
}

// Lock serialises work on one SHA-256 (concurrent finalises of one hash,
// api.md §3.4). The returned func unlocks.
func (in *Ingester) Lock(sha string) func() { return in.locks.lock(strings.ToLower(sha)) }

func validate(req *Request) error {
	if req.Precision == "" {
		req.Precision = slug.PrecisionExact
	}
	if !slug.KnownPrecision(req.Precision) {
		return fmt.Errorf("%w: unknown recorded_at_precision %q", ErrInvalidRequest, req.Precision)
	}
	if (req.Precision == slug.PrecisionUnknown) != (req.RecordedAt == nil) {
		return fmt.Errorf("%w: recorded_at must be absent exactly when the precision is unknown", ErrInvalidRequest)
	}
	if req.DeclaredSHA256 != "" {
		req.DeclaredSHA256 = strings.ToLower(req.DeclaredSHA256)
		if len(req.DeclaredSHA256) != 64 {
			return fmt.Errorf("%w: sha256 must be 64 hex characters", ErrInvalidRequest)
		}
		if _, err := hex.DecodeString(req.DeclaredSHA256); err != nil {
			return fmt.Errorf("%w: sha256 must be 64 hex characters", ErrInvalidRequest)
		}
	}
	req.OriginalFilename = CleanFilename(req.OriginalFilename)
	if req.UploadedBy == "" {
		req.UploadedBy = sidecar.UploadedByOwner
	}
	return nil
}

// CleanFilename keeps the last path segment of a client file name and
// truncates it to 255 bytes on a UTF-8 boundary (api.md §3.3).
func CleanFilename(name string) string {
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return -1
		}
		return r
	}, name)
	for len(name) > 255 {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name
}

// HashFile returns the SHA-256 of the file at path and fsyncs it.
func HashFile(path string) (sum string, size int64, err error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	size, err = io.Copy(h, f)
	if err != nil {
		return "", 0, err
	}
	if err := dataroot.Fsync(f); err != nil {
		return "", 0, fmt.Errorf("fsync incoming file: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), size, nil
}

// Ingest turns req.Path into a memory. On success the file has been moved
// into media/. It never deletes req.Path: on a *HashMismatchError or
// *UnsupportedError the caller deletes the upload; on other errors the file
// is still at req.Path and the caller keeps it so the request can be
// retried (api.md §3.4), except after ErrUploadConsumed.
//
// Order (the order is the contract): validate; idempotency by SHA-256;
// hash check; type gate; then the durable write of ADR 0005. All of it runs
// under Lock of the SHA-256.
func (in *Ingester) Ingest(ctx context.Context, req Request) (Result, error) {
	if err := validate(&req); err != nil {
		return Result{}, err
	}
	if req.DeclaredSHA256 != "" {
		defer in.Lock(req.DeclaredSHA256)()
		return in.ingestHeld(ctx, req)
	}
	sum, size, err := HashFile(req.Path)
	if err != nil {
		return Result{}, err
	}
	defer in.Lock(sum)()
	if m, ok, err := in.Existing(ctx, sum); err != nil {
		return Result{}, err
	} else if ok {
		return Result{Memory: m}, nil
	}
	return in.store(ctx, req, sum, size)
}

// IngestLocked is Ingest for a caller that already holds
// Lock(req.DeclaredSHA256), as finalise does from its idempotency check
// through the move into media/ (api.md §3.4: finalises of one SHA-256 are
// serialised). The lock is not reentrant, so such a caller must not call
// Ingest. DeclaredSHA256 is required.
func (in *Ingester) IngestLocked(ctx context.Context, req Request) (Result, error) {
	if err := validate(&req); err != nil {
		return Result{}, err
	}
	if req.DeclaredSHA256 == "" {
		return Result{}, fmt.Errorf("%w: IngestLocked needs the declared sha256", ErrInvalidRequest)
	}
	return in.ingestHeld(ctx, req)
}

// ingestHeld runs a validated request with a declared SHA-256 whose lock the
// caller holds: idempotency, hash check, then store.
func (in *Ingester) ingestHeld(ctx context.Context, req Request) (Result, error) {
	if m, ok, err := in.Existing(ctx, req.DeclaredSHA256); err != nil {
		return Result{}, err
	} else if ok {
		return Result{Memory: m}, nil
	}
	sum, size, err := HashFile(req.Path)
	if err != nil {
		return Result{}, err
	}
	if sum != req.DeclaredSHA256 {
		return Result{}, &HashMismatchError{Declared: req.DeclaredSHA256, Received: sum}
	}
	return in.store(ctx, req, sum, size)
}

// store runs the type gate on a hashed file and writes the memory in the
// order of ADR 0005. The caller holds the lock of sum and has checked that
// no memory with it exists.
func (in *Ingester) store(ctx context.Context, req Request, sum string, size int64) (Result, error) {
	probe, err := in.Prober.Probe(ctx, req.Path)
	if err != nil {
		return Result{}, err
	}

	now := in.now()
	id, err := ulid.New(now, in.Rand)
	if err != nil {
		return Result{}, err
	}
	ulidTime, err := ulid.Time(id)
	if err != nil {
		return Result{}, err
	}
	dir := dataroot.MemoryDir(id, ulidTime)
	s, err := in.mintUnique(ctx, req.RecordedAt, req.Precision)
	if err != nil {
		return Result{}, err
	}

	ingestedAt := sidecar.FormatTime(now.Truncate(time.Second))
	m := &sidecar.Memory{
		Schema:              sidecar.SchemaMemoryV1,
		ID:                  id,
		Slug:                s,
		SHA256:              sum,
		OriginalFile:        path.Join(dir, "original."+probe.Ext),
		OriginalFilename:    req.OriginalFilename,
		Kind:                probe.Kind,
		ContentType:         probe.ContentType,
		ProbedContainer:     probe.ProbedContainer,
		SizeBytes:           size,
		DurationSeconds:     probe.DurationSeconds,
		Title:               req.Title,
		Note:                req.Note,
		RecordedAtPrecision: req.Precision,
		IngestedAt:          ingestedAt,
		UploadedBy:          req.UploadedBy,
		Groups:              append([]string{}, req.Groups...),
		LinkState:           sidecar.LinkState{State: sidecar.StateActive, ChangedAt: ingestedAt},
	}
	if req.RecordedAt != nil {
		ra := sidecar.FormatTime(*req.RecordedAt)
		m.RecordedAt = &ra
	}
	if err := m.Validate(); err != nil {
		return Result{}, err
	}

	// ADR 0005: write temp → fsync(temp) [HashFile did] → rename(2) into
	// media/… → fsync(parent dir) → write sidecar → fsync(sidecar) → fsync(dir).
	if err := in.fail(StepBeforeRename); err != nil {
		return Result{}, err // a simulated crash
	}
	// From here on the caller going away changes nothing: once the file has
	// moved, only finishing (or undoing) the ingest leaves a state that a
	// retry handles (api.md §3.4).
	ctx = context.WithoutCancel(ctx)
	if err := dataroot.MkdirAllSynced(in.Root.Abs(path.Dir(dir))); err != nil {
		return Result{}, err
	}
	if err := dataroot.Mkdir(in.Root.Abs(dir)); err != nil {
		return Result{}, fmt.Errorf("creating memory directory: %w", err)
	}
	// Until the sidecar is durable, a failure undoes everything: the file
	// goes back to req.Path, so the upload is kept for a retry (api.md §3.4:
	// 507 and 500), and the memory directory goes.
	moved := false
	undo := func(err error) (Result, error) { return Result{}, in.undo(req.Path, m, moved, err) }
	if err := dataroot.SyncDir(in.Root.Abs(path.Dir(dir))); err != nil {
		return undo(err)
	}
	if err := dataroot.Rename(req.Path, in.Root.Abs(m.OriginalFile)); err != nil {
		return undo(fmt.Errorf("moving the upload into media/: %w", err))
	}
	moved = true
	if err := dataroot.SyncDir(in.Root.Abs(dir)); err != nil {
		return undo(err)
	}
	_ = dataroot.SyncDir(path.Dir(req.Path)) // the source entry is gone; best effort
	if err := in.fail(StepAfterRename); err != nil {
		return Result{}, err // a simulated crash: nothing is undone
	}
	if err := in.writeSidecar(m); err != nil {
		return undo(fmt.Errorf("writing the sidecar: %w", err))
	}
	if err := in.fail(StepAfterSidecar); err != nil {
		return Result{}, err // a simulated crash
	}

	// The memory exists now. Index and INDEX.csv are caches of it.
	res := Result{Memory: m, Created: true}
	if err := in.Index.Upsert(ctx, m); err != nil {
		res.IndexErr = err
		res.Warnings = append(res.Warnings, "index not updated (run qmember reindex): "+err.Error())
	}
	if err := index.WriteCSV(in.Root); err != nil {
		res.Warnings = append(res.Warnings, "INDEX.csv not rewritten: "+err.Error())
	}
	for _, w := range res.Warnings {
		in.log().Warn("ingest", "id", m.ID, "warning", w)
	}
	return res, nil
}

// writeSidecar writes m's sidecar, with the failpoints that stand for its
// I/O errors.
func (in *Ingester) writeSidecar(m *sidecar.Memory) error {
	if err := in.fail(StepWriteSidecar); err != nil {
		return err
	}
	if err := sidecar.Write(in.Root, m); err != nil {
		return err
	}
	return in.fail(StepSyncSidecar)
}

// undo reverses an ingest that failed after it created m's directory and
// before the sidecar was durable, and returns cause. If moved, the file is
// in media/ and goes back to incoming. Every step keeps ADR 0005's
// invariant, also across a crash during the undo: a memory.json that may
// have reached the directory is removed, and that removal made durable,
// before the original leaves. When the file can't be put back, the error
// also wraps ErrUploadConsumed.
func (in *Ingester) undo(incoming string, m *sidecar.Memory, moved bool, cause error) error {
	dir := in.Root.Abs(m.Dir())
	if moved {
		if err := in.putBack(incoming, m); err != nil {
			in.log().Error("ingest: a failed ingest could not be undone; the file is in media/ without a sidecar",
				"dir", m.Dir(), "err", cause, "undo_err", err)
			return fmt.Errorf("%w: %w (undoing: %v)", ErrUploadConsumed, cause, err)
		}
	}
	if err := dataroot.Remove(dir); err != nil {
		in.log().Warn("ingest: removing the directory of a failed ingest failed", "dir", m.Dir(), "err", err)
	} else {
		_ = dataroot.SyncDir(filepath.Dir(dir))
	}
	return cause
}

// putBack moves the original of a failed ingest back to incoming.
func (in *Ingester) putBack(incoming string, m *sidecar.Memory) error {
	dir := in.Root.Abs(m.Dir())
	err := dataroot.Remove(filepath.Join(dir, sidecar.FileName))
	switch {
	case err == nil:
		// memory.json was there: its removal must be durable before the
		// original leaves.
		if err := dataroot.SyncDir(dir); err != nil {
			return err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	// A leftover memory.json.tmp is ignored by every reader
	// (sidecar-schema §6 rule 5): removing it is tidying, and a failure to
	// sync that (a full disk) doesn't keep the upload from going back.
	if dataroot.Remove(filepath.Join(dir, sidecar.FileName+dataroot.TmpSuffix)) == nil {
		_ = dataroot.SyncDir(dir)
	}
	if err := dataroot.Rename(in.Root.Abs(m.OriginalFile), incoming); err != nil {
		return err
	}
	// The file is back. Its entry in incoming is best effort: should a crash
	// lose it, the file is in its memory directory without a sidecar.
	_ = dataroot.SyncDir(filepath.Dir(incoming))
	return nil
}

// mintUnique mints a slug not used by any indexed memory.
func (in *Ingester) mintUnique(ctx context.Context, recordedAt *time.Time, precision string) (string, error) {
	for i := 0; i < maxSlugCollisions; i++ {
		s, err := slug.Mint(recordedAt, precision, in.Rand)
		if err != nil {
			return "", fmt.Errorf("%w: %v", ErrInvalidRequest, err)
		}
		taken, err := in.Index.SlugTaken(ctx, slug.Key(s))
		if err != nil {
			return "", err
		}
		if !taken {
			return s, nil
		}
	}
	return "", errors.New("ingest: could not mint an unused slug (is the random source broken?)")
}

// keyedMutex serialises work per key.
type keyedMutex struct {
	mu sync.Mutex
	m  map[string]*keyedEntry
}

type keyedEntry struct {
	mu   sync.Mutex
	refs int
}

func (k *keyedMutex) lock(key string) func() {
	k.mu.Lock()
	if k.m == nil {
		k.m = map[string]*keyedEntry{}
	}
	e := k.m[key]
	if e == nil {
		e = &keyedEntry{}
		k.m[key] = e
	}
	e.refs++
	k.mu.Unlock()
	e.mu.Lock()
	return func() {
		e.mu.Unlock()
		k.mu.Lock()
		e.refs--
		if e.refs == 0 {
			delete(k.m, key)
		}
		k.mu.Unlock()
	}
}
