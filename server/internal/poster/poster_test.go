package poster

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/testmedia"
)

func decode(t *testing.T, b []byte) image.Image {
	t.Helper()
	img, err := jpeg.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

// at names the colour at a point given in fractions of the picture.
func at(img image.Image, fx, fy float64) string {
	b := img.Bounds()
	r, g, bl, _ := img.At(b.Min.X+int(fx*float64(b.Dx())), b.Min.Y+int(fy*float64(b.Dy()))).RGBA()
	switch {
	case r > 0x9000 && g < 0x6000 && bl < 0x6000:
		return "red"
	case bl > 0x9000 && r < 0x6000 && g < 0x6000:
		return "blue"
	case r < 0x3000 && g < 0x3000 && bl < 0x3000:
		return "black"
	}
	return "other"
}

func clean(t *testing.T, b []byte) {
	t.Helper()
	for _, bad := range []string{testmedia.GPSMark, "Exif", "Lavc", "ICC_PROFILE", "http://ns.adobe.com"} {
		if bytes.Contains(b, []byte(bad)) {
			t.Errorf("the picture holds %q", bad)
		}
	}
	for i := 2; i+4 < len(b) && b[i] == 0xff && b[i+1] != 0xda; i += 2 + int(b[i+2])<<8 + int(b[i+3]) {
		if m := b[i+1]; m == 0xfe || (m > 0xe0 && m <= 0xef) {
			t.Errorf("segment %#x is left", m)
		}
	}
}

// The privacy rule (ADR 0025, OPEN-QUESTIONS #29): the position in a
// phone's photo never reaches its pictures; and the photo is shown upright.
func TestPhotoWithPositionAndRotation(t *testing.T) {
	testmedia.Require(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "o6.jpg")
	raw := testmedia.PhotoWithGPS(t, 2400, 1000, 6)
	if !bytes.Contains(raw, []byte(testmedia.GPSMark)) || !bytes.Contains(raw, []byte("Exif")) {
		t.Fatal("the test photo has no position")
	}
	os.WriteFile(src, raw, 0o600)
	p, err := Maker{}.Make(context.Background(), Source{Path: src}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Width != 1000 || p.Height != 2400 {
		t.Errorf("shown size = %dx%d, want 1000x2400", p.Width, p.Height)
	}
	for _, pic := range []struct {
		b    []byte
		w, h int
	}{{p.Poster, 667, 1600}, {p.Thumb, 267, 640}} {
		clean(t, pic.b)
		img := decode(t, pic.b)
		if b := img.Bounds(); b.Dx() != pic.w || b.Dy() != pic.h {
			t.Errorf("picture = %v, want %dx%d", b, pic.w, pic.h)
		}
		if top, bottom := at(img, .5, .2), at(img, .5, .8); top != "red" || bottom != "blue" {
			t.Errorf("top %s, bottom %s: not upright", top, bottom)
		}
	}
	if left, _ := filepath.Glob(filepath.Join(dir, "*.tmp")); len(left) != 0 {
		t.Errorf("left over: %v", left)
	}
}

func TestVideos(t *testing.T) {
	testmedia.Require(t)
	dir := t.TempDir()
	// Black for the first 0.2 s, then red.
	clip := testmedia.VideoArgs(t, dir, "clip.mp4", "color=black:size=320x240:rate=10:duration=0.2,format=yuv420p[a];color=red:size=320x240:rate=10:duration=4.8,format=yuv420p[b];[a][b]concat=n=2")
	p, err := Maker{}.Make(context.Background(), Source{Path: clip, Seconds: 5}, dir)
	if err != nil {
		t.Fatal(err)
	}
	if c := at(decode(t, p.Thumb), .5, .5); c != "red" {
		t.Errorf("the picture is %s: taken at the very start", c)
	}
	if p.Width != 320 || p.Height != 240 || decode(t, p.Poster).Bounds().Dx() != 320 {
		t.Errorf("a small video was resized: %dx%d", p.Width, p.Height)
	}
	// Too short to skip anything, and a length that isn't true: still a picture.
	for _, seconds := range []float64{0, 0.3, 500} {
		if _, err := (Maker{}).Make(context.Background(), Source{Path: clip, Seconds: seconds}, dir); err != nil {
			t.Errorf("length %v: %v", seconds, err)
		}
	}
	p, err = Maker{}.Make(context.Background(), Source{Path: testmedia.Rotated(t, dir, clip, "up.mp4"), Seconds: 5}, dir)
	if err != nil || p.Width != 240 || p.Height != 320 || decode(t, p.Thumb).Bounds().Dy() != 320 {
		t.Errorf("a rotated video = %+v %v", p, err)
	}
	// A PAL tape: 720x576 stored, shown wider.
	tape := testmedia.VideoArgs(t, dir, "tape.mp4", "color=red:size=720x576:rate=5:duration=1", "-vf", "setsar=16/15")
	p, err = Maker{}.Make(context.Background(), Source{Path: tape, Seconds: 1}, dir)
	if err != nil || p.Width != 768 || p.Height != 576 || decode(t, p.Thumb).Bounds().Dx() != 640 {
		t.Errorf("a tape = %+v %v", p, err)
	}
}

func TestFailures(t *testing.T) {
	testmedia.Require(t)
	dir := t.TempDir()
	ctx := context.Background()
	for _, src := range []string{testmedia.Garbage(t, dir, "x.jpg"), testmedia.AudioM4A(t, dir, "a.m4a"), filepath.Join(dir, "missing")} {
		if _, err := (Maker{}).Make(ctx, Source{Path: src, Seconds: 1}, dir); err == nil || errors.Is(err, ErrNoFFmpeg) {
			t.Errorf("%s: %v", filepath.Base(src), err)
		}
	}
	if _, err := (Maker{FFmpeg: "no-such-ffmpeg"}).Make(ctx, Source{Path: "x"}, dir); !errors.Is(err, ErrNoFFmpeg) {
		t.Errorf("without ffmpeg: %v", err)
	}
	if v, err := (Maker{}).Version(ctx); err != nil || v == "" {
		t.Errorf("version = %q %v", v, err)
	}
	// A photo stored as several pictures is refused, a single one is not.
	two := testmedia.VideoArgs(t, dir, "two.mp4", "color=red:size=64x64:rate=5:duration=1,split[out0][out1]", "-map", "0")
	still := testmedia.Still(t, dir, "one.png")
	if _, err := (Maker{}).Make(ctx, Source{Path: still, Tiled: true}, dir); err != nil {
		t.Errorf("one picture: %v", err)
	}
	if _, err := (Maker{}).Make(ctx, Source{Path: two, Tiled: true}, dir); err == nil {
		t.Error("a grid of pictures passed as one")
	}
	// Stopping the server ends a run at once.
	cctx, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	slow := filepath.Join(dir, "slow")
	os.WriteFile(slow, []byte("#!/bin/sh\nexec sleep 30\n"), 0o700)
	start := time.Now()
	if _, err := (Maker{FFmpeg: slow}).Make(cctx, Source{Path: still}, dir); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Errorf("stopped after %v: %v", time.Since(start), err)
	}
}

func TestStripJPEG(t *testing.T) {
	raw := testmedia.PhotoWithGPS(t, 40, 20, 6)
	got, err := StripJPEG(append(raw, []byte("trailing "+testmedia.GPSMark)...))
	if err != nil {
		t.Fatal(err)
	}
	clean(t, got)
	if img := decode(t, got); at(img, .2, .5) != "red" || at(img, .8, .5) != "blue" {
		t.Error("stripping changed the picture")
	}
	for i := 0; i < len(raw)-2; i += 7 {
		if _, err := StripJPEG(raw[:i]); err == nil {
			t.Fatalf("a JPEG cut at %d passed", i)
		}
	}
}
