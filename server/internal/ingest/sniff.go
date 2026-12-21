package ingest

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"strings"
	"unicode/utf8"
)

// maxTextBytes bounds a plain-text document (sidecar-schema §1.2, ADR 0024).
const maxTextBytes = 16 << 20

// sniff is the signature check of the type gate (sidecar-schema §1.2, ADR
// 0024). It runs before ffprobe, because ffprobe can't read PDFs and office
// files and reports a HEIC or AVIF photo as an MP4. It decides from the bytes
// only, never from a file name.
//
// It returns (result, nil) for a photo or document it recognises, (nil, err)
// for a file it rejects (an unknown ZIP), and (nil, nil) when the file is for
// ffprobe to decide.
func sniff(path string) (*ProbeResult, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	head := make([]byte, 512)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return nil, err
	}
	head = head[:n]

	switch {
	case bytes.HasPrefix(head, []byte("%PDF-")):
		return still("document", "pdf", "application/pdf", "pdf/none/none"), nil
	case bytes.HasPrefix(head, []byte("PK\x03\x04")):
		return sniffZip(f, fi.Size())
	}
	if r := sniffISOBMFF(head); r != nil {
		return r, nil
	}
	if fi.Size() > 0 && fi.Size() <= maxTextBytes && plausibleText(head) {
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		data, err := io.ReadAll(f)
		if err != nil {
			return nil, err
		}
		if isPlainText(data) {
			return still("document", "txt", "text/plain; charset=utf-8", "txt/none/none"), nil
		}
	}
	return nil, nil
}

func still(kind, ext, contentType, probed string) *ProbeResult {
	return &ProbeResult{Kind: kind, Ext: ext, ContentType: contentType, ProbedContainer: probed}
}

// officeTypes maps an OpenDocument `mimetype` entry to its extension.
var odfTypes = map[string]string{
	"application/vnd.oasis.opendocument.text":         "odt",
	"application/vnd.oasis.opendocument.spreadsheet":  "ods",
	"application/vnd.oasis.opendocument.presentation": "odp",
}

// ooxmlParts maps the main part of an Office Open XML package to its
// extension and type.
var ooxmlParts = []struct{ part, ext, contentType string }{
	{"word/document.xml", "docx", "application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
	{"xl/workbook.xml", "xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"},
	{"ppt/presentation.xml", "pptx", "application/vnd.openxmlformats-officedocument.presentationml.presentation"},
}

// sniffZip accepts an OpenDocument or Office Open XML file and rejects every
// other ZIP. It reads the central directory only, plus the tiny `mimetype`
// entry of an OpenDocument file; nothing is extracted to disk.
func sniffZip(r io.ReaderAt, size int64) (*ProbeResult, error) {
	notAllowed := &UnsupportedError{Reason: ReasonContainerNotAllowed, Detail: "zip"}
	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, &UnsupportedError{Reason: ReasonUnrecognised, Detail: "damaged zip"}
	}
	names := make(map[string]*zip.File, len(zr.File))
	for _, zf := range zr.File {
		names[zf.Name] = zf
	}
	if mt, ok := names["mimetype"]; ok && mt.UncompressedSize64 < 128 {
		rc, err := mt.Open()
		if err == nil {
			b, _ := io.ReadAll(io.LimitReader(rc, 128))
			rc.Close()
			if ext, ok := odfTypes[strings.TrimSpace(string(b))]; ok {
				return still("document", ext, strings.TrimSpace(string(b)), ext+"/none/none"), nil
			}
		}
	}
	if _, ok := names["[Content_Types].xml"]; ok {
		for _, p := range ooxmlParts {
			if _, ok := names[p.part]; ok {
				return still("document", p.ext, p.contentType, p.ext+"/none/none"), nil
			}
		}
	}
	return nil, notAllowed
}

var (
	heifBrands = map[string]bool{"heic": true, "heix": true, "heim": true, "heis": true, "mif1": true, "msf1": true}
	avifBrands = map[string]bool{"avif": true, "avis": true}
)

// sniffISOBMFF recognises HEIF/HEIC and AVIF photos by their `ftyp` box. A
// file with an AVIF brand is AVIF even when it also lists mif1. Any other
// ISO-BMFF file (MP4, MOV, 3GP, M4A) is left to ffprobe.
func sniffISOBMFF(head []byte) *ProbeResult {
	if len(head) < 16 || string(head[4:8]) != "ftyp" {
		return nil
	}
	boxLen := int(binary.BigEndian.Uint32(head[0:4]))
	if boxLen < 16 || boxLen > len(head) {
		boxLen = len(head)
	}
	brands := []string{string(head[8:12])}
	for i := 16; i+4 <= boxLen; i += 4 {
		brands = append(brands, string(head[i:i+4]))
	}
	var heif bool
	for _, b := range brands {
		if avifBrands[b] {
			return still("image", "avif", "image/avif", "avif/none/none")
		}
		heif = heif || heifBrands[b]
	}
	if heif {
		return still("image", "heic", "image/heic", "heif/none/none")
	}
	return nil
}

// plausibleText is a cheap first look at the start of a file, before the
// whole file is read: no NUL byte and no other disallowed control character.
// A cut-off multi-byte sequence at the end of head is fine.
func plausibleText(head []byte) bool {
	for _, c := range head {
		if c < 0x20 && c != '\t' && c != '\n' && c != '\r' && c != '\f' {
			return false
		}
		if c == 0x7f {
			return false
		}
	}
	return true
}

// isPlainText reports whether data is valid UTF-8 without NUL and without
// control characters other than tab, line feed, carriage return and form
// feed (sidecar-schema §1.2). A UTF-8 byte order mark is allowed.
func isPlainText(data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	return plausibleText(data)
}
