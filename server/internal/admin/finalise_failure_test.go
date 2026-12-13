package admin

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/ingest"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/testmedia"
	"github.com/V1ct0reo/qmember/server/internal/verify"
)

// verified runs `qmember verify` on the test's data root.
func (e *env) verified() *verify.Report {
	e.t.Helper()
	rep, err := verify.Run(e.s.opts.Root)
	if err != nil {
		e.t.Fatal(err)
	}
	return rep
}

// sameMemoryAfter checks what a client does after a finalise whose answer
// it may not have seen: the same request gets 200 with the memory, and so
// does a fresh upload of the same bytes; one memory, listed, verify clean
// (ADR 0008: retry-happy clients cannot create duplicate memories).
func (e *env) sameMemoryAfter(token, id string, data []byte, want string) {
	e.t.Helper()
	if rec := e.finalise(token, id, sum(data)); rec.Code != 200 || memoryOf(e.t, rec).ID != want {
		e.t.Fatalf("retry = %d %s, want 200 with %s", rec.Code, rec.Body, want)
	}
	fresh := e.upload(token, data, clipMeta(data))
	if rec := e.finalise(token, fresh, sum(data)); rec.Code != 200 || memoryOf(e.t, rec).ID != want {
		e.t.Fatalf("fresh upload of the same bytes = %d %s, want 200 with %s", rec.Code, rec.Body, want)
	}
	if _, ml := e.list(token); ml.Count != 1 || ml.Memories[0].ID != want || len(e.memoryDirs()) != 1 {
		e.t.Fatalf("%d memories listed, directories %v", ml.Count, e.memoryDirs())
	}
	if rep := e.verified(); !rep.OK() || rep.Memories != 1 {
		e.t.Fatalf("verify: %d memories, problems %v", rep.Memories, rep.Problems)
	}
}

// api.md §3.4: a client that times out or loses its connection sends the
// same finalise again, which is safe. So the server finishes an ingest it
// has started whatever the client does, and the memory it creates is in
// the list (§3.5) at once. The cancel comes where net/http would cancel
// the request: while the upload is hashed (before the type gate), and
// right after the move into media/.
func TestFinaliseClientGoesAway(t *testing.T) {
	testmedia.Require(t)
	data := readClip(t, testmedia.Video(t, t.TempDir(), "clip.mp4"))
	for _, at := range []string{dataroot.OpFsync, dataroot.OpRename} {
		t.Run(at, func(t *testing.T) {
			e := newEnv(t, testConfig())
			token, _ := e.device("A")
			id := e.upload(token, data, clipMeta(data))
			upload := e.s.uploads.Path(id)

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			restore := dataroot.ObserveFS(func(op dataroot.FSOp) {
				if op.Op == at && op.Path == upload {
					cancel()
				}
			})
			defer restore()
			b := fmt.Sprintf(`{"upload_id":%q,"sha256":%q}`, id, sum(data))
			req := tusReq("POST", "/api/v1/memories", token, strings.NewReader(b), "Tus-Resumable", "", "Content-Type", "application/json")
			rec := e.serve(req.WithContext(ctx))
			restore()
			if ctx.Err() == nil {
				t.Fatal("the request was never cancelled: the test checks nothing")
			}
			if rec.Code != 201 {
				t.Fatalf("finalise whose client left = %d %s", rec.Code, rec.Body)
			}
			created := memoryOf(t, rec)
			if _, ml := e.list(token); ml.Count != 1 || ml.Memories[0].ID != created.ID {
				t.Fatalf("the new memory is not listed: %d memories", ml.Count)
			}
			e.sameMemoryAfter(token, id, data, created.ID)
		})
	}
}

// When the index can't be written, the memory exists (its sidecar does) but
// the list can't show it. Finalise doesn't call that a 201: it answers 500,
// and the retry finds the memory in the sidecars, repairs the index and
// gets 200.
func TestFinaliseIndexFailure(t *testing.T) {
	testmedia.Require(t)
	e := newEnv(t, testConfig())
	token, _ := e.device("A")
	data := readClip(t, testmedia.Video(t, t.TempDir(), "clip.mp4"))
	id := e.upload(token, data, clipMeta(data))
	ctx := context.Background()
	if _, err := e.ix.DB().ExecContext(ctx, `CREATE TRIGGER test_index_fails BEFORE INSERT ON memories
		BEGIN SELECT RAISE(ABORT, 'injected index failure'); END`); err != nil {
		t.Fatal(err)
	}
	rec := e.finalise(token, id, sum(data))
	if code, _ := errCode(t, rec); rec.Code != 500 || code != "internal" {
		t.Fatalf("finalise with a failing index = %d %s", rec.Code, rec.Body)
	}
	dirs := e.memoryDirs()
	if len(dirs) != 1 {
		t.Fatalf("memory directories: %v", dirs)
	}
	rel, _ := e.s.opts.Root.Rel(dirs[0])
	m, err := sidecar.Read(e.s.opts.Root, rel)
	if err != nil {
		t.Fatalf("the memory's sidecar: %v", err)
	}
	if _, ml := e.list(token); ml.Count != 0 {
		t.Fatalf("listed %d memories without an index row", ml.Count)
	}
	if !strings.Contains(e.logs.String(), "the index was not updated") {
		t.Fatal("the failure was not logged")
	}

	if _, err := e.ix.DB().ExecContext(ctx, "DROP TRIGGER test_index_fails"); err != nil {
		t.Fatal(err)
	}
	e.sameMemoryAfter(token, id, data, m.ID)
}

// api.md §3.4: after a 507 or 500 the upload is kept and the client
// retries it. That holds when the ingest fails after it moved the bytes
// into media/: they go back, HEAD still answers, and the retry gets 201.
func TestFinaliseKeepsTheUploadOnFailure(t *testing.T) {
	testmedia.Require(t)
	data := readClip(t, testmedia.Video(t, t.TempDir(), "clip.mp4"))
	for _, c := range []struct {
		step       string
		err        error
		code       int
		errorCode  string
		logMessage string
	}{
		{ingest.StepWriteSidecar, fmt.Errorf("write: %w", syscall.ENOSPC), 507, "insufficient_storage", "the disk is full; the upload is kept"},
		{ingest.StepSyncSidecar, fmt.Errorf("fsync: %w", syscall.EIO), 500, "internal", "finalise failed; the upload is kept"},
	} {
		t.Run(c.step, func(t *testing.T) {
			e := newEnv(t, testConfig())
			token, _ := e.device("A")
			id := e.upload(token, data, clipMeta(data))
			e.s.ingest.SetFailpoint(func(step string) error {
				if step == c.step {
					return c.err
				}
				return nil
			})
			rec := e.finalise(token, id, sum(data))
			if code, _ := errCode(t, rec); rec.Code != c.code || code != c.errorCode {
				t.Fatalf("finalise = %d %s", rec.Code, rec.Body)
			}
			if !strings.Contains(e.logs.String(), c.logMessage) {
				t.Fatalf("log: %s", e.logs)
			}
			// Kept, as the answer says: HEAD has every byte, nothing is in
			// media/, verify is clean.
			if rec := e.head(token, id); rec.Code != 200 || rec.Header().Get("Upload-Offset") != fmt.Sprint(len(data)) {
				t.Fatalf("HEAD after the failure = %d, offset %q", rec.Code, rec.Header().Get("Upload-Offset"))
			}
			if got := readClip(t, e.s.uploads.Path(id)); sum(got) != sum(data) {
				t.Fatal("the upload's bytes changed")
			}
			if len(e.memoryDirs()) != 0 {
				t.Fatalf("memory directories left: %v", e.memoryDirs())
			}
			if rep := e.verified(); !rep.OK() {
				t.Fatalf("verify: %v", rep.Problems)
			}

			e.s.ingest.SetFailpoint(nil)
			rec = e.finalise(token, id, sum(data))
			if rec.Code != 201 {
				t.Fatalf("retry = %d %s", rec.Code, rec.Body)
			}
			e.sameMemoryAfter(token, id, data, memoryOf(t, rec).ID)
		})
	}
}

// When the bytes can't be put back either, finalise doesn't claim the
// upload is kept: its .info goes too, so HEAD and the retry answer 404 and
// the client starts a fresh upload (api.md §5), which ingests normally.
func TestFinaliseUploadLost(t *testing.T) {
	testmedia.Require(t)
	e := newEnv(t, testConfig())
	token, _ := e.device("A")
	data := readClip(t, testmedia.Video(t, t.TempDir(), "clip.mp4"))
	id := e.upload(token, data, clipMeta(data))
	e.s.ingest.SetFailpoint(func(step string) error {
		if step != ingest.StepSyncSidecar {
			return nil
		}
		// The way back is blocked: a directory where the bytes were.
		if err := os.Mkdir(e.s.uploads.Path(id), dataroot.DirMode); err != nil {
			t.Fatal(err)
		}
		return fmt.Errorf("fsync: %w", syscall.EIO)
	})
	rec := e.finalise(token, id, sum(data))
	if code, _ := errCode(t, rec); rec.Code != 500 || code != "internal" {
		t.Fatalf("finalise = %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(e.logs.String(), "the upload is lost") || strings.Contains(e.logs.String(), "the upload is kept") {
		t.Fatalf("log: %s", e.logs)
	}
	if e.uploadExists(id) {
		t.Fatal("the .info of an upload whose bytes are gone was kept")
	}
	if rec := e.head(token, id); rec.Code != 404 {
		t.Fatalf("HEAD = %d", rec.Code)
	}
	if rec := e.finalise(token, id, sum(data)); rec.Code != 404 {
		t.Fatalf("retry = %d %s", rec.Code, rec.Body)
	}
	// The bytes are in media/ without a sidecar: verify reports it, and it
	// is not a memory.
	dirs := e.memoryDirs()
	if len(dirs) != 1 {
		t.Fatalf("memory directories: %v", dirs)
	}
	if _, err := os.Stat(filepath.Join(dirs[0], sidecar.FileName)); !os.IsNotExist(err) {
		t.Fatalf("memory.json: %v", err)
	}
	if rep := e.verified(); len(rep.Problems) != 1 || rep.Problems[0].Category != verify.NoSidecar {
		t.Fatalf("verify: %v", rep.Problems)
	}

	e.s.ingest.SetFailpoint(nil)
	fresh := e.upload(token, data, clipMeta(data))
	if rec := e.finalise(token, fresh, sum(data)); rec.Code != 201 {
		t.Fatalf("fresh upload = %d %s", rec.Code, rec.Body)
	}
	if _, ml := e.list(token); ml.Count != 1 {
		t.Fatalf("%d memories listed", ml.Count)
	}
}
