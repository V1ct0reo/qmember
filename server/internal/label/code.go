package label

import (
	"errors"
	"fmt"
	"math"
	"net/url"
	"slices"
	"strings"

	qr "github.com/piglig/go-qr"
)

// ErrAddress means the viewer's address can't be put into a printed code.
var ErrAddress = errors.New("the viewer address can't be put into a QR code: it must be http(s)://<host>, without a path, in letters, digits, '-', '.' and ':'")

// URL is the exact string of a printed code (ADR 0003, ADR 0014): the whole
// address in upper case, which the QR alphanumeric mode packs tightly and
// the viewer's normalisation accepts. kind is "m" or "g". A path in base
// would break by upper-casing it, and an IPv6 address has no place in the
// alphanumeric set: both are refused rather than printed.
func URL(base, kind, slug string) (string, error) {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.User != nil {
		return "", ErrAddress
	}
	text := strings.ToUpper(u.Scheme + "://" + u.Host + "/" + kind + "/" + slug)
	if _, err := qr.MakeAlphanumeric(text); err != nil {
		return "", ErrAddress
	}
	return text, nil
}

// quiet is the light border of a code, in modules, part of its size.
const quiet = 4

// code is an encoded QR symbol.
type code struct {
	n       int // modules per side, without the quiet zone
	version int
	ec      string
	dark    func(x, y int) bool
	marks   []int // centres of the alignment marks, on both axes
}

// encode makes the symbol of text: alphanumeric mode, error correction Q, or
// H when an icon takes the middle. The level is not raised where a higher
// one would fit too, so label.json records what the contract says.
func encode(text string, icon bool) (code, error) {
	seg, err := qr.MakeAlphanumeric(text)
	if err != nil {
		return code{}, err
	}
	level, name := qr.Quartile, "Q"
	if icon {
		level, name = qr.High, "H"
	}
	q, err := qr.EncodeSegments([]*qr.QrSegment{seg}, level, qr.MinVersion, qr.MaxVersion, -1, false)
	if err != nil {
		return code{}, err
	}
	c := code{n: q.Size(), version: (q.Size() - 17) / 4, ec: name, dark: q.Module}
	c.marks = alignment(c.version, c.n)
	return c, nil
}

// alignment returns the coordinates of the alignment marks' centres (ISO/IEC
// 18004 annex E); every pair of them is a mark, except on a finder.
func alignment(version, n int) []int {
	if version == 1 {
		return nil
	}
	count := version/7 + 2
	step := (version*8 + count*3 + 5) / (count*4 - 4) * 2
	out := make([]int, count)
	out[0] = 6
	for i := count - 1; i > 0; i-- {
		out[i] = n - 7 - (count-1-i)*step
	}
	return out
}

// eyeRadius are the corner radii of a finder's three squares (7, 5 and 3
// modules wide).
var eyeRadius = map[string][3]float64{"square": {0, 0, 0}, "round": {2, 1.1, 0.9}, "circle": {3.5, 2.5, 1.5}}

// svg draws the symbol with its quiet zone in units of one module, the
// origin at the quiet zone's corner.
//
// The styles stay inside what scanners take (ADR 0025): a dot fills at
// least 0.92 of its module, finders keep their 7-5-3 rings, alignment marks
// are one solid shape because loose dots there are missed, and the icon
// clears about 7 % of the area, which level H more than makes up for.
func (c code) svg(l Look, ink, paper string) string {
	hole := 0
	if l.Icon != "" {
		hole = int(math.Round(float64(c.n)*0.25)) | 1
	}
	h0 := (c.n - hole) / 2
	inHole := func(x, y int) bool { return x >= h0 && x < h0+hole && y >= h0 && y < h0+hole }
	finder := func(x, y int) bool {
		return (x < 7 && y < 7) || (x >= c.n-7 && y < 7) || (x < 7 && y >= c.n-7)
	}

	var d, solid strings.Builder
	r := eyeRadius[l.Eyes]
	rings := func(b *strings.Builder, x, y, size int, r [3]float64) {
		fx, fy, s := float64(x+quiet), float64(y+quiet), float64(size)
		// Alternating directions: the same picture under either fill rule.
		roundRect(b, fx, fy, s, r[0], false)
		roundRect(b, fx+1, fy+1, s-2, r[1], true)
		roundRect(b, fx+2, fy+2, s-4, r[2], false)
	}
	for _, at := range [][2]int{{0, 0}, {c.n - 7, 0}, {0, c.n - 7}} {
		rings(&solid, at[0], at[1], 7, r)
	}
	drawn := map[[2]int]bool{} // modules covered by a solid alignment mark
	if l.Dots != "square" {
		for _, y := range c.marks {
			for _, x := range c.marks {
				if finder(x, y) || inHole(x-2, y-2) || inHole(x+2, y+2) || inHole(x-2, y+2) || inHole(x+2, y-2) {
					continue
				}
				rings(&solid, x-2, y-2, 5, [3]float64{r[0] * 0.7, r[1] * 0.6, r[2] * 0.33})
				for i := 0; i < 25; i++ {
					drawn[[2]int{x - 2 + i%5, y - 2 + i/5}] = true
				}
			}
		}
	}
	dot := func(x, y int) bool {
		return x >= 0 && y >= 0 && x < c.n && y < c.n && c.dark(x, y) && !finder(x, y) && !inHole(x, y) && !drawn[[2]int{x, y}]
	}
	if l.Dots == "square" {
		outlineModules(&d, c.n, dot)
	} else {
		for y := 0; y < c.n; y++ {
			for x := 0; x < c.n; x++ {
				if !dot(x, y) {
					continue
				}
				if l.Dots == "round" {
					fmt.Fprintf(&d, "M%s %sa.46 .46 0 1 0 .92 0a.46 .46 0 1 0-.92 0z", num(float64(x+quiet)+0.04), num(float64(y+quiet)+0.5))
				} else {
					fmt.Fprintf(&d, "M%s %sh.4q.27 0 .27 .27v.4q0 .27-.27 .27h-.4q-.27 0-.27-.27v-.4q0-.27 .27-.27z", num(float64(x+quiet)+0.3), num(float64(y+quiet)+0.03))
				}
			}
		}
	}
	out := `<path d="` + d.String() + solid.String() + `" fill="` + ink + `"/>`
	if hole > 0 {
		out += fmt.Sprintf(`<g transform="translate(%s %s) scale(%s)" fill="%s">%s</g>`,
			num(float64(quiet+h0)+0.5), num(float64(quiet+h0)+0.5), num(float64(hole-1)/24), ink, strings.ReplaceAll(icons[l.Icon], "PAPER", paper))
	}
	return out
}

// icons are drawn in a square of 24.
var icons = map[string]string{
	"heart":  `<path d="M12 20.5s-7.5 -4.6 -7.5 -10A4.2 4.2 0 0 1 12 8a4.2 4.2 0 0 1 7.5 2.5c0 5.4 -7.5 10 -7.5 10z"/>`,
	"flower": `<circle cx="12" cy="6.3" r="3.7"/><circle cx="17.4" cy="10.2" r="3.7"/><circle cx="15.3" cy="16.6" r="3.7"/><circle cx="8.7" cy="16.6" r="3.7"/><circle cx="6.6" cy="10.2" r="3.7"/><circle cx="12" cy="12" r="2.4" fill="PAPER"/>`,
	"note":   `<path d="M9.5 4.5L19 3v12.2a3 3 0 1 1 -2 -2.8V6.7l-5.5 .9v9.1a3 3 0 1 1 -2 -2.8z"/>`,
	"play":   `<path d="M7.5 4.5v15l12.5 -7.5z"/>`,
	"star":   `<path d="M12 3l2.7 5.7 6.3 .8 -4.6 4.3 1.2 6.2 -5.6 -3.1L6.4 20l1.2 -6.2L3 9.5l6.3 -.8z"/>`,
}

// roundRect adds a square of side s with corners of radius r, clockwise or
// (reverse) counterclockwise.
func roundRect(b *strings.Builder, x, y, s, r float64, reverse bool) {
	in := s - 2*r
	switch {
	case r == 0 && !reverse:
		fmt.Fprintf(b, "M%s %sh%sv%sh%sz", num(x), num(y), num(s), num(s), num(-s))
	case r == 0:
		fmt.Fprintf(b, "M%s %sv%sh%sv%sz", num(x), num(y), num(s), num(s), num(-s))
	default:
		// side(dx, dy) then a quarter turn, four times.
		dirs := [4][2]float64{{1, 0}, {0, 1}, {-1, 0}, {0, -1}}
		sweep := 1
		x0 := x + r
		if reverse {
			dirs, sweep, x0 = [4][2]float64{{-1, 0}, {0, 1}, {1, 0}, {0, -1}}, 0, x+s-r
		}
		fmt.Fprintf(b, "M%s %s", num(x0), num(y))
		for i, dir := range dirs {
			next := dirs[(i+1)%4]
			fmt.Fprintf(b, "l%s %sa%s %s 0 0 %d %s %s", num(dir[0]*in), num(dir[1]*in), num(r), num(r), sweep,
				num((dir[0]+next[0])*r), num((dir[1]+next[1])*r))
		}
		b.WriteByte('z')
	}
}

// outlineModules traces the borders of the connected dark areas, so that a
// printer sees one shape and no hairlines between neighbouring modules. The
// dark side is always on the right, which makes holes run the other way.
func outlineModules(b *strings.Builder, n int, dark func(x, y int) bool) {
	type point struct{ x, y int }
	edges := map[point][]point{} // start → ends
	var starts []point
	add := func(x0, y0, x1, y1 int) {
		p := point{x0, y0}
		edges[p] = append(edges[p], point{x1, y1})
		starts = append(starts, p)
	}
	for y := 0; y < n; y++ {
		for x := 0; x < n; x++ {
			if !dark(x, y) {
				continue
			}
			if !dark(x, y-1) {
				add(x, y, x+1, y)
			}
			if !dark(x+1, y) {
				add(x+1, y, x+1, y+1)
			}
			if !dark(x, y+1) {
				add(x+1, y+1, x, y+1)
			}
			if !dark(x-1, y) {
				add(x, y+1, x, y)
			}
		}
	}
	sign := func(v int) int { return min(1, max(-1, v)) }
	for _, start := range starts {
		for len(edges[start]) > 0 {
			fmt.Fprintf(b, "M%d %d", start.x+quiet, start.y+quiet)
			at, dir, run := start, point{}, 0
			flush := func() {
				if run > 0 && dir.x != 0 {
					fmt.Fprintf(b, "h%d", dir.x*run)
				} else if run > 0 {
					fmt.Fprintf(b, "v%d", dir.y*run)
				}
				run = 0
			}
			for {
				ends := edges[at]
				// Where two dark areas touch at a corner, turn right: each
				// stays its own shape.
				i := max(0, slices.IndexFunc(ends, func(e point) bool {
					return e.x-at.x == -dir.y && e.y-at.y == dir.x
				}))
				to := ends[i]
				edges[at] = slices.Delete(slices.Clone(ends), i, i+1)
				if d := (point{sign(to.x - at.x), sign(to.y - at.y)}); d != dir {
					flush()
					dir = d
				}
				run++
				if at = to; at == start {
					break
				}
			}
			flush()
			b.WriteByte('z')
		}
	}
}
