package ingest

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/testmedia"
)

// incomingClip writes a test clip into var/incoming/ as an upload's bytes
// and returns its path and SHA-256.
func incomingClip(t *testing.T, in *Ingester, name string) (string, string) {
	t.Helper()
	clip, err := os.ReadFile(testmedia.Video(t, t.TempDir(), "clip.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	p := in.Root.Abs(dataroot.IncomingDir + "/" + name)
	if err := os.WriteFile(p, clip, dataroot.FileMode); err != nil {
		t.Fatal(err)
	}
	sum, _, err := HashFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return p, sum
}

// api.md §3.4: after a 507 or 500 the upload is kept and the client retries
// it. So an ingest that fails after moving the file into media/ puts it
// back, and leaves no memory directory: no media without a sidecar for
// verify to report, and no memory.json without its original.
func TestUndoAfterRename(t *testing.T) {
	testmedia.Require(t)
	for _, c := range []struct {
		step string
		err  error
	}{
		// The disk fills up while the sidecar is written.
		{StepWriteSidecar, fmt.Errorf("write memory.json.tmp: %w", syscall.ENOSPC)},
		// memory.json is in place, but the fsync of its directory fails.
		{StepSyncSidecar, fmt.Errorf("fsync dir: %w", syscall.EIO)},
	} {
		t.Run(c.step, func(t *testing.T) {
			ctx := context.Background()
			in := newIngester(t)
			req, sha := incomingClip(t, in, "upload-1")
			sawSidecar := false
			in.SetFailpoint(func(step string) error {
				if step != c.step {
					return nil
				}
				_, err := os.Stat(filepath.Join(memoryDir(t, in), sidecar.FileName))
				sawSidecar = err == nil
				return c.err
			})
			_, err := in.Ingest(ctx, Request{Path: req, DeclaredSHA256: sha, Precision: "unknown"})
			if !errors.Is(err, c.err) || errors.Is(err, ErrUploadConsumed) {
				t.Fatalf("err = %v, want the injected error alone", err)
			}
			if sawSidecar != (c.step == StepSyncSidecar) {
				t.Fatalf("memory.json in place at %s: %v", c.step, sawSidecar)
			}

			// The upload is where it was, byte for byte; nothing is in media/.
			if got, _, err := HashFile(req); err != nil || got != sha {
				t.Fatalf("the upload was not put back: %v", err)
			}
			if dirs, _ := filepath.Glob(in.Root.Abs("media/*/*/*")); len(dirs) != 0 {
				t.Fatalf("memory directories left: %v", dirs)
			}
			mems, problems, err := sidecar.Scan(in.Root)
			if err != nil || len(mems) != 0 || len(problems) != 0 {
				t.Fatalf("scan: %d memories, problems %v, %v", len(mems), problems, err)
			}
			if list, _ := in.Index.List(ctx); len(list) != 0 {
				t.Fatal("the index knows a memory whose ingest failed")
			}

			// The retry of the same upload ingests it.
			in.SetFailpoint(nil)
			res, err := in.Ingest(ctx, Request{Path: req, DeclaredSHA256: sha, Precision: "unknown"})
			if err != nil || !res.Created {
				t.Fatalf("retry: %+v %v", res, err)
			}
			sidecarImpliesMedia(t, in.Root)
		})
	}
}

// memoryDir is the one memory directory of a data root.
func memoryDir(t *testing.T, in *Ingester) string {
	t.Helper()
	dirs, _ := filepath.Glob(in.Root.Abs("media/*/*/*"))
	if len(dirs) != 1 {
		t.Fatalf("memory directories: %v", dirs)
	}
	return dirs[0]
}

// When the file can't be put back either, the error says so
// (ErrUploadConsumed), and what is left still keeps ADR 0005's invariant:
// the original in its directory, no memory.json.
func TestUndoFails(t *testing.T) {
	testmedia.Require(t)
	if os.Geteuid() == 0 {
		t.Skip("root ignores the directory permission this test relies on")
	}
	ctx := context.Background()
	in := newIngester(t)
	req, sha := incomingClip(t, in, "upload-1")
	incoming := in.Root.Abs(dataroot.IncomingDir)
	t.Cleanup(func() { os.Chmod(incoming, dataroot.DirMode) })
	in.SetFailpoint(func(step string) error {
		if step != StepSyncSidecar {
			return nil
		}
		// No way back into var/incoming/.
		if err := os.Chmod(incoming, 0o550); err != nil {
			t.Fatal(err)
		}
		return fmt.Errorf("fsync dir: %w", syscall.EIO)
	})
	_, err := in.Ingest(ctx, Request{Path: req, DeclaredSHA256: sha, Precision: "unknown"})
	if !errors.Is(err, ErrUploadConsumed) || !errors.Is(err, syscall.EIO) {
		t.Fatalf("err = %v, want ErrUploadConsumed and the cause", err)
	}
	if err := os.Chmod(incoming, dataroot.DirMode); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(req); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the upload is back after all: %v", err)
	}
	dir := memoryDir(t, in)
	if _, err := os.Stat(filepath.Join(dir, sidecar.FileName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("memory.json left next to an original that is not a memory: %v", err)
	}
	if got, _, err := HashFile(filepath.Join(dir, "original.mp4")); err != nil || got != sha {
		t.Fatalf("the original is not in its directory: %v", err)
	}
	sidecarImpliesMedia(t, in.Root)
	if _, problems, _ := sidecar.Scan(in.Root); len(problems) != 1 || problems[0].Kind != sidecar.ProblemInterrupted {
		t.Fatalf("problems = %v, want the interrupted ingest", problems)
	}
}
