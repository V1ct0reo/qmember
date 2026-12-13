package ingest

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/testmedia"
)

var importTmpRe = regexp.MustCompile(`^var/incoming/import-[0-9a-f]{16}$`)

// recordFS records the durable steps (dataroot.ObserveFS) under media/ and
// var/incoming/ of r, as "<op> <relative path>[ -> <relative target>]". The
// random name of an import's incoming copy is shown as import-*.
func recordFS(t *testing.T, r *dataroot.Root) func() []string {
	t.Helper()
	rel := func(p string) (string, bool) {
		s, err := filepath.Rel(r.Dir(), p)
		if err != nil {
			return "", false
		}
		s = filepath.ToSlash(s)
		if s != dataroot.MediaDir && !strings.HasPrefix(s, dataroot.MediaDir+"/") &&
			s != dataroot.IncomingDir && !strings.HasPrefix(s, dataroot.IncomingDir+"/") {
			return "", false // INDEX.csv, db/, config/: caches and settings
		}
		if importTmpRe.MatchString(s) {
			s = dataroot.IncomingDir + "/import-*"
		}
		return s, true
	}
	var mu sync.Mutex
	var ops []string
	restore := dataroot.ObserveFS(func(op dataroot.FSOp) {
		p, ok := rel(op.Path)
		if !ok {
			return
		}
		line := op.Op + " " + p
		if op.Op == dataroot.OpRename {
			to, _ := rel(op.To)
			line += " -> " + to
		}
		mu.Lock()
		ops = append(ops, line)
		mu.Unlock()
	})
	t.Cleanup(restore)
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), ops...)
	}
}

// durableSteps is the ADR 0005 sequence of an ingest of the complete file
// incoming into the memory directory dir (both relative), in a data root
// whose media/<YYYY>/ does not exist yet.
func durableSteps(incoming, dir string) []string {
	month := filepath.ToSlash(filepath.Dir(dir))
	year := filepath.ToSlash(filepath.Dir(month))
	return []string{
		"fsync " + incoming, // the received bytes are durable
		"mkdir " + year,
		"syncdir " + dataroot.MediaDir,
		"mkdir " + month,
		"syncdir " + year,
		"mkdir " + dir,
		"syncdir " + month,
		"rename " + incoming + " -> " + dir + "/original.mp4", // into media/
		"syncdir " + dir, // the original's entry is durable
		"syncdir " + dataroot.IncomingDir,
		"write " + dir + "/memory.json.tmp", // only now the sidecar
		"fsync " + dir + "/memory.json.tmp",
		"rename " + dir + "/memory.json.tmp -> " + dir + "/memory.json",
		"syncdir " + dir, // the sidecar's entry is durable
	}
}

func checkSteps(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Fatalf("durable steps (ADR 0005):\ngot\n  %s\nwant\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
}

func fixedNow() time.Time { return time.Date(2026, 12, 12, 14, 40, 3, 0, time.UTC) }

// ADR 0005: fsync(incoming file) < rename into media/ < fsync(memory dir) <
// write memory.json.tmp < fsync(tmp) < rename < fsync(dir). A skipped fsync
// is a missing step, so it fails here even though no crash test can see it.
func TestIngestFsyncOrder(t *testing.T) {
	testmedia.Require(t)
	in := newIngester(t)
	in.Now = fixedNow
	clip, err := os.ReadFile(testmedia.Video(t, t.TempDir(), "clip.mp4"))
	if err != nil {
		t.Fatal(err)
	}
	incoming := dataroot.IncomingDir + "/upload-1"
	if err := os.WriteFile(in.Root.Abs(incoming), clip, dataroot.FileMode); err != nil {
		t.Fatal(err)
	}
	steps := recordFS(t, in.Root)
	res, err := in.Ingest(context.Background(), Request{Path: in.Root.Abs(incoming), RecordedAt: recordedAt(t, "2026-12-12T15:04:12+01:00")})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Memory.Dir(), "media/2026/12/") {
		t.Fatalf("memory dir %s", res.Memory.Dir())
	}
	checkSteps(t, steps(), durableSteps(incoming, res.Memory.Dir()))
}

// An ingest that fails once memory.json is in place is undone in an order
// that keeps ADR 0005's invariant across a crash at any point: memory.json
// goes, and that is made durable, before the original leaves its directory;
// then the original is back in var/incoming/, and the empty directory goes.
func TestUndoFsyncOrder(t *testing.T) {
	testmedia.Require(t)
	in := newIngester(t)
	in.Now = fixedNow
	req, sha := incomingClip(t, in, "upload-1")
	incoming := dataroot.IncomingDir + "/upload-1"
	var dir string
	in.SetFailpoint(func(step string) error {
		if step != StepSyncSidecar {
			return nil
		}
		dir, _ = in.Root.Rel(memoryDir(t, in))
		return errors.New("fsync dir: input/output error")
	})
	steps := recordFS(t, in.Root)
	if _, err := in.Ingest(context.Background(), Request{Path: req, DeclaredSHA256: sha, Precision: "unknown"}); err == nil {
		t.Fatal("the ingest succeeded")
	}
	want := append(durableSteps(incoming, dir),
		"remove "+dir+"/memory.json",
		"syncdir "+dir, // the sidecar's removal is durable
		"rename "+dir+"/original.mp4 -> "+incoming,
		"syncdir "+dataroot.IncomingDir,
		"remove "+dir,
		"syncdir "+filepath.ToSlash(filepath.Dir(dir)),
	)
	checkSteps(t, steps(), want)
}

// `qmember import` fsyncs its copy when it is written, then the ingest core
// fsyncs it again as the received upload, before the same sequence.
func TestImportFsyncOrder(t *testing.T) {
	testmedia.Require(t)
	in := newIngester(t)
	in.Now = fixedNow
	src := testmedia.Video(t, t.TempDir(), "clip.mp4")
	steps := recordFS(t, in.Root)
	res, err := in.ImportFile(context.Background(), src, ImportOptions{RecordedAt: recordedAt(t, "2026-12-12T15:04:12+01:00")})
	if err != nil {
		t.Fatal(err)
	}
	incoming := dataroot.IncomingDir + "/import-*"
	want := append([]string{"fsync " + incoming}, durableSteps(incoming, res.Memory.Dir())...)
	checkSteps(t, steps(), want)
}
