package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/V1ct0reo/qmember/server/internal/testmedia"
)

// qmember verify: exit 0 on a sound archive, 1 with the damage listed, the
// loud category first; it changes nothing.
func TestVerifyCLI(t *testing.T) {
	tmp := t.TempDir()
	data := filepath.Join(tmp, "data")
	clips := filepath.Join(tmp, "clips")
	os.MkdirAll(clips, 0o750)
	sv := importClip(t, data, testmedia.Video(t, clips, "clip.mp4"), "--recorded-at", "2026-12-12T15:04:12+01:00")
	sa := importClip(t, data, testmedia.AudioFLAC(t, clips, "tape.flac"), "--precision", "unknown")

	// verify only reads: the tree is the same after each run.
	before := listTree(t, data)
	out, errOut, code := runCLI(t, "verify", "--data", data)
	if code != 0 || !strings.Contains(out, "2 memories, 2 originals hashed") || !strings.Contains(out, "0 problems (0 loud)") {
		t.Fatalf("sound archive: %d\n%s%s", code, out, errOut)
	}
	if after := listTree(t, data); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Fatalf("verify changed the data root:\n%v\n%v", before, after)
	}

	// A corrupted original (same size, one byte changed) and a sidecar whose
	// original is gone.
	video, audio := findMemory(t, data, sv), findMemory(t, data, sa)
	vp := filepath.Join(data, filepath.FromSlash(video.OriginalFile))
	b, _ := os.ReadFile(vp)
	b[len(b)/2] ^= 0x01
	if err := os.WriteFile(vp, b, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(data, filepath.FromSlash(audio.OriginalFile))); err != nil {
		t.Fatal(err)
	}
	before = listTree(t, data)
	out, errOut, code = runCLI(t, "verify", "--data", data)
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if code != 1 || len(lines) < 3 ||
		!strings.HasPrefix(lines[0], "LOUD hash_mismatch "+video.OriginalFile+": SHA-256 ") ||
		!strings.Contains(out, "problem missing_original "+audio.OriginalFile) ||
		!strings.Contains(out, "2 problems (1 loud)") {
		t.Fatalf("damaged archive: %d\n%s%s", code, out, errOut)
	}
	if after := listTree(t, data); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Fatalf("verify changed the data root:\n%v\n%v", before, after)
	}
	// The output names no host path.
	if strings.Contains(out, tmp) {
		t.Fatalf("verify printed a host path:\n%s", out)
	}

	for _, args := range [][]string{{"verify"}, {"verify", "--data", data, "extra"}, {"verify", "--data", filepath.Join(tmp, "missing")}} {
		if _, _, code := runCLI(t, args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
}
