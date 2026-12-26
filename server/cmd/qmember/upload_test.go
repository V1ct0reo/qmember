package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/testmedia"
)

// The app's whole path of api.md §5, against real processes: pair with a
// code from the CLI, upload a clip with tus in two PATCHes (resuming at the
// offset HEAD reports), finalise, list, and play the bytes from the viewer
// plane at viewer_base_url + paths.media.
func TestUploadEndToEnd(t *testing.T) {
	tmp := t.TempDir()
	data := filepath.Join(tmp, "data")
	noReserve(t, data)
	clip := testmedia.Video(t, tmp, "VID_20261212_150412.mp4")
	clipBytes, err := os.ReadFile(clip)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(clipBytes)
	sha := hex.EncodeToString(sum[:])

	p := startQmember(t, []string{"viewer", "admin"}, "serve", "--plane=all", "--data", data,
		"--viewer-listen", "127.0.0.1:0", "--admin-listen", "127.0.0.1:0")
	p.waitReady()
	admin := "http://" + p.addr("admin")

	// 1. Health: a complete M1 server.
	resp, b := httpGet(t, admin+"/api/v1/health")
	var health struct {
		Features      []string `json:"features"`
		ViewerBaseURL string   `json:"viewer_base_url"`
	}
	if resp.StatusCode != 200 || json.Unmarshal(b, &health) != nil || strings.Join(health.Features, ",") != "pairing,uploads,memories,invites,members,albums,images,documents,memory_edit,shelves,posters,labels,album_ids" {
		t.Fatalf("health = %d %s", resp.StatusCode, b)
	}

	// Pairing, with a code minted by the CLI.
	out, errOut, code := qmemberCLI(t, "", "admin", "pairing-code", "--data", data)
	m := pairingCodeRe.FindStringSubmatch(out)
	if code != 0 || m == nil {
		t.Fatalf("pairing-code: %d %s %s", code, out, errOut)
	}
	resp, b = postJSON(t, admin+"/api/v1/devices/pair", `{"code":"`+m[1]+`","device_name":"Pixel 8"}`)
	var pr struct {
		Token string `json:"token"`
	}
	if resp.StatusCode != 201 || json.Unmarshal(b, &pr) != nil || pr.Token == "" {
		t.Fatalf("pair = %d %s", resp.StatusCode, b)
	}

	client := &http.Client{Timeout: 30 * time.Second}
	do := func(method, u string, body []byte, hdr ...string) (*http.Response, []byte) {
		t.Helper()
		req, err := http.NewRequest(method, u, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+pr.Token)
		for i := 0; i+1 < len(hdr); i += 2 {
			req.Header.Set(hdr[i], hdr[i+1])
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, u, err)
		}
		defer resp.Body.Close()
		rb, _ := io.ReadAll(resp.Body)
		return resp, rb
	}
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }

	// 2. Creation.
	resp, b = do("POST", admin+"/api/v1/uploads", nil, "Tus-Resumable", "1.0.0",
		"Upload-Length", strconv.Itoa(len(clipBytes)),
		"Upload-Metadata", "sha256 "+b64(sha)+",recorded_at "+b64("2026-12-12T15:04:12+01:00")+
			",recorded_at_precision "+b64("exact")+",filename "+b64("VID_20261212_150412.mp4"))
	loc := resp.Header.Get("Location")
	if resp.StatusCode != 201 || !strings.HasPrefix(loc, admin+"/api/v1/uploads/") {
		t.Fatalf("creation = %d %s Location=%q", resp.StatusCode, b, loc)
	}
	uploadID := path.Base(loc)

	// 3, 4. The first part, then HEAD, then the rest from the server's offset.
	half := len(clipBytes) / 2
	resp, _ = do("PATCH", loc, clipBytes[:half], "Tus-Resumable", "1.0.0",
		"Content-Type", "application/offset+octet-stream", "Upload-Offset", "0")
	if resp.StatusCode != 204 {
		t.Fatalf("first PATCH = %d", resp.StatusCode)
	}
	resp, _ = do("HEAD", loc, nil, "Tus-Resumable", "1.0.0")
	offset, err := strconv.Atoi(resp.Header.Get("Upload-Offset"))
	if resp.StatusCode != 200 || err != nil || offset != half {
		t.Fatalf("HEAD = %d offset %q", resp.StatusCode, resp.Header.Get("Upload-Offset"))
	}
	resp, _ = do("PATCH", loc, clipBytes[offset:], "Tus-Resumable", "1.0.0",
		"Content-Type", "application/offset+octet-stream", "Upload-Offset", strconv.Itoa(offset))
	if resp.StatusCode != 204 || resp.Header.Get("Upload-Offset") != strconv.Itoa(len(clipBytes)) {
		t.Fatalf("second PATCH = %d %v", resp.StatusCode, resp.Header)
	}

	// 5. Finalise, and again (a retry after a timeout): 201, then 200 with
	// the same memory.
	type memory struct {
		ID       string `json:"id"`
		Slug     string `json:"slug"`
		SHA256   string `json:"sha256"`
		Title    string `json:"title"`
		Original string `json:"original_filename"`
		Paths    struct {
			Media string `json:"media"`
		} `json:"paths"`
	}
	body := []byte(`{"upload_id":"` + uploadID + `","sha256":"` + sha + `","title":"Grandpa tells the 1963 winter story"}`)
	var created, again struct {
		Memory memory `json:"memory"`
	}
	resp, b = do("POST", admin+"/api/v1/memories", body, "Content-Type", "application/json")
	if resp.StatusCode != 201 || json.Unmarshal(b, &created) != nil || created.Memory.SHA256 != sha ||
		!strings.HasPrefix(created.Memory.Slug, "20261212-") || created.Memory.Original != "VID_20261212_150412.mp4" {
		t.Fatalf("finalise = %d %s", resp.StatusCode, b)
	}
	resp, b = do("POST", admin+"/api/v1/memories", body, "Content-Type", "application/json")
	if resp.StatusCode != 200 || json.Unmarshal(b, &again) != nil || again.Memory != created.Memory {
		t.Fatalf("finalise retry = %d %s", resp.StatusCode, b)
	}
	// The upload is gone: consumed by finalise.
	if resp, _ := do("HEAD", loc, nil, "Tus-Resumable", "1.0.0"); resp.StatusCode != 404 {
		t.Fatalf("HEAD after finalise = %d", resp.StatusCode)
	}
	if entries, _ := os.ReadDir(filepath.Join(data, "var", "incoming")); len(entries) != 0 {
		t.Fatalf("var/incoming after finalise: %v", entries)
	}

	// 6. The list.
	resp, b = do("GET", admin+"/api/v1/memories", nil)
	var list struct {
		Count    int      `json:"count"`
		Memories []memory `json:"memories"`
	}
	if resp.StatusCode != 200 || json.Unmarshal(b, &list) != nil || list.Count != 1 || list.Memories[0] != created.Memory {
		t.Fatalf("list = %d %s", resp.StatusCode, b)
	}

	// 7. Playback on the viewer plane, without a token: the same bytes.
	resp, b = httpGet(t, health.ViewerBaseURL+created.Memory.Paths.Media)
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "video/mp4" || !bytes.Equal(b, clipBytes) {
		t.Fatalf("viewer media = %d %s, %d bytes (want %d)", resp.StatusCode, resp.Header.Get("Content-Type"), len(b), len(clipBytes))
	}
	resp, b = httpGet(t, health.ViewerBaseURL+created.Memory.Paths.Media, "Range", "bytes=0-99")
	if resp.StatusCode != 206 || !bytes.Equal(b, clipBytes[:100]) {
		t.Fatalf("ranged media = %d, %d bytes", resp.StatusCode, len(b))
	}

	// No token, no metadata value and no full slug in the server's log.
	logs := p.log()
	for _, secret := range []string{pr.Token, pr.Token[4:20], sha, b64(sha), created.Memory.Slug, strings.ReplaceAll(created.Memory.Slug, "-", "")} {
		if strings.Contains(logs, secret) {
			t.Errorf("the log holds %q", secret)
		}
	}
	p.stop()
	if code := p.waitExit(); code != 0 {
		t.Fatalf("exit %d:\n%s", code, p.log())
	}

	// The archive the upload made verifies clean.
	if out, errOut, code := runCLI(t, "verify", "--data", data); code != 0 || !strings.Contains(out, "1 memories, 1 originals hashed") {
		t.Fatalf("verify: %d\n%s%s", code, out, errOut)
	}
}
