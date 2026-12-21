package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"
)

// Reasons for an unsupported_media rejection (api.md §3.4 step 6).
const (
	ReasonUnrecognised        = "unrecognised"
	ReasonContainerNotAllowed = "container_not_allowed"
	ReasonNoAudioOrVideo      = "no_audio_or_video"
)

// UnsupportedError is the ffprobe type gate's rejection (ADR 0006 §3).
type UnsupportedError struct {
	Reason string
	Detail string
}

func (e *UnsupportedError) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("unsupported media (%s): %s", e.Reason, e.Detail)
	}
	return fmt.Sprintf("unsupported media (%s)", e.Reason)
}

// ErrUnsupported matches every *UnsupportedError with errors.Is.
var ErrUnsupported = errors.New("unsupported media")

func (e *UnsupportedError) Is(target error) bool { return target == ErrUnsupported }

// ProbeResult is everything type-related, decided from the file's signature
// or ffprobe's output and never from the client's filename (sidecar-schema
// §1.2).
type ProbeResult struct {
	Kind            string // video | audio | image | document
	Ext             string // without the dot
	ContentType     string
	ProbedContainer string // <container>/<video codec>/<audio codec>
	DurationSeconds *float64
}

type ffprobeOutput struct {
	Format struct {
		FormatName string `json:"format_name"`
		Duration   string `json:"duration"`
	} `json:"format"`
	Streams []struct {
		CodecType   string `json:"codec_type"`
		CodecName   string `json:"codec_name"`
		Disposition struct {
			AttachedPic int `json:"attached_pic"`
		} `json:"disposition"`
	} `json:"streams"`
}

// Prober runs ffprobe.
type Prober struct {
	// Path is the ffprobe executable; "ffprobe" (looked up in PATH) if empty.
	Path string
	// Timeout bounds one probe; 60 s if zero.
	Timeout time.Duration
}

// ErrNoFFprobe means the ffprobe binary isn't available. Nothing can be
// ingested without the type gate.
var ErrNoFFprobe = errors.New("ffprobe not found; it is required for the type gate (install ffmpeg)")

// Probe applies the type whitelist of sidecar-schema §1.2 to the file at
// path: first the signature check for photos and documents (ADR 0024), then
// ffprobe. ffprobe runs without a shell, reads only through the file
// protocol, and is bounded by a timeout (ADR 0006 §9).
func (p Prober) Probe(ctx context.Context, path string) (*ProbeResult, error) {
	if res, err := sniff(path); err != nil || res != nil {
		return res, err
	}
	bin := p.Path
	if bin == "" {
		bin = "ffprobe"
	}
	if _, err := exec.LookPath(bin); err != nil {
		return nil, ErrNoFFprobe
	}
	timeout := p.Timeout
	if timeout == 0 {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	cmd := exec.CommandContext(ctx, bin,
		"-hide_banner", "-v", "error",
		"-protocol_whitelist", "file",
		"-print_format", "json", "-show_format", "-show_streams",
		"-i", "file:"+abs)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil, fmt.Errorf("ffprobe: %w", ctx.Err())
	}
	var out ffprobeOutput
	if err != nil || json.Unmarshal(stdout.Bytes(), &out) != nil || out.Format.FormatName == "" {
		// ffprobe could not identify the file at all.
		return nil, &UnsupportedError{Reason: ReasonUnrecognised}
	}
	return classify(&out)
}

// webmCodecs are the only codecs allowed in Matroska/WebM.
var webmCodecs = map[string]bool{"vp8": true, "vp9": true, "av1": true, "vorbis": true, "opus": true}

// stillImages are ffprobe's still-image demuxers that are on the whitelist,
// each with the one codec it must report (sidecar-schema §1.2, ADR 0024).
var stillImages = map[string]struct{ codec, name, ext, contentType string }{
	"jpeg_pipe": {"mjpeg", "jpeg", "jpg", "image/jpeg"},
	"image2":    {"mjpeg", "jpeg", "jpg", "image/jpeg"},
	"png_pipe":  {"png", "png", "png", "image/png"},
	"webp_pipe": {"webp", "webp", "webp", "image/webp"},
	"gif":       {"gif", "gif", "gif", "image/gif"},
}

// classifyImage handles a still image ffprobe recognised. ok is false when
// the format isn't one of the whitelisted still-image demuxers.
func classifyImage(out *ffprobeOutput) (res *ProbeResult, ok bool, err error) {
	img, known := stillImages[out.Format.FormatName]
	if !known {
		return nil, false, nil
	}
	if len(out.Streams) != 1 || out.Streams[0].CodecType != "video" || out.Streams[0].CodecName != img.codec {
		return nil, true, &UnsupportedError{Reason: ReasonContainerNotAllowed, Detail: out.Format.FormatName}
	}
	// No duration_seconds, not even for an animated GIF (sidecar-schema §1.2).
	return still("image", img.ext, img.contentType, img.name+"/"+img.codec+"/none"), true, nil
}

func classify(out *ffprobeOutput) (*ProbeResult, error) {
	if res, ok, err := classifyImage(out); ok {
		return res, err
	}
	var videoCodec, audioCodec string
	for _, s := range out.Streams {
		switch s.CodecType {
		case "video":
			if s.Disposition.AttachedPic == 0 && videoCodec == "" {
				videoCodec = s.CodecName
			}
		case "audio":
			if audioCodec == "" {
				audioCodec = s.CodecName
			}
		}
	}
	res := &ProbeResult{}
	switch {
	case videoCodec != "":
		res.Kind = "video"
	case audioCodec != "":
		res.Kind = "audio"
	default:
		return nil, &UnsupportedError{Reason: ReasonNoAudioOrVideo, Detail: out.Format.FormatName}
	}

	var container string
	notAllowed := &UnsupportedError{Reason: ReasonContainerNotAllowed, Detail: out.Format.FormatName}
	switch out.Format.FormatName {
	case "mov,mp4,m4a,3gp,3g2,mj2":
		container = "mp4"
		if res.Kind == "video" {
			res.Ext, res.ContentType = "mp4", "video/mp4"
		} else {
			res.Ext, res.ContentType = "m4a", "audio/mp4"
		}
	case "matroska,webm":
		for _, s := range out.Streams {
			if !webmCodecs[s.CodecName] {
				notAllowed.Detail = "matroska with codec " + s.CodecName
				return nil, notAllowed
			}
		}
		container = "webm"
		res.Ext, res.ContentType = "webm", res.Kind+"/webm"
	case "mp3", "wav", "flac":
		if res.Kind != "audio" {
			// The "—" cells of the whitelist: cannot occur, refused if they do.
			return nil, notAllowed
		}
		container = out.Format.FormatName
		res.Ext = container
		res.ContentType = map[string]string{"mp3": "audio/mpeg", "wav": "audio/wav", "flac": "audio/flac"}[container]
	case "ogg":
		container = "ogg"
		res.Ext, res.ContentType = "ogg", res.Kind+"/ogg"
	default:
		return nil, notAllowed
	}
	none := func(s string) string {
		if s == "" {
			return "none"
		}
		return s
	}
	res.ProbedContainer = container + "/" + none(videoCodec) + "/" + none(audioCodec)
	if d, err := strconv.ParseFloat(out.Format.Duration, 64); err == nil && d > 0 && !math.IsInf(d, 0) {
		d = math.Round(d*1000) / 1000
		res.DurationSeconds = &d
	}
	return res, nil
}
