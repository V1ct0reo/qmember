package ingest

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/V1ct0reo/qmember/server/internal/sidecar"
	"github.com/V1ct0reo/qmember/server/internal/testmedia"
)

func zipOf(t *testing.T, entries ...string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for i := 0; i+1 < len(entries); i += 2 {
		w, err := zw.Create(entries[i])
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(entries[i+1])); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// ftyp builds an ISO-BMFF ftyp box with a major brand and compatible brands.
func ftyp(major string, compatible ...string) []byte {
	n := 16 + 4*len(compatible)
	b := []byte{0, 0, 0, byte(n)}
	b = append(b, "ftyp"+major+"\x00\x00\x00\x00"...)
	for _, c := range compatible {
		b = append(b, c...)
	}
	return append(b, make([]byte, 64)...) // the next box, as zeros
}

// sidecar-schema §1.2, ADR 0024: the signature check decides photos and
// documents from the bytes, before ffprobe, and leaves everything else to it.
func TestSniff(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		name   string
		data   []byte
		kind   string // "" = left to ffprobe
		ctype  string
		probed string
		reason string // a rejection
	}{
		{"pdf", []byte("%PDF-1.7\n%\xe2\xe3\xcf\xd3\n1 0 obj\n"), "document", "application/pdf", "pdf/none/none", ""},
		{"docx", zipOf(t, "[Content_Types].xml", "<Types/>", "word/document.xml", "<w/>"), "document",
			"application/vnd.openxmlformats-officedocument.wordprocessingml.document", "docx/none/none", ""},
		{"xlsx", zipOf(t, "[Content_Types].xml", "<Types/>", "xl/workbook.xml", "<x/>"), "document",
			"application/vnd.openxmlformats-officedocument.spreadsheetml.sheet", "xlsx/none/none", ""},
		{"odt", zipOf(t, "mimetype", "application/vnd.oasis.opendocument.text", "content.xml", "<o/>"), "document",
			"application/vnd.oasis.opendocument.text", "odt/none/none", ""},
		{"plain zip", zipOf(t, "evil.html", "<script>"), "", "", "", ReasonContainerNotAllowed},
		{"zip claiming an unknown odf type", zipOf(t, "mimetype", "application/x-evil"), "", "", "", ReasonContainerNotAllowed},
		{"damaged zip", []byte("PK\x03\x04garbage"), "", "", "", ReasonUnrecognised},
		{"heic", ftyp("heic", "mif1", "heic"), "image", "image/heic", "heif/none/none", ""},
		{"heif by compatible brand", ftyp("msf1", "msf1", "hevc"), "image", "image/heic", "heif/none/none", ""},
		{"avif", ftyp("avif", "mif1", "avif"), "image", "image/avif", "avif/none/none", ""},
		{"avif listing mif1 first", ftyp("mif1", "mif1", "avif"), "image", "image/avif", "avif/none/none", ""},
		{"mp4 is ffprobe's", ftyp("isom", "isom", "mp42"), "", "", "", ""},
		{"text", []byte("Grandpa's bicycle story\r\n\tTranscript, 1987. Ünïcödé ✓\f"), "document", "text/plain; charset=utf-8", "txt/none/none", ""},
		{"text with BOM", []byte("\xef\xbb\xbfHello"), "document", "text/plain; charset=utf-8", "txt/none/none", ""},
		{"NUL is not text", []byte("Hello\x00world"), "", "", "", ""},
		{"ESC is not text", []byte("Hello\x1b[31mworld"), "", "", "", ""},
		{"invalid UTF-8 is not text", []byte("Hello \xff\xfe world"), "", "", "", ""},
		{"empty", nil, "", "", "", ""},
	}
	for _, c := range cases {
		p := filepath.Join(dir, strings.ReplaceAll(c.name, " ", "_"))
		if err := os.WriteFile(p, c.data, 0o600); err != nil {
			t.Fatal(err)
		}
		res, err := sniff(p)
		if c.reason != "" {
			var ue *UnsupportedError
			if !errors.As(err, &ue) || ue.Reason != c.reason {
				t.Errorf("%s: err = %v, want %s", c.name, err, c.reason)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if c.kind == "" {
			if res != nil {
				t.Errorf("%s: sniffed as %+v, want ffprobe to decide", c.name, res)
			}
			continue
		}
		if res == nil || res.Kind != c.kind || res.ContentType != c.ctype || res.ProbedContainer != c.probed || res.DurationSeconds != nil {
			t.Errorf("%s: got %+v", c.name, res)
			continue
		}
		if !sidecar.WhitelistedType(res.Kind, res.ContentType) {
			t.Errorf("%s: %s %s is not on the sidecar whitelist", c.name, res.Kind, res.ContentType)
		}
	}
}

// A text file larger than the bound is not a document; ffprobe rejects it.
func TestSniffTextBound(t *testing.T) {
	p := filepath.Join(t.TempDir(), "big.txt")
	if err := os.WriteFile(p, bytes.Repeat([]byte("a"), maxTextBytes+1), 0o600); err != nil {
		t.Fatal(err)
	}
	if res, err := sniff(p); res != nil || err != nil {
		t.Fatalf("got %+v %v", res, err)
	}
}

// sidecar-schema §1.2, ADR 0024 §3: ffprobe confirms JPEG, PNG, WebP and GIF;
// other image formats it knows are refused. Images get no duration, and the
// whole import path (not just the probe) files them as photos.
func TestImportImagesAndDocuments(t *testing.T) {
	testmedia.Require(t)
	dir := t.TempDir()
	pdf := filepath.Join(dir, "letter.bin")
	if err := os.WriteFile(pdf, []byte("%PDF-1.4\n1 0 obj << >> endobj\ntrailer << >>\n%%EOF\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		src, kind, ext, ctype, container string
		inline                           bool
	}{
		{testmedia.Still(t, dir, "a.jpg"), "image", "jpg", "image/jpeg", "jpeg/mjpeg/none", true},
		{testmedia.Still(t, dir, "a.png"), "image", "png", "image/png", "png/png/none", true},
		{testmedia.Still(t, dir, "a.webp"), "image", "webp", "image/webp", "webp/webp/none", true},
		{testmedia.Still(t, dir, "a.gif"), "image", "gif", "image/gif", "gif/gif/none", true},
		{pdf, "document", "pdf", "application/pdf", "pdf/none/none", true},
	}
	in := newIngester(t)
	for _, c := range cases {
		// The client's name says nothing: every file is renamed to .dat first.
		renamed := c.src + ".dat"
		if err := os.Rename(c.src, renamed); err != nil {
			t.Fatal(err)
		}
		res, err := in.ImportFile(context.Background(), renamed, ImportOptions{Precision: "unknown"})
		if err != nil {
			t.Fatalf("%s: %v", filepath.Base(c.src), err)
		}
		m := res.Memory
		if m.Kind != c.kind || m.Ext() != c.ext || m.ContentType != c.ctype || m.ProbedContainer != c.container ||
			m.DurationSeconds != nil || m.Inline() != c.inline {
			t.Errorf("%s: kind=%s ext=%s type=%s container=%s duration=%v inline=%v", filepath.Base(c.src),
				m.Kind, m.Ext(), m.ContentType, m.ProbedContainer, m.DurationSeconds, m.Inline())
		}
		if err := m.Validate(); err != nil {
			t.Errorf("%s: %v", filepath.Base(c.src), err)
		}
	}

	for _, name := range []string{"a.bmp", "a.tiff"} {
		_, err := in.ImportFile(context.Background(), testmedia.Still(t, dir, name), ImportOptions{Precision: "unknown"})
		var ue *UnsupportedError
		if !errors.As(err, &ue) || ue.Reason != ReasonContainerNotAllowed {
			t.Errorf("%s: err = %v, want container_not_allowed", name, err)
		}
	}
	incomingEmpty(t, in.Root)
}
