package admin

import (
	"context"
	"errors"
	"os"
	"path"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/poster"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
)

// The still pictures (ADR 0025, api.md §3.13) are made by one background
// goroutine, one file at a time: a finalise never waits for them, and a
// modest box never runs two decoders. The sidecars say what is left to do,
// so nothing is queued that a restart could lose.

// maxPosterAttempts bounds how often a file ffmpeg can't read is tried.
const maxPosterAttempts = 3

// stopGrace is how long a failure waits for the news that the server stops.
const stopGrace = 200 * time.Millisecond

// posterLoop runs until ctx ends: all that is due at start, what finalise
// adds when it wakes the loop, and everything again every so often, for
// what `qmember import` added meanwhile.
func (s *server) posterLoop(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	s.sweepPosters(ctx, true)
	for {
		select {
		case <-ctx.Done():
			return
		case <-s.posterWake:
			s.sweepPosters(ctx, false)
		case <-t.C:
			s.sweepPosters(ctx, true)
		}
	}
}

// wakePosters tells the loop there is a new memory. It never blocks; a wake
// that is already pending covers this one.
func (s *server) wakePosters() {
	select {
	case s.posterWake <- struct{}{}:
	default:
	}
}

// sweepPosters makes every picture that is due. With again, that includes
// files that failed before and pictures that went missing.
func (s *server) sweepPosters(ctx context.Context, again bool) {
	mems, err := s.opts.Index.List(ctx)
	if err != nil {
		if ctx.Err() == nil {
			s.log.Error("posters: listing memories failed", "err", err)
		}
		return
	}
	version, made := "", 0
	for _, m := range mems {
		if ctx.Err() != nil {
			return
		}
		if !s.posterDue(m, again) {
			continue
		}
		if m.Kind != sidecar.KindVideo && m.Kind != sidecar.KindImage {
			s.setPoster(ctx, m, func(*sidecar.Poster) *sidecar.Poster { return &sidecar.Poster{Status: sidecar.PosterNone} })
			continue
		}
		if version == "" {
			if version, err = s.opts.Posters.Version(ctx); err != nil {
				if ctx.Err() == nil {
					s.log.Warn("posters: ffmpeg can't be run, no pictures are made", "err", err)
				}
				return // no attempt is counted: this says nothing about the files
			}
		}
		if s.makePoster(ctx, m, version) {
			made++
		}
	}
	if made > 0 {
		s.log.Info("posters made", "count", made)
		s.wakeAI() // there is something new to look at
	}
}

func (s *server) posterDue(m *sidecar.Memory, again bool) bool {
	p := m.Poster
	switch {
	case !sidecar.KnownKind(m.Kind):
		return false
	case p == nil:
		return true
	case p.Status == sidecar.PosterFailed:
		return again && p.Attempts < maxPosterAttempts
	case p.Status == sidecar.PosterDone && again:
		// Regenerable (ADR 0005): a restore may come without derived/.
		for _, name := range []string{sidecar.PosterFile, sidecar.ThumbFile} {
			if _, err := os.Stat(s.opts.Root.Abs(path.Join(m.DerivedDir(), name))); errors.Is(err, os.ErrNotExist) {
				return true
			}
		}
	}
	return false
}

// makePoster makes the pictures of one photo or video. Both files are
// durable before the sidecar says they exist (ADR 0005's order).
func (s *server) makePoster(ctx context.Context, m *sidecar.Memory, version string) bool {
	dir := s.opts.Root.Abs(m.DerivedDir())
	if err := dataroot.MkdirAllSynced(dir); err != nil {
		s.log.Error("posters: creating a directory failed", "id", m.ID, "err", err)
		return false
	}
	src := poster.Source{
		Path:  s.opts.Root.Abs(m.OriginalFile),
		Tiled: m.ContentType == "image/heic" || m.ContentType == "image/avif",
	}
	if m.Kind == sidecar.KindVideo && m.DurationSeconds != nil {
		src.Seconds = *m.DurationSeconds
	}
	pics, err := s.opts.Posters.Make(ctx, src, dir)
	if err != nil {
		// Ctrl-C and a service manager signal ffmpeg along with the server,
		// and it may be the quicker one to go: see whether that was it.
		select {
		case <-ctx.Done():
		case <-time.After(stopGrace):
		}
	}
	switch {
	case ctx.Err() != nil:
		return false // the server stops; the next start tries again
	case errors.Is(err, poster.ErrNoFFmpeg):
		return false
	case err != nil:
		s.log.Warn("posters: no picture can be made of this file", "id", m.ID, "err", err)
		s.setPoster(ctx, m, func(old *sidecar.Poster) *sidecar.Poster {
			p := &sidecar.Poster{Status: sidecar.PosterFailed, FFmpegVersion: version, Attempts: 1}
			if old != nil {
				p.Attempts += old.Attempts
			}
			return p
		})
		return false
	}
	err = dataroot.WriteFileAtomic(path.Join(dir, sidecar.PosterFile), pics.Poster)
	if err == nil {
		err = dataroot.WriteFileAtomic(path.Join(dir, sidecar.ThumbFile), pics.Thumb)
	}
	if err != nil {
		s.log.Error("posters: writing the pictures failed; the next sweep tries again", "id", m.ID, "err", err)
		return false
	}
	return s.setPoster(ctx, m, func(old *sidecar.Poster) *sidecar.Poster {
		p := &sidecar.Poster{Status: sidecar.PosterDone, Width: pics.Width, Height: pics.Height, FFmpegVersion: version, Attempts: 1}
		if old != nil && old.Status == sidecar.PosterFailed {
			p.Attempts += old.Attempts
		}
		return p
	})
}

// setPoster records the state in the sidecar, then the index.
func (s *server) setPoster(ctx context.Context, m *sidecar.Memory, state func(old *sidecar.Poster) *sidecar.Poster) bool {
	_, err := s.updateMemory(context.WithoutCancel(ctx), m.Dir(), func(m *sidecar.Memory) bool {
		m.Poster = state(m.Poster)
		return true
	})
	if err != nil {
		s.log.Error("posters: recording the state failed", "id", m.ID, "err", err)
	}
	return err == nil
}
