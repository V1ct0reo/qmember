package ingest

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/dataroot"
)

// ImportOptions are the descriptive fields of `qmember import`.
type ImportOptions struct {
	RecordedAt *time.Time
	Precision  string
	Title      string
	Note       string
	// MinFreeBytes is the free-space guard applied before copying.
	MinFreeBytes int64
}

// ImportFile copies src into var/incoming/ (hashing while it copies, never
// moving or changing src) and ingests the copy. It is the development path
// into the archive until uploads exist, and runs the same core as finalise.
func (in *Ingester) ImportFile(ctx context.Context, src string, opts ImportOptions) (Result, error) {
	fi, err := os.Stat(src)
	if err != nil {
		return Result{}, err
	}
	if !fi.Mode().IsRegular() {
		return Result{}, fmt.Errorf("%w: %s is not a regular file", ErrInvalidRequest, filepath.Base(src))
	}
	if fi.Size() == 0 {
		return Result{}, fmt.Errorf("%w: %s is empty", ErrInvalidRequest, filepath.Base(src))
	}
	if err := in.Root.CheckSpace(fi.Size(), opts.MinFreeBytes); err != nil {
		return Result{}, err
	}
	if err := dataroot.MkdirAllSynced(in.Root.Abs(dataroot.IncomingDir)); err != nil {
		return Result{}, err
	}
	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return Result{}, err
	}
	tmp := in.Root.Abs(dataroot.IncomingDir + "/import-" + hex.EncodeToString(rnd[:]))
	sum, err := copyHashed(src, tmp)
	if err != nil {
		os.Remove(tmp)
		return Result{}, err
	}
	res, err := in.Ingest(ctx, Request{
		Path:             tmp,
		DeclaredSHA256:   sum,
		RecordedAt:       opts.RecordedAt,
		Precision:        opts.Precision,
		OriginalFilename: filepath.Base(src),
		Title:            opts.Title,
		Note:             opts.Note,
	})
	// Unless the copy was moved into media/, it is ours to clean up.
	if rmErr := os.Remove(tmp); rmErr != nil && !errors.Is(rmErr, os.ErrNotExist) && err == nil {
		res.Warnings = append(res.Warnings, "could not remove the incoming copy: "+rmErr.Error())
	}
	return res, err
}

func copyHashed(src, dst string) (string, error) {
	in, err := os.Open(src)
	if err != nil {
		return "", err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, dataroot.FileMode)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, h), in); err != nil {
		out.Close()
		return "", err
	}
	if err := dataroot.Fsync(out); err != nil {
		out.Close()
		return "", err
	}
	if err := out.Close(); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
