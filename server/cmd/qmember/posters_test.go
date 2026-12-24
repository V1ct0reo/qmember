package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/V1ct0reo/qmember/server/internal/testmedia"
)

// A photo that came by `qmember import` gets its pictures when the server
// starts (api.md §3.13): served by the viewer, without the position in the
// original, and the server stops cleanly afterwards.
func TestImportedPhotoGetsItsPictures(t *testing.T) {
	testmedia.Require(t)
	tmp := t.TempDir()
	data, photo := filepath.Join(tmp, "data"), filepath.Join(tmp, "photo.jpg")
	if err := os.WriteFile(photo, testmedia.PhotoWithGPS(t, 800, 600, 6), 0o600); err != nil {
		t.Fatal(err)
	}
	s := importClip(t, data, photo)
	p := startQmember(t, []string{"viewer", "admin"}, "serve", "--plane=all", "--data", data,
		"--viewer-listen", "127.0.0.1:0", "--admin-listen", "127.0.0.1:0")
	p.waitReady()
	thumb := url(p.addr("viewer"), "/m/"+s+"/thumb.jpg")
	resp, b := httpGet(t, thumb)
	for end := time.Now().Add(20 * time.Second); resp.StatusCode != 200 && time.Now().Before(end); resp, b = httpGet(t, thumb) {
		time.Sleep(50 * time.Millisecond)
	}
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" || bytes.Contains(b, []byte(testmedia.GPSMark)) || bytes.Contains(b, []byte("Exif")) {
		t.Fatalf("thumb.jpg = %d %v\n%s", resp.StatusCode, resp.Header, p.log())
	}
	p.stop()
	if code := p.waitExit(); code != 0 {
		t.Fatalf("exit %d", code)
	}
	if out, errOut, code := runCLI(t, "verify", "--data", data); code != 0 {
		t.Fatalf("verify = %d %s %s", code, out, errOut)
	}
}
