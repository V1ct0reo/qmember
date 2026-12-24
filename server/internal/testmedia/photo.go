package testmedia

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/jpeg"
	"testing"
)

// GPSMark is a string inside the position block of PhotoWithGPS: whatever
// still holds it, or "Exif", has not been cleaned.
const GPSMark = "GPS-MARK"

// PhotoWithGPS is a JPEG as a phone writes it, by hand so that it needs no
// tool: stored w×h with its left half red and its right half blue, an EXIF
// block with a GPS position and the given orientation, and a comment. With
// orientation 6 it is shown turned a quarter clockwise: h×w, red on top.
func PhotoWithGPS(t testing.TB, w, h, orientation int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			c := color.RGBA{R: 220, A: 255}
			if x >= w/2 {
				c = color.RGBA{B: 220, A: 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var pic bytes.Buffer
	if err := jpeg.Encode(&pic, img, nil); err != nil {
		t.Fatal(err)
	}
	be := binary.BigEndian
	entry := func(tag, typ uint16, count, value uint32) []byte {
		b := be.AppendUint16(nil, tag)
		b = be.AppendUint16(b, typ)
		b = be.AppendUint32(b, count)
		return be.AppendUint32(b, value)
	}
	// TIFF: IFD0 at 8 with the orientation and a pointer to the GPS IFD at
	// 38, whose latitude (3 rationals) and method follow it.
	tiff := append([]byte("MM\x00\x2a"), 0, 0, 0, 8)
	tiff = be.AppendUint16(tiff, 2)
	tiff = append(tiff, entry(0x0112, 3, 1, uint32(orientation)<<16)...)
	tiff = append(tiff, entry(0x8825, 4, 1, 38)...)
	tiff = be.AppendUint32(tiff, 0)
	tiff = be.AppendUint16(tiff, 3)
	tiff = append(tiff, entry(1, 2, 2, uint32('N')<<24)...)
	tiff = append(tiff, entry(2, 5, 3, 80)...)
	tiff = append(tiff, entry(0x1b, 7, uint32(len(GPSMark)), 104)...)
	tiff = be.AppendUint32(tiff, 0)
	for _, v := range []uint32{48, 1, 8, 1, 14, 1} {
		tiff = be.AppendUint32(tiff, v)
	}
	tiff = append(tiff, GPSMark...)

	segment := func(marker byte, data []byte) []byte {
		b := be.AppendUint16([]byte{0xff, marker}, uint16(len(data)+2))
		return append(b, data...)
	}
	out := append([]byte{}, pic.Bytes()[:2]...)
	out = append(out, segment(0xe1, append([]byte("Exif\x00\x00"), tiff...))...)
	out = append(out, segment(0xfe, []byte("comment "+GPSMark))...)
	return append(out, pic.Bytes()[2:]...)
}

// VideoArgs writes an MP4 from ffmpeg's lavfi source src, with extra output
// arguments.
func VideoArgs(t testing.TB, dir, name, src string, extra ...string) string {
	t.Helper()
	Require(t)
	args := append([]string{"-f", "lavfi", "-i", src, "-c:v", "mpeg4", "-q:v", "3"}, extra...)
	run(t, dir, append(args, "-f", "mp4", name)...)
	return dir + "/" + name
}

// Rotated copies a video with a display rotation of 90 degrees, as a phone
// held upright records it.
func Rotated(t testing.TB, dir, video, name string) string {
	t.Helper()
	run(t, dir, "-display_rotation", "90", "-i", video, "-c", "copy", name)
	return dir + "/" + name
}
