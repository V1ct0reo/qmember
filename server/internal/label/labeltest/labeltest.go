// Package labeltest reads labels back for the tests: it draws the SVG that
// package label writes and hands the picture to a QR decoder that shares no
// code with the encoder. Nothing but tests imports it.
package labeltest

import (
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"regexp"
	"strconv"
	"strings"

	"github.com/makiuchi-d/gozxing"
	"github.com/makiuchi-d/gozxing/qrcode"
	"golang.org/x/image/vector"
)

// Decode draws svg at pxPerMM and reads the QR code in it, as a camera
// would find it: anywhere on the label, among its frame and words.
func Decode(svg string, pxPerMM float64) (string, error) {
	img, err := Draw(svg, pxPerMM)
	if err != nil {
		return "", err
	}
	return Read(img)
}

// Read is Decode of a label that is drawn already.
func Read(img image.Image) (string, error) {
	bmp, err := gozxing.NewBinaryBitmapFromImage(img)
	if err != nil {
		return "", err
	}
	hints := map[gozxing.DecodeHintType]interface{}{gozxing.DecodeHintType_TRY_HARDER: true}
	res, err := qrcode.NewQRCodeReader().Decode(bmp, hints)
	if err != nil {
		return "", err
	}
	return res.GetText(), nil
}

// codeRe finds the group that holds the code: the only one whose transform
// the renderer writes right after the label's background and frame.
var codeRe = regexp.MustCompile(`<g transform="translate\(([0-9.]+) ([0-9.]+)\) scale\(`)

// CodeAt is the position of the code's quiet zone in millimetres.
func CodeAt(svg string) (x, y float64, ok bool) {
	m := codeRe.FindStringSubmatch(svg)
	if m == nil {
		return 0, 0, false
	}
	x, _ = strconv.ParseFloat(m[1], 64)
	y, _ = strconv.ParseFloat(m[2], 64)
	return x, y, true
}

// state is what an element inherits: a scale, an offset and a fill.
type state struct {
	s, x, y float64
	fill    string
}

// Draw rasterises the subset of SVG that package label writes, on white.
// Anything outside that subset is an error, so that a label can't pass by
// having a part ignored.
func Draw(svg string, pxPerMM float64) (*image.RGBA, error) {
	dec := xml.NewDecoder(strings.NewReader(svg))
	var img *image.RGBA
	stack := []state{{s: pxPerMM, fill: "#000000"}}
	for {
		tok, err := dec.Token()
		if tok == nil {
			if img == nil {
				return nil, fmt.Errorf("no svg element: %v", err)
			}
			return img, nil
		}
		switch e := tok.(type) {
		case xml.EndElement:
			stack = stack[:len(stack)-1]
		case xml.StartElement:
			at := map[string]string{}
			for _, a := range e.Attr {
				at[a.Name.Local] = a.Value
			}
			st := stack[len(stack)-1]
			if f := at["fill"]; f != "" {
				st.fill = f
			}
			if t := at["transform"]; t != "" {
				var x, y, s float64
				if _, err := fmt.Sscanf(t, "translate(%g %g) scale(%g)", &x, &y, &s); err != nil {
					return nil, fmt.Errorf("transform %q: %w", t, err)
				}
				st.x, st.y, st.s = st.x+x*st.s, st.y+y*st.s, st.s*s
			}
			stack = append(stack, st)
			num := func(k string) float64 { v, _ := strconv.ParseFloat(at[k], 64); return v }
			switch e.Name.Local {
			case "svg":
				var w, h float64
				if _, err := fmt.Sscanf(at["viewBox"], "0 0 %g %g", &w, &h); err != nil {
					return nil, fmt.Errorf("viewBox %q: %w", at["viewBox"], err)
				}
				img = image.NewRGBA(image.Rect(0, 0, int(math.Ceil(w*pxPerMM)), int(math.Ceil(h*pxPerMM))))
				draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
			case "g":
			case "path":
				err = fill(img, st, at["d"], st.fill, at["fill-opacity"])
			case "circle":
				r := num("r")
				err = fill(img, st, fmt.Sprintf("M%g %ga%g %g 0 1 0 %g 0a%g %g 0 1 0 %g 0z", num("cx")-r, num("cy"), r, r, 2*r, r, r, -2*r), st.fill, "")
			case "rect":
				x, y, w, h, rx := num("x"), num("y"), num("width"), num("height"), num("rx")
				if at["stroke"] == "" {
					err = fill(img, st, box(x, y, w, h, rx), st.fill, at["fill-opacity"])
					break
				}
				// A border: the outer shape minus the inner. Dashes are drawn
				// solid, which is the harder case for a decoder.
				in := num("stroke-width") / 2
				ring := box(x-in, y-in, w+2*in, h+2*in, rx+in) + reversed(x+in, y+in, w-2*in, h-2*in)
				err = fill(img, st, ring, at["stroke"], at["stroke-opacity"])
			default:
				return nil, fmt.Errorf("unexpected element <%s>", e.Name.Local)
			}
			if err != nil {
				return nil, err
			}
		}
	}
}

func box(x, y, w, h, r float64) string {
	if r == 0 {
		return fmt.Sprintf("M%g %gh%gv%gh%gz", x, y, w, h, -w)
	}
	return fmt.Sprintf("M%g %gh%ga%g %g 0 0 1 %g %gv%ga%g %g 0 0 1 %g %gh%ga%g %g 0 0 1 %g %gv%ga%g %g 0 0 1 %g %gz",
		x+r, y, w-2*r, r, r, r, r, h-2*r, r, r, -r, r, -(w - 2*r), r, r, -r, -r, -(h - 2*r), r, r, r, -r)
}

func reversed(x, y, w, h float64) string { return fmt.Sprintf("M%g %gv%gh%gv%gz", x, y, h, w, -h) }

func fill(img *image.RGBA, st state, d, colour, opacity string) error {
	v, err := strconv.ParseUint(strings.TrimPrefix(colour, "#"), 16, 32)
	if err != nil || len(colour) != 7 {
		return fmt.Errorf("fill %q", colour)
	}
	alpha := 1.0
	if opacity != "" {
		if alpha, err = strconv.ParseFloat(opacity, 64); err != nil {
			return err
		}
	}
	var o outline
	if err := trace(&o, d, st); err != nil {
		return err
	}
	src := image.NewUniform(color.NRGBA{uint8(v >> 16), uint8(v >> 8), uint8(v), uint8(alpha*255 + 0.5)})
	o.draw(img, src)
	return nil
}

// outline is a traced path in pixels. Only its own part of the picture is
// rasterised, which keeps hundreds of labels quick.
type outline struct {
	ops []byte // 'M', 'L', 'Q', 'C', 'Z'
	pts [][2]float64
}

func (o *outline) add(op byte, pts ...[2]float64) {
	o.ops, o.pts = append(o.ops, op), append(o.pts, pts...)
}

func (o *outline) draw(img *image.RGBA, src image.Image) {
	if len(o.pts) == 0 {
		return
	}
	lo, hi := o.pts[0], o.pts[0]
	for _, p := range o.pts {
		lo = [2]float64{min(lo[0], p[0]), min(lo[1], p[1])}
		hi = [2]float64{max(hi[0], p[0]), max(hi[1], p[1])}
	}
	x0, y0 := math.Floor(lo[0]), math.Floor(lo[1])
	z := vector.NewRasterizer(int(math.Ceil(hi[0]-x0))+1, int(math.Ceil(hi[1]-y0))+1)
	pts := o.pts
	next := func() (float32, float32) {
		p := pts[0]
		pts = pts[1:]
		return float32(p[0] - x0), float32(p[1] - y0)
	}
	for _, op := range o.ops {
		switch op {
		case 'M':
			z.MoveTo(next())
		case 'L':
			z.LineTo(next())
		case 'Q':
			ax, ay := next()
			bx, by := next()
			z.QuadTo(ax, ay, bx, by)
		case 'C':
			ax, ay := next()
			bx, by := next()
			cx, cy := next()
			z.CubeTo(ax, ay, bx, by, cx, cy)
		case 'Z':
			z.ClosePath()
		}
	}
	z.Draw(img, z.Bounds().Add(image.Pt(int(x0), int(y0))).Intersect(img.Bounds()), src, image.Point{})
}

// tokens splits path data into commands and numbers. A sign or a second
// point starts a new number, as SVG has it.
func tokens(d string) []string {
	var out []string
	for i := 0; i < len(d); {
		c, start := d[i], i
		i++
		switch {
		case c == ' ' || c == ',':
			continue
		case c >= 'A':
		default:
			point := c == '.'
			for ; i < len(d) && (d[i] >= '0' && d[i] <= '9' || d[i] == '.' && !point); i++ {
				point = point || d[i] == '.'
			}
		}
		out = append(out, d[start:i])
	}
	return out
}

// args is the number of arguments of each path command.
var args = map[byte]int{'M': 2, 'L': 2, 'H': 1, 'V': 1, 'C': 6, 'S': 4, 'Q': 4, 'A': 7, 'Z': 0}

// trace reads path data; the fill is nonzero winding, the rasterizer's only
// rule.
func trace(z *outline, d string, st state) error {
	var x, y, sx, sy, cx, cy float64 // point, start of the contour, last control point
	at := func(x, y float64) [2]float64 { return [2]float64{st.x + x*st.s, st.y + y*st.s} }
	toks := tokens(d)
	var cmd byte
	for i := 0; i < len(toks); {
		if c := toks[i][0]; c >= 'A' {
			cmd = c
			i++
		} else if cmd == 0 || cmd == 'z' || cmd == 'Z' {
			return fmt.Errorf("path data %.40q", d)
		}
		rel := cmd >= 'a'
		op := cmd &^ 0x20
		n, ok := args[op]
		if !ok || i+n > len(toks) {
			return fmt.Errorf("path command %q", string(cmd))
		}
		a := make([]float64, n)
		for j := range a {
			var err error
			if a[j], err = strconv.ParseFloat(toks[i+j], 64); err != nil {
				return err
			}
		}
		i += n
		ox, oy := 0.0, 0.0
		if rel {
			ox, oy = x, y
		}
		curve := false
		switch op {
		case 'M':
			x, y = ox+a[0], oy+a[1]
			sx, sy = x, y
			z.add('M', at(x, y))
			cmd = 'L' | cmd&0x20 // further pairs are lines
		case 'L':
			x, y = ox+a[0], oy+a[1]
			z.add('L', at(x, y))
		case 'H':
			x = ox + a[0]
			z.add('L', at(x, y))
		case 'V':
			y = oy + a[0]
			z.add('L', at(x, y))
		case 'Q':
			z.add('Q', at(ox+a[0], oy+a[1]), at(ox+a[2], oy+a[3]))
			x, y = ox+a[2], oy+a[3]
		case 'S', 'C':
			x1, y1 := x, y
			if op == 'C' {
				x1, y1, a = ox+a[0], oy+a[1], a[2:]
			} else if cx != 0 || cy != 0 {
				x1, y1 = 2*x-cx, 2*y-cy
			}
			z.add('C', at(x1, y1), at(ox+a[0], oy+a[1]), at(ox+a[2], oy+a[3]))
			cx, cy, x, y, curve = ox+a[0], oy+a[1], ox+a[2], oy+a[3], true
		case 'A':
			if a[0] != a[1] || a[2] != 0 {
				return fmt.Errorf("only circular arcs are written, not %v", a)
			}
			ex, ey := ox+a[5], oy+a[6]
			arc(x, y, ex, ey, a[0], a[3] != 0, a[4] != 0, func(qx, qy float64) { z.add('L', at(qx, qy)) })
			x, y = ex, ey
		case 'Z':
			z.add('Z')
			x, y = sx, sy
		}
		if !curve {
			cx, cy = 0, 0
		}
	}
	return nil
}

// arc walks a circular arc in short lines (SVG 1.1 F.6.5, one radius).
func arc(x0, y0, x1, y1, r float64, large, sweep bool, to func(x, y float64)) {
	dx, dy := (x0-x1)/2, (y0-y1)/2
	half := math.Hypot(dx, dy)
	if half == 0 || r == 0 {
		to(x1, y1)
		return
	}
	r = math.Max(r, half)
	k := math.Sqrt(math.Max(0, r*r-half*half)) / half
	if large == sweep {
		k = -k
	}
	cx, cy := (x0+x1)/2+k*dy, (y0+y1)/2-k*dx
	from, end := math.Atan2(y0-cy, x0-cx), math.Atan2(y1-cy, x1-cx)
	if sweep && end <= from {
		end += 2 * math.Pi
	} else if !sweep && end >= from {
		end -= 2 * math.Pi
	}
	const steps = 12
	for i := 1; i < steps; i++ {
		t := from + (end-from)*float64(i)/steps
		to(cx+r*math.Cos(t), cy+r*math.Sin(t))
	}
	to(x1, y1)
}
