package ai

import (
	"container/heap"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"sync"
	"time"
)

// Task is one task's switch and models.
type Task struct {
	On    bool   `json:"on"`
	Model string `json:"model"`
	// Compare are models that look at everything as well, to be compared.
	Compare []string `json:"compare"`
}

// Models are the models that look at every picture: the one in use first.
func (t Task) Models() []string {
	if !t.On {
		return nil
	}
	out := []string{t.Model}
	for _, m := range t.Compare {
		if m != t.Model {
			out = append(out, m)
		}
	}
	return out
}

// Settings are the owner's (api.md §3.17). Everything is off at first.
type Settings struct {
	Embed    Task `json:"embed"`
	Faces    Task `json:"faces"`
	Describe Task `json:"describe"`
	// Language is what titles are drafted in: "en" or "de".
	Language string `json:"language"`
}

// DefaultSettings: nothing is processed until the owner says so.
func DefaultSettings() Settings {
	return Settings{
		Embed:    Task{Model: "siglip2-base", Compare: []string{}},
		Faces:    Task{Model: "yunet-sface", Compare: []string{}},
		Describe: Task{Model: "qwen3.5-4b", Compare: []string{}},
		Language: "en",
	}
}

// Draft states (ADR 0026 §5). waiting and running are never stored.
const (
	DraftWaiting   = "waiting"
	DraftRunning   = "running"
	DraftOpen      = "open"
	DraftAccepted  = "accepted"
	DraftChanged   = "changed"
	DraftDismissed = "dismissed"
	DraftFailed    = "failed"
)

// Draft is a drafted title with everything that says how it was made.
type Draft struct {
	ID       string `json:"id"`
	MemoryID string `json:"memory_id"`
	Model    string `json:"model"`
	State    string `json:"state"`
	Language string `json:"language"`
	// Longest is the picture's longer side as the model saw it.
	Longest int `json:"longest"`
	// FactsUsed: the model was told the date, people, place and albums.
	FactsUsed bool   `json:"facts_used"`
	AskedAt   string `json:"asked_at"`
	*Words
	// Error says why there is no title.
	Error     string `json:"error,omitempty"`
	DecidedBy string `json:"decided_by,omitempty"`
}

// Stat is how a model has done here so far.
type Stat struct {
	Done     int `json:"done"`
	Failed   int `json:"failed"`
	MedianMS int `json:"median_ms"`
	// Drafts and Picked: how many titles it drafted, and how many of them
	// somebody took (as they were, or changed).
	Drafts int `json:"drafts"`
	Picked int `json:"picked"`
}

// points are one model's vectors in memory, in one block, because a search
// compares all of them.
type points struct {
	dim  int
	ids  []string
	at   map[string]int
	data []float32
}

func (p *points) put(id string, v []float32) {
	if p.dim != len(v) {
		if len(p.ids) > 0 {
			return // another version of the model; the caller has cleared the old ones
		}
		p.dim = len(v)
	}
	if i, ok := p.at[id]; ok {
		copy(p.data[i*p.dim:], v)
		return
	}
	p.at[id] = len(p.ids)
	p.ids = append(p.ids, id)
	p.data = append(p.data, v...)
}

// Store keeps what the models found, in the qmember database.
type Store struct {
	db *sql.DB

	mu     sync.RWMutex
	points map[string]*points           // by model
	faces  map[string]map[string][]Face // by model, then memory
}

// NewStore returns the store in db (migration 0005).
func NewStore(db *sql.DB) *Store {
	return &Store{db: db, points: map[string]*points{}, faces: map[string]map[string][]Face{}}
}

// Settings returns the owner's settings, or the defaults.
func (s *Store) Settings(ctx context.Context) (Settings, error) {
	out := DefaultSettings()
	var js string
	err := s.db.QueryRowContext(ctx, "SELECT settings FROM ai_settings WHERE id = 1").Scan(&js)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	return out, json.Unmarshal([]byte(js), &out)
}

// SaveSettings replaces the settings.
func (s *Store) SaveSettings(ctx context.Context, set Settings, now time.Time) error {
	b, err := json.Marshal(set)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `INSERT INTO ai_settings (id, settings, updated_at) VALUES (1, ?, ?)
		ON CONFLICT (id) DO UPDATE SET settings = excluded.settings, updated_at = excluded.updated_at`, string(b), now.Unix())
	return err
}

// FaceMembers are the members who want faces found in what they uploaded.
func (s *Store) FaceMembers(ctx context.Context) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT member FROM ai_members WHERE faces = 1")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return nil, err
		}
		out[m] = true
	}
	return out, rows.Err()
}

// SetFaceMember records a member's own choice.
func (s *Store) SetFaceMember(ctx context.Context, member string, on bool) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO ai_members (member, faces) VALUES (?, ?)
		ON CONFLICT (member) DO UPDATE SET faces = excluded.faces`, member, on)
	return err
}

// Result is the state of one memory with one model.
type Result struct {
	Version, SHA256, Status string
	Attempts                int
}

// Results are all results of a model, by memory.
func (s *Store) Results(ctx context.Context, task, model string) (map[string]Result, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT memory_id, version, sha256, status, attempts FROM ai_results WHERE task = ? AND model = ?", task, model)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]Result{}
	for rows.Next() {
		var id string
		var r Result
		if err := rows.Scan(&id, &r.Version, &r.SHA256, &r.Status, &r.Attempts); err != nil {
			return nil, err
		}
		out[id] = r
	}
	return out, rows.Err()
}

type execer interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
}

func putResult(ctx context.Context, e execer, memoryID, sha, task, model, status string, attempts int, vector []byte, run Run, now time.Time) error {
	_, err := e.ExecContext(ctx, `INSERT OR REPLACE INTO ai_results
		(memory_id, task, model, version, sha256, status, attempts, vector, device, ms, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		memoryID, task, model, run.Version, sha, status, attempts, vector, run.Device, run.MS, now.Unix())
	return err
}

// PutFailed notes that a model could not read a memory's picture.
func (s *Store) PutFailed(ctx context.Context, memoryID, sha, task, model, version string, attempts int, now time.Time) error {
	return putResult(ctx, s.db, memoryID, sha, task, model, "failed", attempts, nil, Run{Version: version}, now)
}

// PutPoint stores a picture's point.
func (s *Store) PutPoint(ctx context.Context, memoryID, sha, model string, v []float32, run Run, now time.Time) error {
	p, err := s.pointsOf(ctx, model)
	if err != nil {
		return err
	}
	if err := putResult(ctx, s.db, memoryID, sha, TaskEmbed, model, "done", 1, encodeVector(v), run, now); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p.put(memoryID, v)
	return nil
}

// Drop forgets what other versions of a model found: their numbers can't be
// compared with the new ones.
func (s *Store) Drop(ctx context.Context, task, model, keepVersion string) error {
	res, err := s.db.ExecContext(ctx, "DELETE FROM ai_results WHERE task = ? AND model = ? AND version <> ?", task, model, keepVersion)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	if task == TaskFaces {
		_, err = s.db.ExecContext(ctx, `DELETE FROM ai_faces WHERE model = ? AND memory_id NOT IN
			(SELECT memory_id FROM ai_results WHERE task = 'faces' AND model = ?)`, model, model)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.points, model)
	delete(s.faces, model)
	return err
}

func (s *Store) pointsOf(ctx context.Context, model string) (*points, error) {
	s.mu.RLock()
	p := s.points[model]
	s.mu.RUnlock()
	if p != nil {
		return p, nil
	}
	rows, err := s.db.QueryContext(ctx, "SELECT memory_id, vector FROM ai_results WHERE task = 'embed' AND model = ? AND status = 'done' ORDER BY memory_id", model)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	p = &points{at: map[string]int{}}
	for rows.Next() {
		var id string
		var b []byte
		if err := rows.Scan(&id, &b); err != nil {
			return nil, err
		}
		v, err := decodeVector(b)
		if err != nil {
			return nil, fmt.Errorf("%s of %s: %w", model, id, err)
		}
		p.put(id, v)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if had := s.points[model]; had != nil {
		return had, nil // somebody was quicker, and may have added to it
	}
	s.points[model] = p
	return p, nil
}

// Point is a memory's point, if the model has seen it.
func (s *Store) Point(ctx context.Context, model, memoryID string) ([]float32, bool, error) {
	p, err := s.pointsOf(ctx, model)
	if err != nil {
		return nil, false, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	i, ok := p.at[memoryID]
	if !ok {
		return nil, false, nil
	}
	return append([]float32{}, p.data[i*p.dim:(i+1)*p.dim]...), true, nil
}

// Hit is a memory and how well it fits.
type Hit struct {
	MemoryID string  `json:"memory_id"`
	Score    float64 `json:"score"`
}

type worstFirst []Hit

func (h worstFirst) Len() int           { return len(h) }
func (h worstFirst) Less(i, j int) bool { return h[i].Score < h[j].Score }
func (h worstFirst) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *worstFirst) Push(x any)        { *h = append(*h, x.(Hit)) }
func (h *worstFirst) Pop() any {
	old := *h
	x := old[len(old)-1]
	*h = old[:len(old)-1]
	return x
}

// Search returns the memories closest to v that the caller may see, the
// best first, how many were compared, and their mean score: what a picture
// that has nothing to do with v is about as close as.
func (s *Store) Search(ctx context.Context, model string, v []float32, limit int, visible func(id string) bool) (hits []Hit, compared int, mean float64, err error) {
	p, err := s.pointsOf(ctx, model)
	if err != nil {
		return nil, 0, 0, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	best, seen, sum := worstFirst{}, 0, 0.0
	if p.dim != len(v) {
		return best, 0, 0, nil
	}
	for i, id := range p.ids {
		if !visible(id) {
			continue
		}
		seen++
		score := float64(dot(v, p.data[i*p.dim:(i+1)*p.dim]))
		sum += score
		if len(best) < limit {
			heap.Push(&best, Hit{id, score})
		} else if limit > 0 && score > best[0].Score {
			best[0] = Hit{id, score}
			heap.Fix(&best, 0)
		}
	}
	sort.Slice(best, func(i, j int) bool {
		if best[i].Score != best[j].Score {
			return best[i].Score > best[j].Score
		}
		return best[i].MemoryID > best[j].MemoryID
	})
	if seen > 0 {
		mean = sum / float64(seen)
	}
	return best, seen, mean, nil
}

// PutFaces replaces the faces a model found in a memory.
func (s *Store) PutFaces(ctx context.Context, memoryID, sha, model string, faces []Face, run Run, now time.Time) error {
	if _, err := s.facesOf(ctx, model); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, "DELETE FROM ai_faces WHERE model = ? AND memory_id = ?", model, memoryID); err != nil {
		return err
	}
	for _, f := range faces {
		if _, err := tx.ExecContext(ctx, "INSERT INTO ai_faces (id, memory_id, model, x, y, w, h, score, vector) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)",
			f.ID, memoryID, model, f.Box[0], f.Box[1], f.Box[2], f.Box[3], f.Score, encodeVector(f.Vector)); err != nil {
			return err
		}
	}
	if err := putResult(ctx, tx, memoryID, sha, TaskFaces, model, "done", 1, nil, run, now); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if m := s.faces[model]; m != nil {
		m[memoryID] = faces
	}
	return nil
}

// ForgetFaces deletes every face in these memories, of all models: their
// uploader doesn't want them found.
func (s *Store) ForgetFaces(ctx context.Context, memoryIDs []string) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, id := range memoryIDs {
		if _, err := tx.ExecContext(ctx, "DELETE FROM ai_faces WHERE memory_id = ?", id); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM ai_results WHERE memory_id = ? AND task = 'faces'", id); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, m := range s.faces {
		for _, id := range memoryIDs {
			delete(m, id)
		}
	}
	return nil
}

func (s *Store) facesOf(ctx context.Context, model string) (map[string][]Face, error) {
	s.mu.RLock()
	m := s.faces[model]
	s.mu.RUnlock()
	if m != nil {
		return m, nil
	}
	rows, err := s.db.QueryContext(ctx, "SELECT id, memory_id, x, y, w, h, score, vector FROM ai_faces WHERE model = ? ORDER BY id", model)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m = map[string][]Face{}
	for rows.Next() {
		var f Face
		var b []byte
		if err := rows.Scan(&f.ID, &f.MemoryID, &f.Box[0], &f.Box[1], &f.Box[2], &f.Box[3], &f.Score, &b); err != nil {
			return nil, err
		}
		if f.Vector, err = decodeVector(b); err != nil {
			return nil, err
		}
		m[f.MemoryID] = append(m[f.MemoryID], f)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if had := s.faces[model]; had != nil {
		return had, nil
	}
	s.faces[model] = m
	return m, nil
}

// Faces returns a model's faces in the memories the caller may see, ordered
// by ID. The vectors are shared and must not be changed.
func (s *Store) Faces(ctx context.Context, model string, visible func(memoryID string) bool) ([]Face, error) {
	m, err := s.facesOf(ctx, model)
	if err != nil {
		return nil, err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []Face{}
	for id, fs := range m {
		if visible(id) {
			out = append(out, fs...)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// PutDraft stores a finished draft.
func (s *Store) PutDraft(ctx context.Context, d *Draft) error {
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, "INSERT INTO ai_drafts (id, memory_id, model, draft, state) VALUES (?, ?, ?, ?, ?)", d.ID, d.MemoryID, d.Model, string(b), d.State)
	return err
}

// Drafts are a memory's drafts, the newest first.
func (s *Store) Drafts(ctx context.Context, memoryID string) ([]*Draft, error) {
	rows, err := s.db.QueryContext(ctx, "SELECT draft, state, COALESCE(decided_by, '') FROM ai_drafts WHERE memory_id = ? ORDER BY id DESC", memoryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Draft{}
	for rows.Next() {
		var js string
		var d Draft
		if err := rows.Scan(&js, &d.State, &d.DecidedBy); err != nil {
			return nil, err
		}
		state, by := d.State, d.DecidedBy
		if err := json.Unmarshal([]byte(js), &d); err != nil {
			return nil, err
		}
		d.State, d.DecidedBy = state, by
		out = append(out, &d)
	}
	return out, rows.Err()
}

// Decide records what became of a draft.
func (s *Store) Decide(ctx context.Context, id, state, by string, now time.Time) error {
	_, err := s.db.ExecContext(ctx, "UPDATE ai_drafts SET state = ?, decided_by = ?, decided_at = ? WHERE id = ?", state, by, now.Unix(), id)
	return err
}

// Stats says how each model has done, by task and model.
func (s *Store) Stats(ctx context.Context) (map[[2]string]Stat, error) {
	out := map[[2]string]Stat{}
	times := map[[2]string][]int{}
	scan := func(query string, each func(rows *sql.Rows) error) error {
		rows, err := s.db.QueryContext(ctx, query)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if err := each(rows); err != nil {
				return err
			}
		}
		return rows.Err()
	}
	err := scan("SELECT task, model, status, ms FROM ai_results", func(rows *sql.Rows) error {
		var k [2]string
		var status string
		var ms int
		if err := rows.Scan(&k[0], &k[1], &status, &ms); err != nil {
			return err
		}
		st := out[k]
		if status == "done" {
			st.Done++
			times[k] = append(times[k], ms)
		} else {
			st.Failed++
		}
		out[k] = st
		return nil
	})
	if err != nil {
		return nil, err
	}
	err = scan("SELECT model, state, COALESCE(json_extract(draft, '$.ms'), 0) FROM ai_drafts", func(rows *sql.Rows) error {
		k := [2]string{TaskDescribe}
		var state string
		var ms int
		if err := rows.Scan(&k[1], &state, &ms); err != nil {
			return err
		}
		st := out[k]
		switch state {
		case DraftFailed:
			st.Failed++
		default:
			st.Drafts++
			times[k] = append(times[k], ms)
			if state == DraftAccepted || state == DraftChanged {
				st.Picked++
			}
		}
		out[k] = st
		return nil
	})
	if err != nil {
		return nil, err
	}
	for k, t := range times {
		sort.Ints(t)
		st := out[k]
		st.MedianMS = t[len(t)/2]
		out[k] = st
	}
	return out, nil
}
