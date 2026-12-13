package ingest

import (
	"context"
	"errors"
	"os"
	"path"
	"path/filepath"
	"testing"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/index"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
	"github.com/V1ct0reo/qmember/server/internal/testmedia"
)

var errCrash = errors.New("simulated crash")

// sidecarImpliesMedia is the invariant of ADR 0005: wherever a memory.json
// exists, the original next to it is complete (size and SHA-256 match).
func sidecarImpliesMedia(t *testing.T, r *dataroot.Root) {
	t.Helper()
	err := filepath.WalkDir(r.Abs(dataroot.MediaDir), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || d.Name() != sidecar.FileName {
			return err
		}
		rel, _ := r.Rel(filepath.Dir(p))
		m, err := sidecar.Read(r, rel)
		if err != nil {
			t.Errorf("unreadable sidecar %s: %v", rel, err)
			return nil
		}
		sum, size, err := HashFile(r.Abs(m.OriginalFile))
		if err != nil || sum != m.SHA256 || size != m.SizeBytes {
			t.Errorf("sidecar %s without durable media: %v (sum ok=%v, size ok=%v)", rel, err, sum == m.SHA256, size == m.SizeBytes)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// ROADMAP M1 acceptance: a crash between rename and sidecar write never
// yields a sidecar without durable media. Each step of the ingest is aborted
// in turn (a failpoint returns an error exactly where a crash would stop the
// process) and the data root is checked as a restarted server would see it.
func TestCrashOrdering(t *testing.T) {
	testmedia.Require(t)
	src := testmedia.Video(t, t.TempDir(), "clip.mp4")
	srcSum, _, err := HashFile(src)
	if err != nil {
		t.Fatal(err)
	}

	cases := []struct {
		step string
		// midSidecar additionally leaves a half-written memory.json.tmp, as a
		// crash inside the sidecar's atomic write would.
		midSidecar       bool
		wantMediaFile    bool
		wantSidecar      bool
		wantInterrupted  bool
		wantIndexedAfter bool // after the crash, before any reindex
	}{
		{step: StepBeforeRename},
		{step: StepAfterRename, wantMediaFile: true, wantInterrupted: true},
		{step: StepAfterRename, midSidecar: true, wantMediaFile: true, wantInterrupted: true},
		{step: StepAfterSidecar, wantMediaFile: true, wantSidecar: true},
	}
	for _, c := range cases {
		name := c.step
		if c.midSidecar {
			name += "+half-written-sidecar"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			in := newIngester(t)
			var memDir string
			in.failpoint = func(step string) error {
				if step != c.step {
					return nil
				}
				if c.midSidecar {
					entries, _ := filepath.Glob(in.Root.Abs("media/*/*/*"))
					if len(entries) != 1 {
						t.Fatalf("expected one memory dir, got %v", entries)
					}
					// A crash after part of memory.json.tmp reached the disk.
					if err := os.WriteFile(filepath.Join(entries[0], "memory.json.tmp"), []byte(`{"schema": "qmember/memory/v1", "id": "01`), 0o640); err != nil {
						t.Fatal(err)
					}
				}
				return errCrash
			}
			_, err := in.ImportFile(ctx, src, ImportOptions{Precision: "unknown"})
			if !errors.Is(err, errCrash) {
				t.Fatalf("err = %v, want the simulated crash", err)
			}

			// What a restarted server finds.
			sidecarImpliesMedia(t, in.Root)
			originals, _ := filepath.Glob(in.Root.Abs("media/*/*/*/original.*"))
			sidecars, _ := filepath.Glob(in.Root.Abs("media/*/*/*/memory.json"))
			if (len(originals) == 1) != c.wantMediaFile || len(originals) > 1 {
				t.Fatalf("originals = %v", originals)
			}
			if (len(sidecars) == 1) != c.wantSidecar || len(sidecars) > 1 {
				t.Fatalf("sidecars = %v", sidecars)
			}
			if c.wantMediaFile {
				sum, _, _ := HashFile(originals[0])
				if sum != srcSum {
					t.Fatal("the moved original is not complete")
				}
				memDir, _ = in.Root.Rel(filepath.Dir(originals[0]))
			}
			mems, problems, err := sidecar.Scan(in.Root)
			if err != nil {
				t.Fatal(err)
			}
			interrupted := len(problems) == 1 && problems[0].Kind == sidecar.ProblemInterrupted
			if interrupted != c.wantInterrupted {
				t.Fatalf("problems = %v", problems)
			}
			if c.wantInterrupted && len(mems) != 0 {
				t.Fatal("an interrupted ingest must not count as a memory")
			}
			list, _ := in.Index.List(ctx)
			if len(list) != 0 {
				t.Fatal("the index must not know a memory whose ingest crashed")
			}

			// Recovery: reindex picks up exactly the memories whose sidecar
			// was written, and a retry of the same file ingests cleanly.
			ix2 := in.Index
			res, err := index.Reindex(ctx, in.Root)
			if err != nil {
				t.Fatal(err)
			}
			if (res.Memories == 1) != c.wantSidecar {
				t.Fatalf("reindex found %d memories", res.Memories)
			}
			retry, err := (&Ingester{Root: in.Root, Index: ix2}).ImportFile(ctx, src, ImportOptions{Precision: "unknown"})
			if err != nil {
				t.Fatal(err)
			}
			if retry.Created == c.wantSidecar {
				t.Fatalf("retry Created = %v (an ingest whose sidecar was written is a memory already)", retry.Created)
			}
			sidecarImpliesMedia(t, in.Root)
			if c.wantInterrupted && path.Base(memDir) == retry.Memory.ID {
				t.Fatal("a retry must not reuse the interrupted directory")
			}
			if !slug.Valid(retry.Memory.Slug) {
				t.Fatal("bad slug")
			}
		})
	}
}
