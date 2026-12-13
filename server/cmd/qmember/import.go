package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/index"
	"github.com/V1ct0reo/qmember/server/internal/ingest"
	"github.com/V1ct0reo/qmember/server/internal/slug"
)

// cmdImport ingests a local file, the development path into the archive until
// uploads exist. It runs the same ingest core as tus finalise.
func cmdImport(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	data := fs.String("data", "", "data root (required)")
	recordedAtFlag := fs.String("recorded-at", "", "when the memory happened: RFC 3339 with offset (2026-12-12T15:04:12+01:00) or a local date (2026-12-12); default: the file's modification time")
	precision := fs.String("precision", "", "recorded_at precision: exact|day|month|year|decade|unknown (default exact, or day for a date-only --recorded-at)")
	title := fs.String("title", "", "title (plain text)")
	note := fs.String("note", "", "note (plain text)")
	ffprobe := fs.String("ffprobe", "", "ffprobe executable (default: ffprobe from PATH)")
	pos, err := parseInterleaved(fs, args)
	if err != nil {
		return 2
	}
	if len(pos) != 1 || *data == "" {
		fmt.Fprintln(stderr, "usage: qmember import <file> --data <dir> [--recorded-at <time>] [--precision <p>] [--title <t>] [--note <n>]")
		return 2
	}
	src := pos[0]

	at, prec, err := importDate(src, *recordedAtFlag, *precision)
	if err != nil {
		fmt.Fprintf(stderr, "qmember import: %v\n", err)
		return 2
	}

	root, err := dataroot.Init(*data)
	if err != nil {
		fmt.Fprintf(stderr, "qmember import: %v\n", err)
		return 1
	}
	cfg, err := dataroot.LoadConfig(root)
	if err != nil {
		fmt.Fprintf(stderr, "qmember import: %v\n", err)
		return 1
	}
	ix, err := index.Open(ctx, root)
	if err != nil {
		fmt.Fprintf(stderr, "qmember import: %v (try `qmember reindex`)\n", err)
		return 1
	}
	defer ix.Close()

	in := &ingest.Ingester{
		Root:   root,
		Index:  ix,
		Prober: ingest.Prober{Path: *ffprobe},
		Log:    slog.New(slog.NewTextHandler(stderr, nil)),
	}
	res, err := in.ImportFile(ctx, src, ingest.ImportOptions{
		RecordedAt: at, Precision: prec, Title: *title, Note: *note, MinFreeBytes: cfg.MinFreeBytes(),
	})
	var ue *ingest.UnsupportedError
	var hm *ingest.HashMismatchError
	switch {
	case errors.As(err, &ue):
		fmt.Fprintf(stderr, "qmember import: rejected by the type gate: %s (%s)\n", ue.Reason, ue.Detail)
		return 1
	case errors.As(err, &hm):
		fmt.Fprintf(stderr, "qmember import: the copy does not hash like the source; nothing was stored\n")
		return 1
	case errors.Is(err, dataroot.ErrInsufficientStorage):
		fmt.Fprintf(stderr, "qmember import: %v (min_free_gb = %d)\n", err, cfg.MinFreeGB)
		return 1
	case err != nil:
		fmt.Fprintf(stderr, "qmember import: %v\n", err)
		return 1
	}
	m := res.Memory
	verb := "created"
	if !res.Created {
		verb = "exists (same SHA-256)"
	}
	fmt.Fprintf(stdout, "%s %s\n  id:    %s\n  kind:  %s (%s)\n  file:  %s\n  page:  /m/%s\n  media: /m/%s/media\n",
		verb, m.Slug, m.ID, m.Kind, m.ContentType, m.OriginalFile, m.Slug, m.Slug)
	for _, w := range res.Warnings {
		fmt.Fprintf(stderr, "warning: %s\n", w)
	}
	return 0
}

// importDate turns the flags into recorded_at and its precision.
func importDate(src, recordedAt, precision string) (*time.Time, string, error) {
	if precision != "" && !slug.KnownPrecision(precision) {
		return nil, "", fmt.Errorf("--precision must be exact, day, month, year, decade or unknown")
	}
	if precision == slug.PrecisionUnknown {
		if recordedAt != "" {
			return nil, "", fmt.Errorf("--precision unknown takes no --recorded-at")
		}
		return nil, precision, nil
	}
	if recordedAt == "" {
		if precision != "" && precision != slug.PrecisionExact {
			return nil, "", fmt.Errorf("--precision %s needs --recorded-at (the earliest plausible instant)", precision)
		}
		fi, err := os.Stat(src)
		if err != nil {
			return nil, "", err
		}
		t := fi.ModTime().Truncate(time.Second)
		return &t, slug.PrecisionExact, nil
	}
	if t, err := time.Parse(time.RFC3339Nano, recordedAt); err == nil {
		if precision == "" {
			precision = slug.PrecisionExact
		}
		return &t, precision, nil
	}
	if t, err := time.ParseInLocation("2006-01-02", recordedAt, time.Local); err == nil {
		if precision == "" {
			precision = slug.PrecisionDay
		}
		return &t, precision, nil
	}
	return nil, "", fmt.Errorf("--recorded-at %q: want RFC 3339 with an offset (2026-12-12T15:04:12+01:00) or a date (2026-12-12)", recordedAt)
}
