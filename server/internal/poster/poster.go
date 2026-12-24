// Package poster makes the still pictures of a photo or a video with ffmpeg
// (ADR 0025, api.md §3.13): poster.jpg, at most 1600 px on its longer side,
// and thumb.jpg, at most 640. They leave the house more easily than an
// original does, so nothing but the picture is in them: no EXIF, no GPS
// position, no comment.
package poster

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"image/jpeg"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Longest sides, in pixels.
const (
	PosterMax = 1600
	ThumbMax  = 640
)

// maxPixels stops a picture made to exhaust the memory; phones make 200
// megapixels at most.
const maxPixels = 250_000_000

// ErrNoFFmpeg means ffmpeg isn't installed: nothing was tried, so it says
// nothing about the file.
var ErrNoFFmpeg = errors.New("ffmpeg not found (apt install ffmpeg)")

// Maker runs ffmpeg and ffprobe. The zero value finds them on PATH.
type Maker struct {
	FFmpeg, FFprobe string
	// Timeout bounds one file; two minutes if zero.
	Timeout time.Duration
}

// Source is the original to make pictures of.
type Source struct {
	Path string // host path
	// Seconds is a video's length, 0 for a photo or when it is unknown.
	Seconds float64
	// Tiled is set for the formats (HEIC, AVIF) that may store one photo as
	// a grid of small pictures.
	Tiled bool
}

// Pictures are the two JPEGs, and the original's size as shown: rotation
// and non-square pixels applied.
type Pictures struct {
	Poster, Thumb []byte
	Width, Height int
}

func (mk Maker) bin(name, set string) (string, error) {
	if set == "" {
		set = name
	}
	p, err := exec.LookPath(set)
	if err != nil {
		return "", ErrNoFFmpeg
	}
	return p, nil
}

// Version is the installed ffmpeg's version, e.g. "6.1.1-3ubuntu5".
func (mk Maker) Version(ctx context.Context) (string, error) {
	bin, err := mk.bin("ffmpeg", mk.FFmpeg)
	if err != nil {
		return "", err
	}
	out, err := exec.CommandContext(ctx, bin, "-version").Output()
	if err != nil {
		return "", err
	}
	f := strings.Fields(string(out))
	if len(f) < 3 || f[0] != "ffmpeg" || f[1] != "version" {
		return "unknown", nil
	}
	return f[2], nil
}

// Make draws the pictures of src, using scratch (an existing directory) for
// ffmpeg's output. An error other than ErrNoFFmpeg or the context's means
// ffmpeg can't make a picture of this file.
func (mk Maker) Make(ctx context.Context, src Source, scratch string) (*Pictures, error) {
	bin, err := mk.bin("ffmpeg", mk.FFmpeg)
	if err != nil {
		return nil, err
	}
	timeout := mk.Timeout
	if timeout == 0 {
		timeout = 2 * time.Minute
	}
	tctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if src.Tiled {
		if err := mk.checkOnePicture(tctx, src.Path); err != nil {
			return nil, firstErr(ctx.Err(), err)
		}
	}
	at := startAt(src.Seconds)
	pics, err := mk.run(tctx, bin, src.Path, at, scratch)
	if err != nil && at > 0 && tctx.Err() == nil {
		// Some clips can't be sought, or end earlier than they claim.
		pics, err = mk.run(tctx, bin, src.Path, 0, scratch)
	}
	if err != nil {
		return nil, firstErr(ctx.Err(), err)
	}
	return pics, nil
}

func firstErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// startAt is where a video's picture is taken: a tenth of the way in, at
// most three seconds, because a first frame is often black or a hand on the
// button. Under half a second there is nothing to skip.
func startAt(seconds float64) float64 {
	if !(seconds >= 0.5) || math.IsInf(seconds, 0) {
		return 0
	}
	return math.Min(seconds/10, 3)
}

// checkOnePicture refuses a photo stored as tiles: this way of calling
// ffmpeg would show the first tile and call it the photo.
func (mk Maker) checkOnePicture(ctx context.Context, path string) error {
	bin, err := mk.bin("ffprobe", mk.FFprobe)
	if err != nil {
		return err
	}
	out, err := exec.CommandContext(ctx, bin, "-v", "error", "-protocol_whitelist", "file",
		"-print_format", "json", "-show_entries", "stream=codec_type", "-i", "file:"+path).Output()
	if err != nil {
		return errors.New("ffprobe can't read the photo")
	}
	var probe struct {
		Streams []struct {
			CodecType string `json:"codec_type"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &probe); err != nil || len(probe.Streams) != 1 || probe.Streams[0].CodecType != "video" {
		return fmt.Errorf("the photo is stored as %d pictures", len(probe.Streams))
	}
	return nil
}

// shownSize finds the frame's size in what the showinfo filter reports.
// ffmpeg applies the rotation before the first filter, so this is the size
// as displayed.
var shownSize = regexp.MustCompile(`\] n: *0 .* s:([0-9]+)x([0-9]+) `)

func (mk Maker) run(ctx context.Context, bin, path string, at float64, scratch string) (*Pictures, error) {
	posterOut, thumbOut := filepath.Join(scratch, "poster.ffmpeg.tmp"), filepath.Join(scratch, "thumb.ffmpeg.tmp")
	defer os.Remove(posterOut)
	defer os.Remove(thumbOut)
	fit := func(max int) string {
		return fmt.Sprintf("scale=w='min(%d,iw)':h='min(%d,ih)':force_original_aspect_ratio=decrease,format=yuvj420p", max, max)
	}
	args := []string{"-hide_banner", "-nostdin", "-nostats", "-loglevel", "info", "-y", "-threads", "2",
		"-max_pixels", strconv.Itoa(maxPixels), "-protocol_whitelist", "file"}
	if at > 0 {
		args = append(args, "-ss", strconv.FormatFloat(at, 'f', 3, 64))
	}
	args = append(args, "-i", "file:"+path, "-filter_complex",
		// V, not v: a cover picture is not the video. sar: digitised tapes
		// have pixels that aren't square.
		"[0:V:0]trim=end_frame=1,scale=w='round(iw*sar)':h=ih,setsar=1,showinfo,split=2[a][b];[a]"+fit(PosterMax)+"[p];[b]"+fit(ThumbMax)+"[t]")
	for _, out := range [][2]string{{"[p]", posterOut}, {"[t]", thumbOut}} {
		args = append(args, "-map", out[0], "-frames:v", "1", "-map_metadata", "-1", "-c:v", "mjpeg", "-q:v", "4", "-f", "mjpeg", "file:"+out[1])
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = 5 * time.Second
	var log bytes.Buffer
	cmd.Stderr = &log
	if err := cmd.Run(); err != nil {
		// Not what ffmpeg said: at this log level that names the file's
		// metadata, a GPS position included.
		return nil, fmt.Errorf("ffmpeg: %w", firstErr(ctx.Err(), err))
	}
	size := shownSize.FindSubmatch(log.Bytes())
	if size == nil {
		return nil, errors.New("ffmpeg found no picture")
	}
	pics := &Pictures{}
	pics.Width, _ = strconv.Atoi(string(size[1]))
	pics.Height, _ = strconv.Atoi(string(size[2]))
	var err error
	if pics.Poster, err = readPicture(posterOut, PosterMax); err != nil {
		return nil, err
	}
	pics.Thumb, err = readPicture(thumbOut, ThumbMax)
	return pics, err
}

func readPicture(path string, max int) ([]byte, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("ffmpeg made no picture")
	}
	if b, err = StripJPEG(b); err != nil {
		return nil, err
	}
	cfg, err := jpeg.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > max || cfg.Height > max {
		return nil, fmt.Errorf("ffmpeg made no usable picture (%dx%d)", cfg.Width, cfg.Height)
	}
	return b, nil
}

var errNotJPEG = errors.New("not a JPEG")

// StripJPEG returns the JPEG with nothing in it but what draws the picture:
// every comment and every APPn segment (EXIF, XMP, IPTC, colour profile,
// maker notes) is dropped, the plain JFIF header excepted, and so is
// anything after the image. It is done here because which metadata ffmpeg
// copies changes from version to version, and a position must never leave.
func StripJPEG(b []byte) ([]byte, error) {
	if len(b) < 4 || b[0] != 0xff || b[1] != 0xd8 {
		return nil, errNotJPEG
	}
	out := append(make([]byte, 0, len(b)), 0xff, 0xd8)
	for i := 2; ; {
		for i+1 < len(b) && b[i] == 0xff && b[i+1] == 0xff {
			i++ // fill bytes
		}
		if i+1 >= len(b) || b[i] != 0xff {
			return nil, errNotJPEG
		}
		marker := b[i+1]
		if marker == 0xd9 { // end of image
			return append(out, 0xff, 0xd9), nil
		}
		if i+4 > len(b) {
			return nil, errNotJPEG
		}
		end := i + 2 + int(binary.BigEndian.Uint16(b[i+2:]))
		if end < i+4 || end > len(b) {
			return nil, errNotJPEG
		}
		if marker == 0xda { // a scan: its data runs to the next marker
			for end+1 < len(b) && (b[end] != 0xff || b[end+1] == 0 || (b[end+1] >= 0xd0 && b[end+1] <= 0xd7)) {
				end++
			}
		}
		app0 := marker == 0xe0 && end-i == 18 && bytes.HasPrefix(b[i+4:], []byte("JFIF\x00"))
		if metadata := marker == 0xfe || (marker >= 0xe0 && marker <= 0xef); !metadata || app0 {
			out = append(out, b[i:end]...)
		}
		i = end
	}
}
