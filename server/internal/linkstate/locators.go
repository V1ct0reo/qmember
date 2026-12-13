package linkstate

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
	"github.com/V1ct0reo/qmember/server/internal/index"
	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/slug"
)

// IndexLocator locates memories through the SQLite index (read-only in the
// viewer, ADR 0009).
type IndexLocator struct{ Index *index.Index }

// Locate implements Locator.
func (l IndexLocator) Locate(ctx context.Context, key string) (string, bool, error) {
	return l.Index.LookupKey(ctx, key)
}

// ScanLocator locates memories through a slug map built from the sidecars.
// It is what `serve --viewer-only` uses (no database at all) and the
// fallback when the index can't be opened. On a miss it rescans the tree, at
// most once per MinRescan, so memories ingested after start are found.
type ScanLocator struct {
	Root      *dataroot.Root
	MinRescan time.Duration
	Log       *slog.Logger

	mu       sync.Mutex
	byKey    map[string]string
	lastScan time.Time
}

// NewScanLocator builds the slug map now.
func NewScanLocator(r *dataroot.Root) (*ScanLocator, error) {
	l := &ScanLocator{Root: r, MinRescan: 5 * time.Second}
	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.scanLocked(); err != nil {
		return nil, err
	}
	return l, nil
}

// Len returns the number of memories in the map.
func (l *ScanLocator) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.byKey)
}

func (l *ScanLocator) scanLocked() error {
	mems, problems, err := sidecar.Scan(l.Root)
	if err != nil {
		return err
	}
	m := make(map[string]string, len(mems))
	for _, mem := range mems {
		m[slug.Key(mem.Slug)] = mem.Dir()
	}
	if l.Log != nil {
		for _, p := range problems {
			l.Log.Warn("sidecar scan", "problem", p.Kind, "dir", p.Dir)
		}
	}
	l.byKey = m
	l.lastScan = time.Now()
	return nil
}

// Locate implements Locator.
func (l *ScanLocator) Locate(_ context.Context, key string) (string, bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if dir, ok := l.byKey[key]; ok {
		return dir, true, nil
	}
	if time.Since(l.lastScan) < l.MinRescan {
		return "", false, nil
	}
	if err := l.scanLocked(); err != nil {
		return "", false, err
	}
	dir, ok := l.byKey[key]
	return dir, ok, nil
}

// Chain asks each locator in turn and returns the first hit. An error from
// one locator is logged and the next one is asked, so a broken index falls
// back to the sidecars.
type Chain struct {
	Locators []Locator
	Log      *slog.Logger
}

// Locate implements Locator.
func (c Chain) Locate(ctx context.Context, key string) (string, bool, error) {
	var lastErr error
	failed := 0
	for _, l := range c.Locators {
		dir, found, err := l.Locate(ctx, key)
		if err != nil {
			lastErr = err
			failed++
			if c.Log != nil {
				c.Log.Warn("locator failed; trying the next", "err", err)
			}
			continue
		}
		if found {
			return dir, true, nil
		}
	}
	if failed > 0 && failed == len(c.Locators) {
		return "", false, lastErr // nobody could answer: fail closed
	}
	return "", false, nil
}
