package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	_ "image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/time/rate"

	"github.com/V1ct0reo/qmember/server/internal/linkstate"
	"github.com/V1ct0reo/qmember/server/internal/poster"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/testmedia"
	"github.com/V1ct0reo/qmember/server/internal/viewer"
)

// viewer is the real viewer plane over the same data root and index.
func (e *env) viewer() http.Handler {
	e.t.Helper()
	h, err := viewer.New(viewer.Options{Root: e.s.opts.Root, Locator: linkstate.IndexLocator{Index: e.ix}, Log: e.s.log, MissRate: rate.Inf})
	if err != nil {
		e.t.Fatal(err)
	}
	return h
}

func fetch(h http.Handler, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", target, nil))
	return rec
}

// From the upload of a phone's photo to its thumbnail on the viewer plane:
// null until it exists, upright, without the position the original carries,
// and gone with the memory.
func TestPosterOfAPhoto(t *testing.T) {
	testmedia.Require(t)
	e := newEnv(t, testConfig())
	anna := e.memberDevice("anna")
	data := testmedia.PhotoWithGPS(t, 900, 300, 6)
	rec := e.finalise(anna, e.upload(anna, data, clipMeta(data)), sum(data))
	m := memoryOf(t, rec)
	if rec.Code != 201 || m.Kind != "image" || m.Poster != nil || m.Paths.Poster != "" || strings.Contains(rec.Body.String(), "thumb") || !strings.Contains(rec.Body.String(), `"poster":null`) {
		t.Fatalf("finalise = %d %s", rec.Code, rec.Body)
	}
	v := e.viewer()
	if rec := fetch(v, m.Paths.Page+"/poster.jpg"); rec.Code != 404 {
		t.Fatalf("before there is one = %d", rec.Code)
	}

	e.s.sweepPosters(context.Background(), false)
	_, ml := e.list(anna)
	m = ml.Memories[0]
	if m.Poster == nil || m.Poster.Width != 300 || m.Poster.Height != 900 || m.Paths.Poster != m.Paths.Page+"/poster.jpg" || m.Paths.Thumb != m.Paths.Page+"/thumb.jpg" {
		t.Fatalf("after = %+v %+v", m.Poster, m.Paths)
	}
	for p, h := range map[string]int{m.Paths.Poster: 900, m.Paths.Thumb: 640} {
		rec := fetch(v, p)
		b := rec.Body.Bytes()
		cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
		if rec.Code != 200 || err != nil || cfg.Height != h || rec.Header().Get("Content-Type") != "image/jpeg" || rec.Header().Get("Cache-Control") != "private, no-cache" || rec.Header().Get("ETag") == "" {
			t.Fatalf("%s = %d %v %+v %v", path.Base(p), rec.Code, rec.Header(), cfg, err)
		}
		if bytes.Contains(b, []byte(testmedia.GPSMark)) || bytes.Contains(b, []byte("Exif")) {
			t.Fatalf("%s carries the photo's metadata", path.Base(p))
		}
	}
	sc, _ := sidecar.Read(e.s.opts.Root, strings.TrimPrefix(e.memoryDirs()[0], e.s.opts.Root.Dir()+"/"))
	if sc.Poster.Status != "done" || sc.Poster.FFmpegVersion == "" || sc.Poster.Attempts != 1 {
		t.Fatalf("sidecar = %+v", sc.Poster)
	}
	e.remove(m.ID)
	for _, p := range []string{m.Paths.Poster, m.Paths.Thumb} {
		if rec := fetch(v, p); rec.Code != 410 || rec.Header().Get("Content-Type") == "image/jpeg" || rec.Body.Len() > 64 {
			t.Fatalf("removed: %s = %d", path.Base(p), rec.Code)
		}
	}
	// Lost with derived/ (a restore): the next full sweep makes them again.
	os.RemoveAll(e.s.opts.Root.Abs("derived"))
	e.s.sweepPosters(context.Background(), true)
	if _, err := os.Stat(e.s.opts.Root.Abs(sc.DerivedDir() + "/thumb.jpg")); err != nil {
		t.Fatal(err)
	}
}

// The states the sidecar records: none for a recording, failed with a
// bounded number of attempts, and nothing at all while ffmpeg is missing.
func TestPosterStates(t *testing.T) {
	testmedia.Require(t)
	e := newEnv(t, testConfig())
	ctx := context.Background()
	audio := e.putMemory("Tape", "owner", nil)
	audio.Kind, audio.ContentType = "audio", "audio/mp4"
	sidecar.Write(e.s.opts.Root, audio)
	e.ix.Upsert(ctx, audio)
	broken := e.putMemory("Broken", "owner", nil)
	os.WriteFile(e.s.opts.Root.Abs(broken.OriginalFile), []byte("not a video"), 0o640)

	mk := e.s.opts.Posters
	e.s.opts.Posters = poster.Maker{FFmpeg: "no-such-ffmpeg"}
	e.s.sweepPosters(ctx, true)
	if p := e.onDisk(broken).Poster; p != nil {
		t.Fatalf("without ffmpeg an attempt was counted: %+v", p)
	}
	e.s.opts.Posters = mk
	for i, want := range []int{1, 1, 2, 3, 3} {
		e.s.sweepPosters(ctx, i != 1) // a wake (i == 1) doesn't retry failures
		if p := e.onDisk(broken).Poster; p == nil || p.Status != "failed" || p.Attempts != want {
			t.Fatalf("sweep %d: %+v, want %d attempts", i, p, want)
		}
	}
	if p := e.onDisk(audio).Poster; p == nil || p.Status != "none" {
		t.Fatalf("audio = %+v", p)
	}
	_, ml := e.list(e.memberDevice("owner"))
	for _, m := range ml.Memories {
		if m.Poster != nil || m.Paths.Poster != "" {
			t.Fatalf("%s has a poster in the API: %+v", m.Title, m)
		}
	}
	// A stop in the middle counts nothing.
	fresh := e.putMemory("Fresh", "owner", nil)
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	e.s.sweepPosters(cctx, true)
	if p := e.onDisk(fresh).Poster; p != nil {
		t.Fatalf("a stopped sweep recorded %+v", p)
	}
}

// The worker itself: what is there at start is swept, finalise wakes it and
// doesn't wait for it, and it is over when its context is.
func TestPosterWorker(t *testing.T) {
	testmedia.Require(t)
	ctx, stop := context.WithCancel(context.Background())
	defer stop()
	var workers sync.WaitGroup
	e := newEnv(t, testConfig(), func(o *Options) { o.Background, o.Workers = ctx, &workers })
	anna := e.memberDevice("anna")
	data := readClip(t, testmedia.Video(t, t.TempDir(), "v.mp4"))
	id := memoryOf(t, e.finalise(anna, e.upload(anna, data, clipMeta(data)), sum(data))).ID
	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, ml := e.list(anna); ml.Memories[0].Poster != nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no poster for %s: %s", id, e.logs)
		}
		time.Sleep(20 * time.Millisecond)
	}
	stop()
	done := make(chan struct{})
	go func() { workers.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the worker didn't stop")
	}
	raw, _ := json.Marshal(e.logs.String())
	if strings.Contains(string(raw), "ERROR") {
		t.Fatalf("log: %s", raw)
	}
}

// Ctrl-C reaches ffmpeg as well as the server, and ffmpeg may be gone first.
// That is no failed attempt at the photo.
func TestPosterStoppedByASignal(t *testing.T) {
	testmedia.Require(t)
	e := newEnv(t, testConfig())
	m := e.putMemory("In progress", "owner", nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir := t.TempDir()
	signalled, fake := dir+"/signalled", dir+"/ffmpeg"
	script := "#!/bin/sh\nif [ \"$1\" = -version ]; then echo ffmpeg version 1; exit; fi\ntouch " + signalled + "\nexit 255\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	e.s.opts.Posters.FFmpeg = fake
	go func() {
		for {
			if _, err := os.Stat(signalled); err == nil {
				time.Sleep(20 * time.Millisecond) // the server hears of it a moment later
				cancel()
				return
			}
			time.Sleep(time.Millisecond)
		}
	}()
	e.s.sweepPosters(ctx, true)
	if p := e.onDisk(m).Poster; p != nil {
		t.Fatalf("a stop was recorded as %+v", p)
	}
}
