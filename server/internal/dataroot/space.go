package dataroot

import (
	"errors"
	"fmt"
)

// ErrInsufficientStorage is returned when the free-space guard refuses a new
// upload or import (ADR 0022 §5; api.md 507 insufficient_storage).
var ErrInsufficientStorage = errors.New("insufficient storage")

// SpaceError carries the numbers behind an ErrInsufficientStorage.
type SpaceError struct {
	Need      int64
	Available int64
}

func (e *SpaceError) Error() string {
	return fmt.Sprintf("insufficient storage: %d bytes needed, %d available above the free-space reserve", e.Need, e.Available)
}

func (e *SpaceError) Unwrap() error { return ErrInsufficientStorage }

// freeBytesFunc is replaced in tests.
var freeBytesFunc = freeBytes

// FreeBytes returns the bytes available to an unprivileged writer on the data
// root's filesystem.
func (r *Root) FreeBytes() (int64, error) { return freeBytesFunc(r.dir) }

// AvailableBytes is max(0, free − min_free) (api.md §3.1 available_bytes).
func (r *Root) AvailableBytes(minFree int64) (int64, error) {
	free, err := r.FreeBytes()
	if err != nil {
		return 0, err
	}
	if avail := free - minFree; avail > 0 {
		return avail, nil
	}
	return 0, nil
}

// CheckSpace is the free-space guard: it refuses a new upload or import of
// size bytes when that would eat into the min_free reserve. It is applied when
// an upload is created, never to bytes of an upload already accepted.
func (r *Root) CheckSpace(size, minFree int64) error {
	avail, err := r.AvailableBytes(minFree)
	if err != nil {
		return err
	}
	if size > avail {
		return &SpaceError{Need: size, Available: avail}
	}
	return nil
}
