package admin

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/V1ct0reo/qmember/server/internal/auth"
	"github.com/V1ct0reo/qmember/server/internal/ingest"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/uploads"
)

// Limits of the finalise body (api.md §3.4).
const (
	MaxTitleLen = 200
	MaxNoteLen  = 4000

	maxFinaliseGroups = 20
)

// MemoryObject is the memory as the API shows it (api.md §3.6): the
// sidecar's fields under the same names, plus backed_up_at and paths. The
// sidecar internals (schema, original_file, probed_container, derivative,
// print_batches) and unknown sidecar fields are not exposed.
type MemoryObject struct {
	ID                  string            `json:"id"`
	Slug                string            `json:"slug"`
	Kind                string            `json:"kind"`
	ContentType         string            `json:"content_type"`
	Title               string            `json:"title"`
	TitleOrigin         *sidecar.Origin   `json:"title_origin,omitempty"`
	Note                string            `json:"note,omitempty"`
	NoteBy              string            `json:"note_by,omitempty"`
	RecordedAt          *string           `json:"recorded_at"`
	RecordedAtPrecision string            `json:"recorded_at_precision"`
	DateLabel           string            `json:"date_label,omitempty"`
	People              []string          `json:"people,omitempty"`
	Tags                []string          `json:"tags,omitempty"`
	Place               string            `json:"place,omitempty"`
	Source              string            `json:"source,omitempty"`
	OwnerNote           string            `json:"owner_note,omitempty"`
	DurationSeconds     *float64          `json:"duration_seconds,omitempty"`
	SizeBytes           int64             `json:"size_bytes"`
	SHA256              string            `json:"sha256"`
	OriginalFilename    string            `json:"original_filename,omitempty"`
	IngestedAt          string            `json:"ingested_at"`
	UploadedBy          string            `json:"uploaded_by"`
	AlsoUploadedBy      []string          `json:"also_uploaded_by,omitempty"`
	Groups              []string          `json:"groups"`
	LinkState           sidecar.LinkState `json:"link_state"`
	// Poster is null while there is no still picture (api.md §3.13).
	Poster *PosterObject `json:"poster"`
	// BackedUpAt is always null until backups exist (M3).
	BackedUpAt *string     `json:"backed_up_at"`
	Paths      MemoryPaths `json:"paths"`
}

// PosterObject is the original's size as shown (api.md §3.6).
type PosterObject struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// MemoryPaths are the viewer paths of a memory, relative to
// viewer_base_url (api.md §3.7).
type MemoryPaths struct {
	Page     string `json:"page"`
	Media    string `json:"media"`
	Original string `json:"original"`
	Poster   string `json:"poster,omitempty"`
	Thumb    string `json:"thumb,omitempty"`
}

// MemoryResponse is the body of finalise's 200 and 201.
type MemoryResponse struct {
	Memory MemoryObject `json:"memory"`
}

// MemoryList is the body of GET /api/v1/memories.
type MemoryList struct {
	Count    int            `json:"count"`
	Memories []MemoryObject `json:"memories"`
}

func memoryObject(m *sidecar.Memory) MemoryObject {
	groups := m.Groups
	if groups == nil {
		groups = []string{}
	}
	page := "/m/" + m.Slug
	o := MemoryObject{
		ID: m.ID, Slug: m.Slug, Kind: m.Kind, ContentType: m.ContentType,
		Title: m.Title, TitleOrigin: m.TitleOrigin, Note: m.Note, NoteBy: m.NoteBy, Tags: m.Tags,
		RecordedAt: m.RecordedAt, RecordedAtPrecision: m.RecordedAtPrecision,
		DateLabel: m.DateLabel, People: m.People, Place: m.Place, Source: m.Source, OwnerNote: m.OwnerNote,
		DurationSeconds: m.DurationSeconds, SizeBytes: m.SizeBytes, SHA256: m.SHA256,
		OriginalFilename: m.OriginalFilename, IngestedAt: m.IngestedAt, UploadedBy: m.UploadedBy,
		AlsoUploadedBy: m.AlsoUploadedBy, Groups: groups, LinkState: m.LinkState,
		Paths: MemoryPaths{Page: page, Media: page + "/media", Original: page + "/original"},
	}
	if m.HasPoster() {
		o.Poster = &PosterObject{Width: m.Poster.Width, Height: m.Poster.Height}
		o.Paths.Poster, o.Paths.Thumb = page+"/"+sidecar.PosterFile, page+"/"+sidecar.ThumbFile
	}
	return o
}

func (s *server) routeMemories() {
	s.handleDevice("GET /api/v1/memories", s.listMemories)
	s.handleDevice("POST /api/v1/memories", s.finalise)
	s.mux.HandleFunc("/api/v1/memories", methodNotAllowed("GET, HEAD, POST"))
	s.handleDevice("PATCH /api/v1/memories/{id}", s.patchMemory)
	s.mux.HandleFunc("/api/v1/memories/{id}", methodNotAllowed("PATCH"))
}

// listMemories serves GET /api/v1/memories (api.md §3.5): every memory the
// caller can see (§3.9), removed ones included, ordered by id, from the
// index (the sidecars' cache; a sidecar change writes the sidecar first,
// the index second).
func (s *server) listMemories(w http.ResponseWriter, r *http.Request) {
	mem, _ := MemberFrom(r.Context())
	v, err := s.viewFor(r.Context(), mem)
	if err != nil {
		s.log.Error("listing memories failed", "err", err)
		internalError(w)
		return
	}
	mems, err := s.opts.Index.List(r.Context())
	if err != nil {
		s.log.Error("listing memories failed", "err", err)
		internalError(w)
		return
	}
	out := MemoryList{Memories: make([]MemoryObject, 0, len(mems))}
	for _, m := range mems {
		if v.memoryVisible(m) {
			out.Memories = append(out.Memories, v.object(m))
		}
	}
	out.Count = len(out.Memories)
	writeJSON(w, http.StatusOK, out)
}

type finaliseRequest struct {
	uploadID, sha256, title, note string
	// groups are the album IDs sent; finalise drops those the caller can't see.
	groups []string
}

// decodeFinalise validates the body (api.md §3.4 step 1). It writes the 400
// itself and returns ok == false.
func decodeFinalise(w http.ResponseWriter, r *http.Request) (finaliseRequest, bool) {
	var raw struct {
		UploadID json.RawMessage `json:"upload_id"`
		SHA256   json.RawMessage `json:"sha256"`
		Title    json.RawMessage `json:"title"`
		Note     json.RawMessage `json:"note"`
		Groups   json.RawMessage `json:"groups"`
	}
	var req finaliseRequest
	if !readJSON(w, r, &raw) {
		return req, false
	}
	str := func(m json.RawMessage, field string, required bool) (string, bool) {
		var v string
		if len(m) == 0 || string(m) == "null" {
			if required {
				invalidRequest(w, field+" is required.", field)
				return "", false
			}
			return "", true
		}
		if json.Unmarshal(m, &v) != nil {
			invalidRequest(w, field+" must be a string.", field)
			return "", false
		}
		return v, true
	}
	var ok bool
	if req.uploadID, ok = str(raw.UploadID, "upload_id", true); !ok {
		return req, false
	}
	if req.uploadID == "" || len(req.uploadID) > 256 {
		invalidRequest(w, "upload_id must be the ID from the upload's Location.", "upload_id")
		return req, false
	}
	if req.sha256, ok = str(raw.SHA256, "sha256", true); !ok {
		return req, false
	}
	req.sha256 = strings.ToLower(req.sha256)
	if _, err := hex.DecodeString(req.sha256); err != nil || len(req.sha256) != 64 {
		invalidRequest(w, "sha256 must be 64 hexadecimal characters.", "sha256")
		return req, false
	}
	if req.title, ok = str(raw.Title, "title", false); !ok {
		return req, false
	}
	req.title = cleanText(req.title)
	if utf8.RuneCountInString(req.title) > MaxTitleLen {
		invalidRequest(w, "title has more than 200 characters.", "title")
		return req, false
	}
	if req.note, ok = str(raw.Note, "note", false); !ok {
		return req, false
	}
	req.note = cleanNote(req.note)
	if utf8.RuneCountInString(req.note) > MaxNoteLen {
		invalidRequest(w, "note has more than 4000 characters.", "note")
		return req, false
	}
	if present(raw.Groups) && (json.Unmarshal(raw.Groups, &req.groups) != nil || len(req.groups) > maxFinaliseGroups) {
		invalidRequest(w, "groups must be an array of at most 20 album IDs.", "groups")
		return req, false
	}
	return req, true
}

// cleanNote is cleanText for multi-line text: line breaks and tabs stay
// (CRLF becomes LF), other control and bidirectional-override characters go.
func cleanNote(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case unicode.IsControl(r):
			return -1
		case r == '‎' || r == '‏' || (r >= '‪' && r <= '‮') || (r >= '⁦' && r <= '⁩'):
			return -1
		}
		return r
	}, s))
}

// uploadLockWait bounds how long finalise waits for a running HEAD or
// DELETE of the upload to finish.
const uploadLockWait = 20 * time.Second

// finalise serves POST /api/v1/memories (api.md §3.4), in the contract's
// order: validate; idempotency by sha256; find the upload; complete?; hash;
// type gate; ingest; 201. Everything from the idempotency check to the move
// into media/ runs under the sha256's lock, so a retry that arrives while
// the first request still runs waits for it and then gets 200.
func (s *server) finalise(w http.ResponseWriter, r *http.Request) {
	req, ok := decodeFinalise(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	dev, _ := DeviceFrom(ctx)
	mem, _ := MemberFrom(ctx)

	// The albums the memory goes into (§3.10): the caller will be one of its
	// uploaders either way, so seeing the album is all that is left to
	// check. An ID that names none they can see is ignored, so an album that
	// went away never blocks an upload.
	v, ok := s.callerView(w, r)
	if !ok {
		return
	}
	var groups []string
	for _, id := range req.groups {
		if g := v.groups[id]; g != nil && v.albumVisible(g) && !slices.Contains(groups, id) {
			groups = append(groups, id)
		}
	}

	defer s.ingest.Lock(req.sha256)()

	// 2. Idempotency: the archive has these bytes already. A member who
	// isn't one of its uploaders becomes one (ADR 0023 §6).
	if m, found, err := s.ingest.Existing(ctx, req.sha256); err != nil {
		s.log.Error("finalise: idempotency check failed", "err", err)
		internalError(w)
		return
	} else if found {
		s.dropDuplicateUpload(ctx, dev, req)
		s.answerExisting(w, r, m, mem, groups)
		return
	}

	// 3, 4. The upload, this device's, complete. Checked before taking
	// tusd's lock: asking for it would stop a PATCH that is still running.
	u, ok := s.ownUpload(ctx, w, dev, req.uploadID)
	if !ok {
		return
	}
	lctx, cancel := context.WithTimeout(ctx, uploadLockWait)
	unlock, err := s.uploads.Lock(lctx, u.ID)
	cancel()
	if err != nil {
		s.log.Error("finalise: the upload stayed locked", "upload", u.ID, "err", err)
		internalError(w)
		return
	}
	defer unlock()
	// Again under the lock: a DELETE may have run in between.
	if u, ok = s.ownUpload(ctx, w, dev, req.uploadID); !ok {
		return
	}
	if u.MetaErr != nil {
		s.log.Error("finalise: the upload's stored metadata is invalid", "upload", u.ID, "err", u.MetaErr)
		internalError(w)
		return
	}

	// 5. The body's sha256 must be the declared one.
	if u.Meta.SHA256 != req.sha256 {
		received, _, err := ingest.HashFile(s.uploads.Path(u.ID))
		if err != nil {
			s.log.Error("finalise: hashing the upload failed", "upload", u.ID, "err", err)
			internalError(w)
			return
		}
		declared := req.sha256
		if received == declared {
			declared = u.Meta.SHA256 // the creation's declaration is the wrong one
		}
		s.deleteUpload(u.ID)
		hashMismatch(w, declared, received)
		return
	}

	// 5–7. Hash of the received bytes, type gate, ingest (ADR 0005 order).
	// It runs to the end even if the client goes away meanwhile, which for
	// a large file it may well do (a timeout): its retry waits on the
	// sha256's lock and then gets 200 with this memory (api.md §3.4).
	res, err := s.ingest.IngestLocked(context.WithoutCancel(ctx), ingest.Request{
		Path:             s.uploads.Path(u.ID),
		DeclaredSHA256:   req.sha256,
		RecordedAt:       u.Meta.RecordedAt,
		Precision:        u.Meta.Precision,
		OriginalFilename: u.Meta.Filename,
		Title:            req.title,
		Note:             req.note,
		UploadedBy:       mem.Handle,
		Groups:           groups,
	})
	var hm *ingest.HashMismatchError
	var ue *ingest.UnsupportedError
	switch {
	case errors.As(err, &hm):
		s.deleteUpload(u.ID)
		hashMismatch(w, hm.Declared, hm.Received)
		return
	case errors.As(err, &ue):
		s.deleteUpload(u.ID)
		WriteError(w, http.StatusUnprocessableEntity, "unsupported_media", "This file type is not accepted.",
			map[string]any{"reason": ue.Reason})
		return
	case err != nil:
		// Ingest put the file back where it was, so the upload is kept for
		// the retry. Except when it couldn't: then the bytes are in media/
		// without a sidecar (verify: no_sidecar), what is left of the
		// upload is its .info, and the retry gets 404 and uploads afresh.
		kept := "the upload is kept"
		if errors.Is(err, ingest.ErrUploadConsumed) {
			kept = "the upload is lost; its bytes are in media/ without a sidecar"
			s.deleteUpload(u.ID)
		}
		if errors.Is(err, syscall.ENOSPC) {
			avail, _ := s.opts.Root.AvailableBytes(s.opts.Config.MinFreeBytes())
			s.log.Error("finalise: the disk is full; "+kept, "upload", u.ID, "err", err)
			WriteError(w, http.StatusInsufficientStorage, "insufficient_storage",
				"The server's disk filled up; retry later.", map[string]any{"available_bytes": avail})
			return
		}
		s.log.Error("finalise failed; "+kept, "upload", u.ID, "err", err)
		internalError(w)
		return
	}

	// The bytes are in media/ now (or were there already); what is left of
	// the upload is its .info file.
	s.deleteUpload(u.ID)
	if res.IndexErr != nil {
		// The memory exists, but the list and the viewer can't see it
		// without its index row (api.md §3.5: every memory). Not a 201,
		// then: the client retries, the idempotency check finds the memory
		// in the sidecars, writes its row and answers 200.
		s.log.Error("finalise: memory created, but the index was not updated; a retry repairs it",
			"id", res.Memory.ID, "device", dev.ID, "err", res.IndexErr)
		internalError(w)
		return
	}
	if !res.Created {
		s.answerExisting(w, r, res.Memory, mem, groups)
		return
	}
	s.log.Info("memory created", "id", res.Memory.ID, "device", dev.ID)
	s.wakePosters()
	// The answer is written even if the client has gone (api.md §3.4).
	v, err = s.viewFor(context.WithoutCancel(ctx), mem)
	if err != nil {
		s.log.Error("finalise: memory created, reading the albums failed", "id", res.Memory.ID, "err", err)
		internalError(w)
		return
	}
	writeJSON(w, http.StatusCreated, MemoryResponse{Memory: v.object(res.Memory)})
}

// answerExisting is finalise's 200 for bytes the archive already holds
// (api.md §3.4 step 2): the caller's member is added to also_uploaded_by
// unless they are an uploader already, so the memory is visible to them, and
// it is put into the albums the request named.
func (s *server) answerExisting(w http.ResponseWriter, r *http.Request, m *sidecar.Memory, mem auth.Member, groups []string) {
	ctx := context.WithoutCancel(r.Context())
	if !m.UploadedByHandle(mem.Handle) || len(groups) > 0 {
		updated, err := s.updateMemory(ctx, m.Dir(), func(m *sidecar.Memory) bool {
			changed := false
			if !m.UploadedByHandle(mem.Handle) {
				m.AlsoUploadedBy, changed = append(m.AlsoUploadedBy, mem.Handle), true
				s.log.Info("memory has a further uploader", "id", m.ID, "member", mem.Handle)
			}
			for _, id := range groups {
				if !m.InGroup(id) {
					m.Groups, changed = append(m.Groups, id), true
				}
			}
			return changed
		})
		if err != nil {
			s.log.Error("finalise: adding a further uploader or its albums failed", "id", m.ID, "member", mem.Handle, "err", err)
			internalError(w)
			return
		}
		m = updated
	}
	v, err := s.viewFor(ctx, mem)
	if err != nil {
		s.log.Error("finalise: reading the albums failed", "err", err)
		internalError(w)
		return
	}
	writeJSON(w, http.StatusOK, MemoryResponse{Memory: v.object(m)})
}

// ownUpload finds the device's upload and checks that it is complete (api.md
// §3.4 steps 3 and 4), writing the 404 or 409 itself.
func (s *server) ownUpload(ctx context.Context, w http.ResponseWriter, dev auth.Device, id string) (*uploads.Upload, bool) {
	u, err := s.uploads.Get(ctx, id)
	switch {
	case errors.Is(err, uploads.ErrNotFound):
		uploadNotFound(w)
		return nil, false
	case err != nil:
		s.log.Error("finalise: reading the upload failed", "upload", id, "err", err)
		internalError(w)
		return nil, false
	case u.Device != dev.ID:
		uploadNotFound(w)
		return nil, false
	case !u.Complete():
		WriteError(w, http.StatusConflict, "upload_incomplete", "Not all bytes have arrived; resume the upload.",
			map[string]any{"offset": u.Offset, "length": u.Size})
		return nil, false
	}
	return u, true
}

// dropDuplicateUpload deletes the request's upload when the memory exists
// already and it is a complete upload of this device with the same
// declared hash (api.md §3.4 step 2). Anything else is left alone.
func (s *server) dropDuplicateUpload(ctx context.Context, dev auth.Device, req finaliseRequest) {
	u, err := s.uploads.Get(ctx, req.uploadID)
	if err != nil || u.Device != dev.ID || !u.Complete() || u.MetaErr != nil || u.Meta.SHA256 != req.sha256 {
		return
	}
	lctx, cancel := context.WithTimeout(ctx, uploadLockWait)
	defer cancel()
	unlock, err := s.uploads.Lock(lctx, u.ID)
	if err != nil {
		return
	}
	defer unlock()
	s.deleteUpload(u.ID)
}

func (s *server) deleteUpload(id string) {
	if err := s.uploads.Delete(id); err != nil {
		s.log.Warn("deleting an upload failed; the sweep will retry", "upload", id, "err", err)
	}
}

func hashMismatch(w http.ResponseWriter, declared, received string) {
	WriteError(w, http.StatusUnprocessableEntity, "hash_mismatch",
		"SHA-256 of the received bytes does not match the declared value.",
		map[string]any{"declared": declared, "received": received})
}
