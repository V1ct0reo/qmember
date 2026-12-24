package label

import (
	_ "embed"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"golang.org/x/image/font"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

//go:embed fonts/Fraunces-SemiBold.ttf
var fraunces []byte

//go:embed fonts/Figtree-Regular.ttf
var figtree []byte

//go:embed fonts/Figtree-SemiBold.ttf
var figtreeSemiBold []byte

// face is one embedded font. Lengths are in font units; a size in
// millimetres is the length of one em.
type face struct {
	font        *sfnt.Font
	upem        int
	ascent, sum float64 // of one em: the ascent, and ascent + descent

	mu     sync.Mutex // guards what follows
	buf    sfnt.Buffer
	glyphs map[rune]*glyph
}

type glyph struct {
	index   sfnt.GlyphIndex
	advance int
	outline sfnt.Segments
}

// The faces, parsed when the first label is drawn.
var faces = sync.OnceValue(func() (f struct{ serif, sans, sansBold *face }) {
	f.serif, f.sans, f.sansBold = mustFace(fraunces), mustFace(figtree), mustFace(figtreeSemiBold)
	return f
})

func mustFace(ttf []byte) *face {
	f, err := sfnt.Parse(ttf)
	if err != nil {
		panic("label: an embedded font is broken: " + err.Error()) // a build fault, caught by every test
	}
	fc := &face{font: f, upem: int(f.UnitsPerEm()), glyphs: map[rune]*glyph{}}
	m, err := f.Metrics(&fc.buf, fc.ppem(), font.HintingNone)
	if err != nil {
		panic("label: an embedded font is broken: " + err.Error())
	}
	em := float64(fc.upem) * 64
	fc.ascent, fc.sum = float64(m.Ascent)/em, float64(m.Ascent+m.Descent)/em
	return fc
}

// ppem makes one pixel one font unit, so outlines come out unscaled.
func (f *face) ppem() fixed.Int26_6 { return fixed.I(f.upem) }

// glyph returns the outline of r, or nil if the font has none. f.mu is held.
func (f *face) glyph(r rune) *glyph {
	if g, ok := f.glyphs[r]; ok {
		return g
	}
	var g *glyph
	if i, err := f.font.GlyphIndex(&f.buf, r); err == nil && i != 0 {
		segs, err := f.font.LoadGlyph(&f.buf, i, f.ppem(), nil)
		adv, err2 := f.font.GlyphAdvance(&f.buf, i, f.ppem(), font.HintingNone)
		if err == nil && err2 == nil {
			g = &glyph{index: i, advance: adv.Round(), outline: append(sfnt.Segments(nil), segs...)}
		}
	}
	f.glyphs[r] = g
	return g
}

// clean keeps the characters the font has: a label never fails because of
// what somebody typed. White space becomes one space.
func (f *face) clean(s string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	kept := strings.Map(func(r rune) rune {
		if r != ' ' && f.glyph(r) == nil {
			if strings.ContainsRune("\t\n\u00a0\u2009\u202f", r) {
				return ' '
			}
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(kept), " ")
}

// walk calls fn for every glyph of s with its position, in font units,
// kerning and letter spacing (in em) applied, and returns the width.
func (f *face) walk(s string, spacing float64, fn func(g *glyph, x int)) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	extra := int(spacing * float64(f.upem))
	x, prev := 0, (*glyph)(nil)
	for _, r := range s {
		g := f.glyph(r)
		if g == nil {
			continue
		}
		if prev != nil {
			x += extra
			if k, err := f.font.Kern(&f.buf, prev.index, g.index, f.ppem(), font.HintingNone); err == nil {
				x += k.Round()
			}
		}
		if fn != nil {
			fn(g, x)
		}
		x += g.advance
		prev = g
	}
	return x
}

// width is the length of s in em.
func (f *face) width(s string, spacing float64) float64 {
	return float64(f.walk(s, spacing, nil)) / float64(f.upem)
}

// outline is s as path data in font units, the baseline at y 0. The
// contours may overlap; they are made for the nonzero fill rule. Everything
// is relative to the point before it, which keeps a page of labels small.
func (f *face) outline(s string, spacing float64) string {
	var d pathData
	x, y, sx, sy := 0, 0, 0, 0 // the pen, and where the contour began
	f.walk(s, spacing, func(g *glyph, at int) {
		open := false
		end := func() {
			if open {
				d.op('z')
				x, y = sx, sy
			}
		}
		for _, seg := range g.outline {
			n := 1
			switch seg.Op {
			case sfnt.SegmentOpMoveTo:
				end()
				open = true
				d.op('m')
			case sfnt.SegmentOpLineTo:
				d.op('l')
			case sfnt.SegmentOpQuadTo:
				d.op('q')
				n = 2
			case sfnt.SegmentOpCubeTo:
				d.op('c')
				n = 3
			}
			px, py := 0, 0
			for _, p := range seg.Args[:n] {
				px, py = p.X.Round()+at, p.Y.Round()
				d.num(strconv.Itoa(px - x))
				d.num(strconv.Itoa(py - y))
			}
			if x, y = px, py; seg.Op == sfnt.SegmentOpMoveTo {
				sx, sy = x, y
			}
		}
		end()
	})
	return d.String()
}

// pathData writes path commands and numbers with a space only where two
// numbers would run together.
type pathData struct {
	strings.Builder
	afterNum bool
}

func (d *pathData) op(c byte) {
	d.WriteByte(c)
	d.afterNum = false
}

func (d *pathData) num(s string) {
	if d.afterNum && s[0] != '-' {
		d.WriteByte(' ')
	}
	d.WriteString(s)
	d.afterNum = true
}

// wrap breaks s into lines of at most max em: at spaces, else after one of
// the characters in after, else anywhere (a word longer than the line).
func (f *face) wrap(s string, spacing, max float64, after string) []string {
	var lines []string
	line := ""
	fits := func(s string) bool { return f.width(strings.TrimRight(s, " "), spacing) <= max+1e-9 }
	for _, piece := range pieces(s, after) {
		if fits(line + piece) {
			line += piece
			continue
		}
		if line != "" {
			lines, line = append(lines, strings.TrimRight(line, " ")), ""
		}
		for !fits(piece) {
			cut := 0
			for i, r := range piece {
				if end := i + utf8.RuneLen(r); cut == 0 || fits(piece[:end]) {
					cut = end
				} else {
					break
				}
			}
			if cut >= len(piece) {
				break
			}
			lines, piece = append(lines, piece[:cut]), piece[cut:]
		}
		line = piece
	}
	if line = strings.TrimRight(line, " "); line != "" {
		lines = append(lines, line)
	}
	return lines
}

// pieces splits s after every space and every character of after.
func pieces(s, after string) []string {
	var out []string
	start := 0
	for i, r := range s {
		if r == ' ' || strings.ContainsRune(after, r) {
			end := i + utf8.RuneLen(r)
			out, start = append(out, s[start:end]), end
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// truncate cuts lines to n and ends the last one in "…" if anything was
// lost.
func (f *face) truncate(lines []string, n int, spacing, max float64) []string {
	if len(lines) <= n {
		return lines
	}
	if n == 0 {
		return nil
	}
	last := []rune(lines[n-1])
	for len(last) > 0 && f.width(strings.TrimRight(string(last), " .,;:-")+"…", spacing) > max {
		last = last[:len(last)-1]
	}
	return append(append([]string{}, lines[:n-1]...), strings.TrimRight(string(last), " .,;:-")+"…")
}
