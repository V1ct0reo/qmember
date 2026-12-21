// Package testmedia generates tiny media files with ffmpeg for tests. Tests
// that need it skip with a clear message when ffmpeg or ffprobe is missing.
// Only ffmpeg's built-in encoders are used, so any ffmpeg build works.
package testmedia

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

// RequireEnv, when set to 1 (as CI does), turns a missing ffmpeg into a test
// failure instead of a skip, so the type-gate tests can't silently vanish.
const RequireEnv = "QMEMBER_REQUIRE_FFMPEG"

// Require skips the test unless ffmpeg and ffprobe are on PATH.
func Require(t testing.TB) {
	t.Helper()
	for _, bin := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(bin); err != nil {
			if os.Getenv(RequireEnv) == "1" {
				t.Fatalf("%s not found on PATH, and %s=1", bin, RequireEnv)
			}
			t.Skipf("SKIP: %s not found on PATH; install ffmpeg to run the media tests", bin)
		}
	}
}

func run(t testing.TB, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("ffmpeg", append([]string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y"}, args...)...)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg %v: %v\n%s", args, err, out)
	}
}

const (
	video = "testsrc=size=64x48:rate=10:duration=1"
	tone  = "sine=frequency=440:duration=1"
)

// Video writes a 1-second MP4 (MPEG-4 Part 2 video + AAC audio) and returns
// its path. freq varies the audio so two calls can produce different files.
func Video(t testing.TB, dir, name string) string {
	t.Helper()
	Require(t)
	p := filepath.Join(dir, name)
	run(t, dir, "-f", "lavfi", "-i", video, "-f", "lavfi", "-i", tone,
		"-c:v", "mpeg4", "-c:a", "aac", "-shortest", "-f", "mp4", p)
	return p
}

// VideoWithTone is Video with a chosen tone frequency (distinct bytes).
func VideoWithTone(t testing.TB, dir, name string, freq int) string {
	t.Helper()
	Require(t)
	p := filepath.Join(dir, name)
	run(t, dir, "-f", "lavfi", "-i", video, "-f", "lavfi", "-i",
		"sine=frequency="+strconv.Itoa(freq)+":duration=1",
		"-c:v", "mpeg4", "-c:a", "aac", "-shortest", "-f", "mp4", p)
	return p
}

// AudioM4A writes a 1-second AAC-in-MP4 audio file.
func AudioM4A(t testing.TB, dir, name string) string {
	t.Helper()
	Require(t)
	p := filepath.Join(dir, name)
	run(t, dir, "-f", "lavfi", "-i", tone, "-c:a", "aac", "-f", "mp4", p)
	return p
}

// AudioWAV writes a 1-second PCM WAV file.
func AudioWAV(t testing.TB, dir, name string) string {
	t.Helper()
	Require(t)
	p := filepath.Join(dir, name)
	run(t, dir, "-f", "lavfi", "-i", tone, "-c:a", "pcm_s16le", "-f", "wav", p)
	return p
}

// AudioFLAC writes a 1-second FLAC file.
func AudioFLAC(t testing.TB, dir, name string) string {
	t.Helper()
	Require(t)
	p := filepath.Join(dir, name)
	run(t, dir, "-f", "lavfi", "-i", tone, "-c:a", "flac", "-f", "flac", p)
	return p
}

// MatroskaMPEG4 writes a Matroska file with MPEG-4 video: a container the
// whitelist refuses (Matroska only with VP8/VP9/AV1/Vorbis/Opus).
func MatroskaMPEG4(t testing.TB, dir, name string) string {
	t.Helper()
	Require(t)
	p := filepath.Join(dir, name)
	run(t, dir, "-f", "lavfi", "-i", video, "-c:v", "mpeg4", "-f", "matroska", p)
	return p
}

// AVI writes an AVI file (not on the whitelist).
func AVI(t testing.TB, dir, name string) string {
	t.Helper()
	Require(t)
	p := filepath.Join(dir, name)
	run(t, dir, "-f", "lavfi", "-i", video, "-c:v", "mpeg4", "-f", "avi", p)
	return p
}

// SubtitlesOnlyMP4 writes an MP4 with a single text track: neither audio nor
// video.
func SubtitlesOnlyMP4(t testing.TB, dir, name string) string {
	t.Helper()
	Require(t)
	srt := filepath.Join(dir, name+".srt")
	if err := os.WriteFile(srt, []byte("1\n00:00:00,000 --> 00:00:01,000\nhello\n\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, name)
	run(t, dir, "-i", srt, "-c:s", "mov_text", "-f", "mp4", p)
	return p
}

// Garbage writes bytes no demuxer recognises, starting like an HTML page:
// exactly what the type gate exists to keep off the viewer's origin.
func Garbage(t testing.TB, dir, name string) string {
	t.Helper()
	p := filepath.Join(dir, name)
	data := []byte("<!doctype html><script>alert(1)</script>\n")
	for i := 0; i < 64; i++ {
		data = append(data, byte(i*37), byte(i*11+3))
	}
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// Still writes a one-frame still image; ffmpeg picks the format from name's
// extension (.jpg, .png, .webp, .gif, .bmp, .tiff, …).
func Still(t testing.TB, dir, name string) string {
	t.Helper()
	Require(t)
	p := filepath.Join(dir, name)
	run(t, dir, "-f", "lavfi", "-i", "testsrc=size=64x48:rate=1", "-frames:v", "1", p)
	return p
}
