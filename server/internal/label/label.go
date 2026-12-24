package label

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Limits of a printable label (ADR 0025).
const (
	minCodeMM   = 17.0
	minModuleMM = 0.4
	minContrast = 4.5
)

// Problems of a label that is drawn but can't be printed (api.md §3.14).
const (
	ProblemContrast = "contrast"
	ProblemTooSmall = "too_small"
)

// Spec is everything one label says.
type Spec struct {
	URL     string // the exact text of the code, from URL
	Address string // where to type the slug, e.g. "example.invalid/c"
	Slug    string // canonical, date included
	Title   string
	Line    string // the person's own line
	Date    string
	Year    int // of the target, for its decade's colours; 0 without a date
	Look    Look
	Format  Format
}

// Label is a drawn label.
type Label struct {
	SVG      string
	CodeMM   float64 // the code's width, quiet zone included
	ModuleMM float64
	Problem  string // "" for none
	Version  int    // of the QR symbol
	EC       string // its error correction level
}

// decades are the deep and the wash colour of each period.
var decades = []struct {
	until       int // the first year after it
	deep, paper string
}{
	{1950, "#574e45", "#f5f2ef"},
	{1960, "#624b2f", "#f9f1e9"},
	{1970, "#5b5018", "#f6f3e4"},
	{1980, "#704420", "#fef0e5"},
	{1990, "#713f45", "#ffeeef"},
	{2000, "#5c4569", "#f7f0fb"},
	{2010, "#325371", "#eaf4fe"},
	{2020, "#1f5a5c", "#e7f6f7"},
	{math.MaxInt, "#3e5838", "#edf6eb"},
}

func colours(l Look, year int) (ink, paper string) {
	deep, wash := "#554f42", "#f5f2ee" // no date
	if year != 0 {
		for _, d := range decades {
			if year < d.until {
				deep, wash = d.deep, d.paper
				break
			}
		}
	}
	ink, paper = l.Ink, l.Paper
	if ink == ColourDecade {
		ink = deep
	}
	if paper == ColourDecade {
		paper = wash
	}
	return ink, paper
}

// luminance is the relative luminance of WCAG 2.
func luminance(hex string) float64 {
	v, _ := strconv.ParseUint(hex[1:], 16, 32)
	lin := func(b uint64) float64 {
		c := float64(b&0xff) / 255
		if c <= 0.03928 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*lin(v>>16) + 0.7152*lin(v>>8) + 0.0722*lin(v)
}

// num writes a length with at most four decimals.
func num(f float64) string {
	s := strconv.FormatFloat(math.Round(f*1e4)/1e4, 'f', -1, 64)
	if s == "-0" {
		return "0"
	}
	return s
}

// Spacing inside a label, in millimetres.
const (
	padding  = 2.8
	sideGap  = 2.2 // between the code and words beside it
	stackGap = 1.8 // between the code and words below it
	blockGap = 0.9 // between the words' blocks
)

// block is one of a label's texts.
type block struct {
	face    *face
	text    string
	size    float64 // millimetres per em, before scaling
	leading float64
	spacing float64
	opacity float64
	breaks  string // extra characters a line may end after
	max     int    // lines
}

// words are the label's texts from top to bottom: title, own line, date,
// address, slug. The indexes matter to give way in order.
const (
	bTitle = iota
	bLine
	bDate
	bAddress
	bSlug
	nBlocks
)

func words(s Spec, layout string) [nBlocks]block {
	const many = 99
	f := faces()
	title := block{face: f.sansBold, text: s.Title, size: 3.3, leading: 1.14, opacity: 1, breaks: "-", max: 3}
	line := block{face: f.sans, text: s.Line, size: 2.7, leading: 1.2, opacity: 1, breaks: "-", max: many}
	if s.Look.Font == "serif" {
		title.face, title.size, title.leading = f.serif, 3.5, 1.12
	}
	date := block{face: f.sansBold, text: s.Date, size: 2.4, leading: 1.2, opacity: .85, max: many}
	address := block{face: f.sansBold, text: s.Address, size: 1.9, leading: 1.2, spacing: .03, opacity: .8, breaks: ".:/-", max: many}
	slug := address
	slug.text = s.Slug
	if layout == "only" {
		title.text, line.text, date.text = "", "", ""
	}
	if !s.Look.ShowDate {
		date.text = ""
	}
	if !s.Look.ShowCode {
		address.text, slug.text = "", ""
	}
	out := [nBlocks]block{title, line, date, address, slug}
	for i := range out {
		out[i].text = out[i].face.clean(out[i].text)
	}
	return out
}

// placed is a label's arrangement for one size of code and lettering.
type placed struct {
	lines [nBlocks][]string
	w, h  float64 // of the words
	fits  bool
}

// Render draws one label.
func Render(s Spec) (Label, error) {
	c, err := encode(s.URL, s.Look.Icon != "")
	if err != nil {
		return Label{}, err
	}
	f, l := s.Format, s.Look
	layout := l.Layout
	if layout == "auto" {
		layout = "stack"
		if f.W/f.H > 1.25 {
			layout = "side"
		}
	}
	blocks := words(s, layout)
	modules := float64(c.n + 2*quiet)

	// How wide the code may get, and how wide the look wants it.
	limit := min(f.W-8, f.H*0.6)
	switch layout {
	case "side":
		limit = min(f.H-6, f.W*0.52)
	case "only":
		limit = min(f.W, f.H) - 8
	}
	limit = max(minCodeMM, math.Floor(limit))
	mm := math.Round(minCodeMM + (limit-minCodeMM)*l.Size)
	scale := max(0.85, min(1.25, min(f.W, f.H)/40))

	arrange := func() placed {
		var p placed
		room := f.W - 2*padding
		if layout == "side" {
			room -= mm + sideGap
		}
		n := 0
		for i, b := range blocks {
			if b.text == "" || b.max == 0 {
				continue
			}
			size := b.size * scale
			p.lines[i] = b.face.truncate(b.face.wrap(b.text, b.spacing, room/size, b.breaks), b.max, b.spacing, room/size)
			for _, line := range p.lines[i] {
				p.w = max(p.w, b.face.width(line, b.spacing)*size)
			}
			if n++; n > 1 {
				p.h += blockGap
			}
			p.h += float64(len(p.lines[i])) * size * b.leading
		}
		height := mm
		switch {
		case n == 0:
		case layout == "side":
			height = max(mm, p.h)
		default:
			height += stackGap + p.h
		}
		p.fits = height <= f.H-2*padding+1e-6 && p.w <= room+1e-6
		return p
	}

	// When the words don't fit (api.md §3.14): the code gives way to 20 mm,
	// then the lettering to 72 %, then the code to 17 mm, then the words.
	// The code never goes below what a printer can still draw because of
	// words: better a shorter line than a code that can't be printed.
	smallest := max(minCodeMM, math.Ceil(minModuleMM*modules-1e-9))
	const smallestScale = 0.72
	p := arrange()
	for !p.fits {
		switch {
		case mm > max(20, smallest):
			mm--
		case scale > smallestScale:
			scale = max(smallestScale, scale-0.06)
		case mm > smallest:
			mm--
		default:
			if !shorten(&blocks, p) {
				p.fits = true // nothing left to give; the code alone always fits
			}
		}
		if !p.fits {
			p = arrange()
		}
	}

	ink, paper := colours(l, s.Year)
	out := Label{
		CodeMM: mm, ModuleMM: math.Round(mm/modules*1000) / 1000,
		Version: c.version, EC: c.ec,
	}
	li, lp := luminance(ink), luminance(paper)
	switch {
	case li >= lp || (lp+0.05)/(li+0.05) < minContrast:
		out.Problem = ProblemContrast
	case mm/modules < minModuleMM-1e-9:
		out.Problem = ProblemTooSmall
	}

	// The code and its words are centred together.
	x, y := (f.W-mm)/2, (f.H-mm)/2
	textX, textY := 0.0, 0.0
	if p.h > 0 {
		if layout == "side" {
			x = (f.W - mm - sideGap - p.w) / 2
			textX, textY = x+mm+sideGap, (f.H-p.h)/2
		} else {
			y = (f.H - mm - stackGap - p.h) / 2
			textY = y + mm + stackGap
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %s %s">`, num(f.W), num(f.H))
	radius := l.Radius
	if f.Sheet() {
		radius = 0 // cut along the lines: the paper's corners are square
	}
	fmt.Fprintf(&b, `<rect width="%s" height="%s" rx="%s" fill="%s"/>`, num(f.W), num(f.H), num(radius), paper)
	b.WriteString(frame(l.Frame, f, radius, l.Radius, ink))
	fmt.Fprintf(&b, `<g transform="translate(%s %s) scale(%s)">%s</g>`, num(x), num(y), strconv.FormatFloat(mm/modules, 'f', 6, 64), c.svg(l, ink, paper))
	first := true
	for i, bl := range blocks {
		if len(p.lines[i]) == 0 {
			continue
		}
		if !first {
			textY += blockGap
		}
		first = false
		size := bl.size * scale
		for _, line := range p.lines[i] {
			lx := textX
			if layout != "side" {
				lx = (f.W - bl.face.width(line, bl.spacing)*size) / 2
			}
			baseline := textY + size*((bl.leading-bl.face.sum)/2+bl.face.ascent)
			opacity := ""
			if bl.opacity < 1 {
				opacity = ` fill-opacity="` + num(bl.opacity) + `"`
			}
			fmt.Fprintf(&b, `<path transform="translate(%s %s) scale(%s)" d="%s" fill="%s"%s/>`, num(lx), num(baseline),
				strconv.FormatFloat(size/float64(bl.face.upem), 'f', 7, 64), bl.face.outline(line, bl.spacing), ink, opacity)
			textY += size * bl.leading
		}
	}
	b.WriteString("</svg>")
	out.SVG = b.String()
	return out, nil
}

// shorten takes one line of words away, the least important first: the own
// line down to one, the title down to one, then the own line and the date
// altogether. The address and the slug stay to the end, because they are
// what is left when the code is scratched. It reports whether anything was
// left to take.
func shorten(blocks *[nBlocks]block, p placed) bool {
	for _, step := range []struct{ block, keep int }{{bLine, 1}, {bTitle, 1}, {bLine, 0}, {bDate, 0}, {bTitle, 0}, {bAddress, 0}, {bSlug, 0}} {
		if n := len(p.lines[step.block]); n > step.keep {
			blocks[step.block].max = n - 1
			return true
		}
	}
	return false
}

// frame draws the label's border. It keeps clear of the padding, so nothing
// of it reaches the code's quiet zone.
func frame(kind string, f Format, corner, radius float64, ink string) string {
	border := func(inset, width, rx float64, more string) string {
		in := inset + width/2
		return fmt.Sprintf(`<rect x="%s" y="%s" width="%s" height="%s" rx="%s" fill="none" stroke="%s" stroke-width="%s"%s/>`,
			num(in), num(in), num(f.W-2*in), num(f.H-2*in), num(max(0, rx-width/2)), ink, num(width), more)
	}
	switch kind {
	case "line":
		return border(1.2, 0.3, radius*0.7, "")
	case "stitch":
		return border(1.2, 0.4, radius*0.7, ` stroke-dasharray="1.2 0.8" stroke-opacity="0.75"`)
	case "soft":
		return border(0, 1.6, corner, ` stroke-opacity="0.2"`)
	case "band":
		const h = 2.2
		if corner == 0 {
			return fmt.Sprintf(`<rect width="%s" height="%s" fill="%s" fill-opacity="0.3"/>`, num(f.W), num(h), ink)
		}
		// The strip of the rounded label above h: it begins at x0 and follows
		// the corners' arcs.
		x0, r := 0.0, num(corner)
		if corner > h {
			x0 = corner - math.Sqrt(corner*corner-(corner-h)*(corner-h))
		}
		return fmt.Sprintf(`<path d="M%s %sL%s %sA%s %s 0 0 1 %s 0L%s 0A%s %s 0 0 1 %s %sL%s %sz" fill="%s" fill-opacity="0.3"/>`,
			num(x0), num(h), num(x0), num(min(h, corner)), r, r, num(corner), num(f.W-corner), r, r, num(f.W-x0), num(min(h, corner)), num(f.W-x0), num(h), ink)
	}
	return ""
}
