package admin

import (
	"fmt"
	"html/template"
	"strings"

	qr "github.com/piglig/go-qr"
)

// The QR codes of invite links (ADR 0023 §2), from the one encoder ADR 0014
// names, on the server only: the APK has no encoder. An invite link is a
// screen-to-camera code, not print, so it is byte mode at EC level M (the
// print contract of ADR 0014, uppercase alphanumeric at EC-Q, is for slugs).

// qrQuietZone is the 4-module light border the QR standard asks for.
const qrQuietZone = 4

// QRModules encodes text and returns its modules (true = dark), without the
// quiet zone.
func QRModules(text string) ([][]bool, error) {
	code, err := qr.EncodeText(text, qr.Medium)
	if err != nil {
		return nil, err
	}
	n := code.Size()
	out := make([][]bool, n)
	for y := 0; y < n; y++ {
		out[y] = make([]bool, n)
		for x := 0; x < n; x++ {
			out[y][x] = code.Module(x, y)
		}
	}
	return out, nil
}

// QRSVG renders text as an inline SVG element for an admin page: one path of
// horizontal runs, the quiet zone included, no script and no style
// attribute (the admin CSP allows neither). The page's stylesheet sizes it
// through the class "qr".
func QRSVG(text string) (template.HTML, error) {
	mods, err := QRModules(text)
	if err != nil {
		return "", err
	}
	n := len(mods) + 2*qrQuietZone
	var d strings.Builder
	for y, row := range mods {
		for x := 0; x < len(row); {
			if !row[x] {
				x++
				continue
			}
			start := x
			for x < len(row) && row[x] {
				x++
			}
			fmt.Fprintf(&d, "M%d %dh%dv1h-%dz", start+qrQuietZone, y+qrQuietZone, x-start, x-start)
		}
	}
	svg := fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" class="qr" viewBox="0 0 %d %d" role="img" aria-label="QR code of the invite link" shape-rendering="crispEdges">`+
		`<rect width="%d" height="%d" fill="#ffffff"/><path fill="#000000" d="%s"/></svg>`, n, n, n, n, d.String())
	// Only numbers and fixed text went into it.
	return template.HTML(svg), nil
}

// QRTerminal renders text for a terminal with a dark background: two module
// rows per line in half blocks, light modules drawn, the quiet zone
// included.
func QRTerminal(text string) (string, error) {
	mods, err := QRModules(text)
	if err != nil {
		return "", err
	}
	n := len(mods)
	light := func(x, y int) bool {
		x, y = x-qrQuietZone, y-qrQuietZone
		return x < 0 || y < 0 || x >= n || y >= n || !mods[y][x]
	}
	total := n + 2*qrQuietZone
	var b strings.Builder
	for y := 0; y < total; y += 2 {
		for x := 0; x < total; x++ {
			top, bottom := light(x, y), y+1 < total && light(x, y+1)
			switch {
			case top && bottom:
				b.WriteString("█")
			case top:
				b.WriteString("▀")
			case bottom:
				b.WriteString("▄")
			default:
				b.WriteString(" ")
			}
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}
