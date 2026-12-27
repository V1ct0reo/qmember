// Package ai is the server's side of processing (ADR 0026 §5, ADR 0027): a
// client of the optional service in ai/, the store of what models found, and
// the grouping of faces into people. The service keeps nothing; everything
// that is kept, and who may see it, is decided here and in package admin.
package ai

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Tasks (ADR 0026 §5).
const (
	TaskEmbed    = "embed"
	TaskFaces    = "faces"
	TaskDescribe = "describe"
)

// ErrUnreachable means the service didn't answer: it may be off, which is
// allowed at any time. It says nothing about the picture that was sent.
var ErrUnreachable = errors.New("ai: the processing service can't be reached")

// ServiceError is an answer of the service that isn't 200.
type ServiceError struct {
	Status        int
	Code, Message string
}

func (e *ServiceError) Error() string { return "ai: " + e.Code + ": " + e.Message }

// AboutPicture reports whether err is about the picture itself, so trying
// the same one again is of no use.
func AboutPicture(err error) bool {
	var se *ServiceError
	return errors.As(err, &se) && se.Status == http.StatusUnprocessableEntity
}

// Model is one entry of the service's list.
type Model struct {
	ID        string `json:"id"`
	Task      string `json:"task"`
	Name      string `json:"name"`
	Licence   string `json:"licence"`
	NeedsGB   int    `json:"needs_gb"`
	Note      string `json:"note"`
	Version   string `json:"version"`
	Installed bool   `json:"installed"`
	// MaxDistance is where a face model tells people apart best.
	MaxDistance float64 `json:"max_distance,omitempty"`
	// Measured is what the service's benchmark found, passed through.
	Measured json.RawMessage `json:"measured,omitempty"`
}

// GPU is the service's graphics card.
type GPU struct {
	Name    string `json:"name"`
	TotalMB int    `json:"total_mb"`
	UsedMB  int    `json:"used_mb"`
}

// Info is the body of GET /v1/info.
type Info struct {
	Version    string  `json:"version"`
	GPU        *GPU    `json:"gpu"`
	MeasuredOn string  `json:"measured_on"`
	Models     []Model `json:"models"`
}

// Model finds a model of a task.
func (i *Info) Model(task, id string) (Model, bool) {
	for _, m := range i.Models {
		if m.ID == id && m.Task == task {
			return m, true
		}
	}
	return Model{}, false
}

// Run is what every result says about how it was made.
type Run struct {
	Version string `json:"version"`
	Device  string `json:"device"`
	MS      int64  `json:"ms"`
	LoadMS  int64  `json:"load_ms"`
}

// Box is a face's place, in parts of the picture's width and height.
type Box [4]float64

// Found is a face as the service reports it.
type Found struct {
	Box    Box
	Score  float64
	Vector []float32
}

// DraftRequest is what a title is drafted from.
type DraftRequest struct {
	Model       string            `json:"model"`
	Image       []byte            `json:"image"` // base64 in JSON
	Language    string            `json:"language"`
	Longest     int               `json:"longest,omitempty"`
	Temperature *float64          `json:"temperature,omitempty"`
	Device      string            `json:"device,omitempty"`
	Facts       map[string]string `json:"facts,omitempty"`
}

// Words are a drafted title and how it was made.
type Words struct {
	Run
	Title         string   `json:"title"`
	Description   string   `json:"description"`
	Tags          []string `json:"tags"`
	MemoryMB      int      `json:"memory_mb"`
	OnGPU         float64  `json:"on_gpu"`
	PromptVersion int      `json:"prompt_version"`
}

// Client calls the service. Its zero value is not usable; see NewClient.
type Client struct {
	base string
	http *http.Client

	mu      sync.Mutex
	info    *Info
	infoErr error
	infoAt  time.Time
}

// infoFor is how long the service's list, or its silence, is used before it
// is asked again: a machine that is switched off answers after a timeout.
const infoFor = 5 * time.Second

// Timeouts: loading a model from disk takes a while, and a large one that
// only partly fits on the card writes slowly.
const (
	infoTimeout     = 5 * time.Second
	embedTimeout    = 3 * time.Minute
	describeTimeout = 15 * time.Minute
	maxAnswer       = 32 << 20
)

// NewClient returns a client of the service at base (http://host:port).
func NewClient(base string) *Client {
	return &Client{
		base: strings.TrimRight(base, "/"),
		// No proxy and no redirects: pictures go to the configured address
		// and nowhere else.
		http: &http.Client{
			Transport:     &http.Transport{Proxy: nil, MaxIdleConns: 4, IdleConnTimeout: 30 * time.Second},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
}

func (c *Client) call(ctx context.Context, timeout time.Duration, method, path string, q url.Values, contentType string, body []byte, into any) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	u := c.base + path
	if len(q) > 0 {
		u += "?" + q.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, method, u, bytes.NewReader(body))
	if err != nil {
		return err
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := c.http.Do(req)
	if err != nil {
		// Without the cause's URL, which may hold what somebody searched for.
		return ErrUnreachable
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	if err != nil {
		return ErrUnreachable
	}
	if res.StatusCode != http.StatusOK {
		var e struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		if json.Unmarshal(b, &e) != nil || e.Error.Code == "" {
			e.Error.Code, e.Error.Message = "failed", "HTTP "+strconv.Itoa(res.StatusCode)
		}
		return &ServiceError{Status: res.StatusCode, Code: e.Error.Code, Message: e.Error.Message}
	}
	if err := json.Unmarshal(b, into); err != nil {
		return fmt.Errorf("ai: the service's answer can't be read: %w", err)
	}
	return nil
}

// Info is the service's card and models, asked at most every few seconds.
func (c *Client) Info(ctx context.Context) (*Info, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.infoAt.IsZero() && time.Since(c.infoAt) < infoFor {
		return c.info, c.infoErr
	}
	var i Info
	err := c.call(ctx, infoTimeout, http.MethodGet, "/v1/info", nil, "", nil, &i)
	if ctx.Err() != nil {
		return nil, err // the caller went away; that says nothing about the service
	}
	if c.info, c.infoErr, c.infoAt = &i, err, time.Now(); err != nil {
		c.info = nil
	}
	return c.info, c.infoErr
}

// EmbedPicture turns a JPEG into its point.
func (c *Client) EmbedPicture(ctx context.Context, model string, jpeg []byte) ([]float32, Run, error) {
	return c.embed(ctx, model, "image/jpeg", jpeg)
}

// EmbedText turns what somebody typed into its point.
func (c *Client) EmbedText(ctx context.Context, model, text string) ([]float32, Run, error) {
	b, err := json.Marshal(map[string]string{"text": text})
	if err != nil {
		return nil, Run{}, err
	}
	return c.embed(ctx, model, "application/json", b)
}

func (c *Client) embed(ctx context.Context, model, contentType string, body []byte) ([]float32, Run, error) {
	var r struct {
		Run
		Vector string `json:"vector"`
	}
	if err := c.call(ctx, embedTimeout, http.MethodPost, "/v1/embed", url.Values{"model": {model}}, contentType, body, &r); err != nil {
		return nil, Run{}, err
	}
	v, err := vectorOf(r.Vector)
	return v, r.Run, err
}

// Faces finds the faces in a JPEG.
func (c *Client) Faces(ctx context.Context, model string, jpeg []byte) ([]Found, Run, error) {
	var r struct {
		Run
		Faces []struct {
			Box    Box     `json:"box"`
			Score  float64 `json:"score"`
			Vector string  `json:"vector"`
		} `json:"faces"`
	}
	if err := c.call(ctx, embedTimeout, http.MethodPost, "/v1/faces", url.Values{"model": {model}}, "image/jpeg", jpeg, &r); err != nil {
		return nil, Run{}, err
	}
	out := make([]Found, 0, len(r.Faces))
	for _, f := range r.Faces {
		v, err := vectorOf(f.Vector)
		if err != nil {
			return nil, Run{}, err
		}
		out = append(out, Found{Box: f.Box, Score: f.Score, Vector: v})
	}
	return out, r.Run, nil
}

// Describe drafts a title. It may take minutes.
func (c *Client) Describe(ctx context.Context, d DraftRequest) (Words, error) {
	var w Words
	b, err := json.Marshal(d)
	if err != nil {
		return w, err
	}
	err = c.call(ctx, describeTimeout, http.MethodPost, "/v1/describe", nil, "application/json", b, &w)
	return w, err
}

func vectorOf(s string) ([]float32, error) {
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("ai: a vector isn't base64: %w", err)
	}
	return decodeVector(b)
}

// maxDim bounds a vector's length; the models have 128 to 1536.
const maxDim = 8192

func decodeVector(b []byte) ([]float32, error) {
	if len(b) == 0 || len(b)%4 != 0 || len(b)/4 > maxDim {
		return nil, fmt.Errorf("ai: a vector of %d bytes", len(b))
	}
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[4*i:]))
		if f := float64(v[i]); math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, errors.New("ai: a vector holds something that isn't a number")
		}
	}
	return v, nil
}

func encodeVector(v []float32) []byte {
	b := make([]byte, 4*len(v))
	for i, f := range v {
		binary.LittleEndian.PutUint32(b[4*i:], math.Float32bits(f))
	}
	return b
}
