package admin

import (
	"context"
	"errors"
	"os"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/ai"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/ulid"
)

// Processing (ADR 0026 §5, ADR 0027) runs in one background goroutine, one
// picture at a time: the service has one graphics card, and it may be the
// machine somebody is working on. What is left to do is what has no result
// yet, so nothing is queued that a restart could lose. Drafts of titles are
// asked for by somebody who is waiting; they go first and live in memory
// until they are done.

// maxAIAttempts bounds how often a picture a model can't read is tried.
const maxAIAttempts = 3

// aiEvery is how often the loop looks for work it wasn't told about: a
// service that is back, or what `qmember import` added.
const aiEvery = time.Minute

// maxWaitingDrafts bounds what may wait at a time.
const maxWaitingDrafts = 50

// processing is the state of the AI side; nil when no service is configured.
type processing struct {
	client *ai.Client
	store  *ai.Store
	wake   chan struct{}
	warm   string // the search model warmSearch has loaded; the loop's own

	mu     sync.Mutex
	drafts []*draftJob // waiting, one of them possibly running
	// changed is set when settings change, so a sweep starts over.
	changed bool
	// texts remembers what was searched for lately: typing the same again,
	// or comparing distances, needs no model.
	texts map[[2]string][]float32

	// people serialises changes of person.json files.
	people sync.Mutex
}

type draftJob struct {
	draft *ai.Draft
	req   ai.DraftRequest
	dir   string // the memory's directory of still pictures
}

func newProcessing(url string, store *ai.Store) *processing {
	return &processing{client: ai.NewClient(url), store: store, wake: make(chan struct{}, 1), texts: map[[2]string][]float32{}}
}

// wakeAI tells the loop there is something to do. It never blocks.
func (s *server) wakeAI() {
	if s.ai == nil {
		return
	}
	select {
	case s.ai.wake <- struct{}{}:
	default:
	}
}

func (s *server) aiLoop(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		s.sweepAI(ctx)
		select {
		case <-ctx.Done():
			return
		case <-s.ai.wake:
		case <-t.C:
		}
	}
}

// warmSearch has the service load the search model in use, which takes some
// seconds, before somebody waits for it. Once per model and start.
func (s *server) warmSearch(ctx context.Context) {
	set, err := s.ai.store.Settings(ctx)
	if err != nil || !set.Embed.On || s.ai.warm == set.Embed.Model {
		return
	}
	if _, _, err := s.ai.client.EmbedText(ctx, set.Embed.Model, "a photo"); err == nil {
		s.ai.warm = set.Embed.Model
	}
}

// aiJob is one picture for one model.
type aiJob struct {
	task  string
	model ai.Model
	mem   *sidecar.Memory
	tried int
}

// sweepAI does all there is to do, drafts first.
func (s *server) sweepAI(ctx context.Context) {
	fail := func(what string, err error) {
		if ctx.Err() == nil {
			s.log.Error("ai: "+what+" failed", "err", err)
		}
	}
	for ctx.Err() == nil {
		s.runDrafts(ctx)
		s.warmSearch(ctx)
		jobs, err := s.aiJobs(ctx)
		if err != nil {
			if !errors.Is(err, ai.ErrUnreachable) {
				fail("looking for work", err)
			}
			return // unreachable: allowed at any time, and the app says so
		}
		s.ai.mu.Lock()
		s.ai.changed = false
		s.ai.mu.Unlock()
		done, stopped := 0, false
		broken := map[string]bool{} // models that don't work right now
		for _, j := range jobs {
			if ctx.Err() != nil {
				return
			}
			s.runDrafts(ctx)
			s.ai.mu.Lock()
			stopped = s.ai.changed
			s.ai.mu.Unlock()
			if stopped {
				break
			}
			if broken[j.model.ID] {
				continue
			}
			err := s.runAIJob(ctx, j)
			switch {
			case err == nil:
				done++
			case ctx.Err() != nil, errors.Is(err, ai.ErrUnreachable):
				return
			default:
				// The model, not the picture: leave it until the next sweep.
				broken[j.model.ID] = true
				s.log.Warn("ai: a model doesn't work", "model", j.model.ID, "err", err)
			}
		}
		if done > 0 {
			s.log.Info("pictures processed", "count", done)
		}
		if !stopped {
			return
		}
	}
}

// aiJobs lists what is due: every model that is wanted on every picture it
// hasn't seen, model by model, so that none is loaded twice.
func (s *server) aiJobs(ctx context.Context) ([]aiJob, error) {
	set, err := s.ai.store.Settings(ctx)
	if err != nil {
		return nil, err
	}
	if !set.Embed.On && !set.Faces.On {
		return nil, nil
	}
	info, err := s.ai.client.Info(ctx)
	if err != nil {
		return nil, err
	}
	mems, err := s.opts.Index.List(ctx)
	if err != nil {
		return nil, err
	}
	faceMembers, err := s.ai.store.FaceMembers(ctx)
	if err != nil {
		return nil, err
	}
	var jobs []aiJob
	for _, t := range []struct {
		name string
		set  ai.Task
	}{{ai.TaskEmbed, set.Embed}, {ai.TaskFaces, set.Faces}} {
		for _, id := range t.set.Models() {
			model, ok := info.Model(t.name, id)
			if !ok || !model.Installed {
				continue
			}
			if err := s.ai.store.Drop(ctx, t.name, id, model.Version); err != nil {
				return nil, err
			}
			have, err := s.ai.store.Results(ctx, t.name, id)
			if err != nil {
				return nil, err
			}
			for i := len(mems) - 1; i >= 0; i-- { // the newest first
				m := mems[i]
				if !processable(m) || (t.name == ai.TaskFaces && !wantsFaces(m, faceMembers)) {
					continue
				}
				r, seen := have[m.ID]
				if seen && r.SHA256 == m.SHA256 && (r.Status == "done" || r.Attempts >= maxAIAttempts) {
					continue
				}
				jobs = append(jobs, aiJob{task: t.name, model: model, mem: m, tried: r.Attempts})
			}
		}
	}
	return jobs, nil
}

// processable: it can be seen, and there is a picture to look at.
func processable(m *sidecar.Memory) bool { return m.LinkState.Playable() && m.HasPoster() }

// wantsFaces: everybody who uploaded these bytes and nobody else decides, and
// one no is enough.
func wantsFaces(m *sidecar.Memory, on map[string]bool) bool {
	if !on[m.UploadedBy] {
		return false
	}
	for _, h := range m.AlsoUploadedBy {
		if !on[h] {
			return false
		}
	}
	return true
}

func (s *server) runAIJob(ctx context.Context, j aiJob) error {
	jpeg, err := os.ReadFile(s.opts.Root.Abs(path.Join(j.mem.DerivedDir(), sidecar.PosterFile)))
	if err != nil {
		s.log.Warn("ai: a still picture is missing; it is made again soon", "id", j.mem.ID)
		return nil
	}
	now := s.now()
	switch j.task {
	case ai.TaskEmbed:
		var v []float32
		var run ai.Run
		if v, run, err = s.ai.client.EmbedPicture(ctx, j.model.ID, jpeg); err == nil {
			return s.ai.store.PutPoint(ctx, j.mem.ID, j.mem.SHA256, j.model.ID, v, run, now)
		}
	case ai.TaskFaces:
		var found []ai.Found
		var run ai.Run
		if found, run, err = s.ai.client.Faces(ctx, j.model.ID, jpeg); err == nil {
			faces := make([]ai.Face, 0, len(found))
			for _, f := range found {
				id, err := ulid.New(now, nil)
				if err != nil {
					return err
				}
				faces = append(faces, ai.Face{ID: id, MemoryID: j.mem.ID, Box: f.Box, Score: f.Score, Vector: f.Vector})
			}
			// Asked again after the wait: a member who has just switched
			// faces off must not get new ones stored.
			on, err := s.ai.store.FaceMembers(ctx)
			if err != nil {
				return err
			}
			if !wantsFaces(j.mem, on) {
				return nil
			}
			return s.ai.store.PutFaces(ctx, j.mem.ID, j.mem.SHA256, j.model.ID, faces, run, now)
		}
	}
	if ai.AboutPicture(err) {
		s.log.Warn("ai: a picture can't be read", "id", j.mem.ID, "model", j.model.ID, "err", err)
		return s.ai.store.PutFailed(ctx, j.mem.ID, j.mem.SHA256, j.task, j.model.ID, j.model.Version, j.tried+1, now)
	}
	return err
}

// runDrafts writes every title somebody is waiting for. Those of the model
// that has just been used go first: loading a large one takes longer than
// writing a title.
func (s *server) runDrafts(ctx context.Context) {
	loaded := ""
	for ctx.Err() == nil {
		s.ai.mu.Lock()
		if len(s.ai.drafts) == 0 {
			s.ai.mu.Unlock()
			return
		}
		job := s.ai.drafts[max(0, slices.IndexFunc(s.ai.drafts, func(j *draftJob) bool { return j.draft.Model == loaded }))]
		loaded = job.draft.Model
		job.draft.State = ai.DraftRunning
		s.ai.mu.Unlock()

		d := *job.draft
		jpeg, err := os.ReadFile(s.opts.Root.Abs(path.Join(job.dir, sidecar.PosterFile)))
		if err == nil {
			var w ai.Words
			job.req.Image = jpeg
			if w, err = s.ai.client.Describe(ctx, job.req); err == nil {
				d.Words, d.State = &w, ai.DraftOpen
			}
		}
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			d.State, d.Error = ai.DraftFailed, draftProblem(err)
			s.log.Warn("ai: no title drafted", "id", d.MemoryID, "model", d.Model, "err", err)
		}
		if err := s.ai.store.PutDraft(ctx, &d); err != nil {
			s.log.Error("ai: storing a draft failed", "err", err)
		}
		s.ai.mu.Lock()
		s.ai.drafts = slices.DeleteFunc(s.ai.drafts, func(x *draftJob) bool { return x == job })
		s.ai.mu.Unlock()
	}
}

// draftProblem is what the app shows; the service's messages are for people.
func draftProblem(err error) string {
	var se *ai.ServiceError
	switch {
	case errors.Is(err, ai.ErrUnreachable):
		return "The processing service can't be reached."
	case errors.As(err, &se) && se.Message != "":
		return strings.ToUpper(se.Message[:1]) + se.Message[1:]
	}
	return "Something went wrong."
}
