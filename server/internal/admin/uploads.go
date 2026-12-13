package admin

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"time"

	xslog "golang.org/x/exp/slog"

	"github.com/tus/tusd/v2/pkg/handler"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/uploads"
)

// uploadsPath is the tus endpoint (api.md §3.3).
const uploadsPath = "/api/v1/uploads"

// tusExtensions are the extensions qmember serves and advertises: creation
// and termination (api.md §3.3). creation-with-upload, concatenation,
// creation-defer-length and checksum are not part of the contract.
const tusExtensions = "creation,termination"

// newTus embeds tusd as a library (ADR 0008) over the store's composer.
// tusd sees only requests qmember has authenticated and checked: creation
// with validated metadata, and HEAD, PATCH and DELETE of an upload the
// requesting device owns.
func (s *server) newTus() (*handler.UnroutedHandler, error) {
	return handler.NewUnroutedHandler(handler.Config{
		StoreComposer:        s.uploads.Composer(),
		MaxSize:              s.opts.Config.MaxUploadBytes(),
		BasePath:             uploadsPath + "/",
		DisableDownload:      true,
		DisableConcatenation: true,
		// api.md §2.1: no CORS headers. tusd's default would answer any Origin.
		Cors:   &handler.CorsConfig{Disable: true},
		Logger: xslog.New(tusLogHandler{log: s.log}),
		// The owner and the validated metadata, from tusCreate.
		PreUploadCreateCallback: func(ev handler.HookEvent) (handler.HTTPResponse, handler.FileInfoChanges, error) {
			md, ok := ev.Context.Value(creationKey{}).(map[string]string)
			if !ok {
				return handler.HTTPResponse{}, handler.FileInfoChanges{}, errors.New("upload creation without qmember's checks")
			}
			return handler.HTTPResponse{}, handler.FileInfoChanges{MetaData: md}, nil
		},
	})
}

func (s *server) routeUploads() {
	s.mux.HandleFunc("OPTIONS "+uploadsPath, s.tusOptions)
	s.handleDevice("POST "+uploadsPath, s.tusCreate)
	s.mux.HandleFunc(uploadsPath, methodNotAllowed("OPTIONS, POST"))
	s.handleDevice("HEAD "+uploadsPath+"/{id}", s.tusOwned(s.tus.HeadFile))
	s.handleDevice("PATCH "+uploadsPath+"/{id}", s.tusOwned(s.tus.PatchFile))
	s.handleDevice("DELETE "+uploadsPath+"/{id}", s.tusOwned(s.tus.DelFile))
	s.mux.HandleFunc(uploadsPath+"/{id}", methodNotAllowed("HEAD, PATCH, DELETE"))
}

// tusOptions serves OPTIONS /api/v1/uploads, tus discovery, without auth.
func (s *server) tusOptions(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Tus-Resumable", "1.0.0")
	h.Set("Tus-Version", "1.0.0")
	h.Set("Tus-Extension", tusExtensions)
	h.Set("Tus-Max-Size", strconv.FormatInt(s.opts.Config.MaxUploadBytes(), 10))
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusNoContent)
}

// tusResumable answers 412 unless the request speaks tus 1.0.0 (api.md
// §3.3: every request but OPTIONS, HEAD included). Like tusd's own 412, the
// body is plain text; the app acts on the status.
func tusResumable(w http.ResponseWriter, r *http.Request) bool {
	if r.Header.Get("Tus-Resumable") == "1.0.0" {
		return true
	}
	h := w.Header()
	h.Set("Tus-Version", "1.0.0")
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusPreconditionFailed)
	w.Write([]byte("Tus-Resumable must be 1.0.0\n"))
	return false
}

type creationKey struct{}

// tusCreate serves POST /api/v1/uploads (api.md §3.3). Everything the
// contract checks is checked here, before tusd creates anything, and
// refused in the JSON shape: the tus version (412), the creation headers
// (400), Upload-Length against max_upload_bytes (413), Upload-Metadata
// (400 invalid_metadata) and the free-space guard against the declared
// length (507). Only then does tusd create the upload, with the validated
// metadata and the device as its owner.
func (s *server) tusCreate(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Tus-Resumable", "1.0.0")
	if !tusResumable(w, r) {
		return
	}
	switch {
	case r.Header.Get("Content-Type") == "application/offset+octet-stream":
		invalidRequest(w, "Creation takes no body: creation-with-upload is not supported.", "Content-Type")
		return
	case r.Header.Get("Upload-Defer-Length") != "":
		invalidRequest(w, "Upload-Length is required; deferred lengths are not supported.", "Upload-Defer-Length")
		return
	case r.Header.Get("Upload-Concat") != "":
		invalidRequest(w, "Concatenation is not supported.", "Upload-Concat")
		return
	}
	length, ok := uploadLength(r.Header.Values("Upload-Length"))
	if !ok {
		invalidRequest(w, "Upload-Length must be the file's size in bytes, at least 1.", "Upload-Length")
		return
	}
	if max := s.opts.Config.MaxUploadBytes(); length > max {
		WriteError(w, http.StatusRequestEntityTooLarge, "too_large", "The file is larger than this server accepts.",
			map[string]any{"max_upload_bytes": max})
		return
	}
	if len(r.Header.Values("Upload-Metadata")) > 1 {
		invalidMetadata(w, &uploads.MetadataError{Reason: "sent more than once"})
		return
	}
	pairs, merr := uploads.ParseHeader(r.Header.Get("Upload-Metadata"))
	if merr == nil {
		var md uploads.Metadata
		md, merr = uploads.FromMap(pairs)
		if merr == nil {
			s.createUpload(w, r, length, md)
			return
		}
	}
	invalidMetadata(w, merr)
}

func (s *server) createUpload(w http.ResponseWriter, r *http.Request, length int64, md uploads.Metadata) {
	err := s.opts.Root.CheckSpace(length, s.opts.Config.MinFreeBytes())
	var se *dataroot.SpaceError
	switch {
	case errors.As(err, &se):
		WriteError(w, http.StatusInsufficientStorage, "insufficient_storage",
			"The server has no room for this file; retry later.", map[string]any{"available_bytes": se.Available})
		return
	case err != nil:
		s.log.Error("free-space check failed", "err", err)
		internalError(w)
		return
	}
	dev, _ := DeviceFrom(r.Context())
	r2 := r.Clone(context.WithValue(r.Context(), creationKey{}, md.Stored(dev.ID)))
	r2.Header.Del("X-HTTP-Method-Override")
	s.tus.Middleware(http.HandlerFunc(s.tus.PostFile)).ServeHTTP(w, r2)
}

// uploadLength parses Upload-Length: exactly one value, decimal digits,
// at least 1.
func uploadLength(vals []string) (int64, bool) {
	if len(vals) != 1 || vals[0] == "" || len(vals[0]) > 19 {
		return 0, false
	}
	for _, c := range vals[0] {
		if c < '0' || c > '9' {
			return 0, false
		}
	}
	n, err := strconv.ParseInt(vals[0], 10, 64)
	return n, err == nil && n >= 1
}

func invalidMetadata(w http.ResponseWriter, e *uploads.MetadataError) {
	var details map[string]any
	if e.Key != "" {
		details = map[string]any{"key": e.Key}
	}
	WriteError(w, http.StatusBadRequest, "invalid_metadata", e.Error()+".", details)
}

// uploadNotFound is the one answer for an upload that is unknown, expired,
// cancelled, already finalised or another device's (api.md §3.3, §3.4).
func uploadNotFound(w http.ResponseWriter) {
	WriteError(w, http.StatusNotFound, "upload_not_found", "No such upload; create a new one.", nil)
}

// tusOwned runs a tusd operation (HEAD, PATCH, DELETE) on
// /api/v1/uploads/{id} for the device that owns the upload. Every other
// case, a malformed ID included, gets the same 404 from qmember before
// tusd sees the request; tusd then gets the bare ID as its path.
func (s *server) tusOwned(op http.HandlerFunc) http.HandlerFunc {
	tusOp := s.tus.Middleware(op)
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Tus-Resumable", "1.0.0")
		if !tusResumable(w, r) {
			return
		}
		dev, _ := DeviceFrom(r.Context())
		id := r.PathValue("id")
		u, err := s.uploads.Get(r.Context(), id)
		switch {
		case errors.Is(err, uploads.ErrNotFound):
			uploadNotFound(w)
			return
		case err != nil:
			s.log.Error("reading an upload failed", "upload", id, "err", err)
			internalError(w)
			return
		case u.Device != dev.ID:
			uploadNotFound(w)
			return
		}
		r2 := r.Clone(r.Context())
		r2.URL.Path, r2.URL.RawPath = id, ""
		r2.Header.Del("X-HTTP-Method-Override")
		tusOp.ServeHTTP(w, r2)
	}
}

// sweepUploads deletes expired uploads (api.md §3.3).
func (s *server) sweepUploads(ctx context.Context) {
	n, err := s.uploads.Sweep(ctx)
	if err != nil {
		s.log.Warn("upload sweep incomplete", "err", err)
	}
	if n > 0 {
		s.log.Info("expired uploads deleted", "count", n)
	}
}

// sweepLoop sweeps every interval until ctx ends.
func (s *server) sweepLoop(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.sweepUploads(ctx)
		}
	}
}

// tusLogHandler passes tusd's errors (x/exp/slog, which tusd uses) on to
// qmember's log. tusd logs requests at Info level as well; the admin access
// log already has those. Its records hold the method, the upload ID and
// error text, never a header value or the metadata.
type tusLogHandler struct {
	log   *slog.Logger
	attrs []any
}

func (h tusLogHandler) Enabled(_ context.Context, l xslog.Level) bool { return l >= xslog.LevelError }

func (h tusLogHandler) Handle(ctx context.Context, rec xslog.Record) error {
	args := append([]any{}, h.attrs...)
	rec.Attrs(func(a xslog.Attr) bool {
		args = append(args, a.Key, a.Value.String())
		return true
	})
	h.log.Log(ctx, slog.LevelError, "tus: "+rec.Message, args...)
	return nil
}

func (h tusLogHandler) WithAttrs(as []xslog.Attr) xslog.Handler {
	n := tusLogHandler{log: h.log, attrs: append([]any{}, h.attrs...)}
	for _, a := range as {
		if a.Key == "requestId" {
			continue // a client-chosen header value
		}
		n.attrs = append(n.attrs, a.Key, a.Value.String())
	}
	return n
}

func (h tusLogHandler) WithGroup(string) xslog.Handler { return h }
