package ingest

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/testmedia"
)

// Once the file has moved into media/, the caller going away (a finalise
// whose client dropped the connection) must not stop the ingest short of
// its index row: the idempotency check of a retry starts there.
func TestCancelAfterRename(t *testing.T) {
	testmedia.Require(t)
	in := newIngester(t)
	req, sha := incomingClip(t, in, "upload-1")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	restore := dataroot.ObserveFS(func(op dataroot.FSOp) {
		if op.Op == dataroot.OpRename && op.Path == req {
			cancel() // where net/http cancels a request whose client left
		}
	})
	defer restore()
	res, err := in.Ingest(ctx, Request{Path: req, DeclaredSHA256: sha, Precision: "unknown"})
	restore()
	if err != nil || !res.Created || res.IndexErr != nil || len(res.Warnings) != 0 {
		t.Fatalf("ingest after the cancel: %+v %v", res, err)
	}
	if ctx.Err() == nil {
		t.Fatal("the context was never cancelled: the test checks nothing")
	}
	if m, ok, err := in.Index.BySHA256(context.Background(), sha); err != nil || !ok || m.ID != res.Memory.ID {
		t.Fatalf("index row: %v %v", ok, err)
	}
}

// ADR 0008: retries cannot create duplicate memories, also when the index
// lacks a memory (its write failed, or a crash came between the sidecar
// and the index). The idempotency check then finds it in the sidecars and
// writes its row.
func TestExistingFallsBackToSidecars(t *testing.T) {
	testmedia.Require(t)
	ctx := context.Background()
	in := newIngester(t)
	src := testmedia.Video(t, t.TempDir(), "clip.mp4")
	first, err := in.ImportFile(ctx, src, ImportOptions{Precision: "unknown"})
	if err != nil || !first.Created {
		t.Fatalf("import: %+v %v", first, err)
	}
	if _, err := in.Index.DB().ExecContext(ctx, "DELETE FROM memories"); err != nil {
		t.Fatal(err)
	}

	m, ok, err := in.Existing(ctx, strings.ToUpper(first.Memory.SHA256))
	if err != nil || !ok || m.ID != first.Memory.ID {
		t.Fatalf("Existing = %v %v, want memory %s from its sidecar", ok, err, first.Memory.ID)
	}
	if list, _ := in.Index.List(ctx); len(list) != 1 || list[0].ID != first.Memory.ID {
		t.Fatalf("the index was not repaired: %d rows", len(list))
	}

	// And the whole path: a second import of the same bytes, the index
	// emptied again, is the same memory.
	if _, err := in.Index.DB().ExecContext(ctx, "DELETE FROM memories"); err != nil {
		t.Fatal(err)
	}
	again, err := in.ImportFile(ctx, src, ImportOptions{Precision: "unknown"})
	if err != nil || again.Created || again.Memory.ID != first.Memory.ID {
		t.Fatalf("second import: %+v %v", again, err)
	}
	if dirs, _ := filepath.Glob(in.Root.Abs("media/*/*/*")); len(dirs) != 1 {
		t.Fatalf("memory directories: %v", dirs)
	}
	incomingEmpty(t, in.Root)

	// Bytes the archive doesn't have are still unknown.
	if _, ok, err := in.Existing(ctx, strings.Repeat("0", 64)); err != nil || ok {
		t.Fatalf("unknown sha256: %v %v", ok, err)
	}
}
