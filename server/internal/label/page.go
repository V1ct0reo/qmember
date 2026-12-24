package label

import (
	"fmt"
	"strings"
)

// A4, in millimetres.
const (
	a4W = 210
	a4H = 297
)

// Page puts drawn labels of one format on the pages to print (api.md §3.16):
// a self-contained HTML document with @page sizes in millimetres and nothing
// in it but the labels' own SVGs, so what is printed, what was previewed and
// what the archive keeps are one thing. A single format has a page per
// label, the A4 formats a grid with dashed lines to cut along.
//
// Android's print dialog renders it in a WebView without JavaScript, so it
// is plain absolute positioning: nothing a page break could move.
func Page(f Format, svgs []string) (html string, pages int) {
	w, h := f.W, f.H
	if f.Sheet() {
		w, h = a4W, a4H
	}
	var b strings.Builder
	fmt.Fprintf(&b, `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="default-src 'none'; style-src 'unsafe-inline'">
<meta name="viewport" content="width=device-width">
<title>QR codes</title>
<style>
@page { size: %[1]smm %[2]smm; margin: 0; }
html, body { margin: 0; padding: 0; background: #fff; -webkit-print-color-adjust: exact; print-color-adjust: exact; }
.page { position: relative; width: %[1]smm; height: %[2]smm; overflow: hidden; break-after: page; break-inside: avoid; }
.page:last-child { break-after: auto; }
.label, .cut { position: absolute; }
.label { width: %[3]smm; height: %[4]smm; }
svg { display: block; width: 100%%; height: 100%%; }
</style>
</head>
<body>
`, num(w), num(h), num(f.W), num(f.H))
	per := f.PerPage()
	for start := 0; start < len(svgs); start += per {
		on := svgs[start:min(start+per, len(svgs))]
		pages++
		b.WriteString(`<div class="page">`)
		if !f.Sheet() {
			fmt.Fprintf(&b, `<div class="label" style="left:0;top:0">%s</div></div>`+"\n", on[0])
			continue
		}
		left, top := (a4W-f.W*float64(f.Cols))/2, (a4H-f.H*float64(f.Rows))/2
		for i, svg := range on {
			fmt.Fprintf(&b, `<div class="label" style="left:%smm;top:%smm">%s</div>`+"\n",
				num(left+f.W*float64(i%f.Cols)), num(top+f.H*float64(i/f.Cols)), svg)
		}
		fmt.Fprintf(&b, `<div class="cut" style="left:0;top:0;width:%dmm;height:%dmm"><svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d"><path d="%s" fill="none" stroke="#8a8a8a" stroke-width="0.15" stroke-dasharray="1.5 1.5"/></svg></div></div>`+"\n",
			a4W, a4H, a4W, a4H, cutLines(f, len(on), left, top))
	}
	b.WriteString("</body>\n</html>\n")
	return b.String(), pages
}

// cutLines are the lines around the first n cells of the grid, each drawn
// once, so that two labels share a cut.
func cutLines(f Format, n int, left, top float64) string {
	used := func(row int) int { return max(0, min(f.Cols, n-row*f.Cols)) } // cells in a row
	var b strings.Builder
	for y := 0; y <= f.Rows; y++ {
		cells := used(y)
		if y > 0 {
			cells = used(y - 1) // never fewer than in the row below
		}
		if cells > 0 {
			fmt.Fprintf(&b, "M%s %sh%s", num(left), num(top+f.H*float64(y)), num(f.W*float64(cells)))
		}
	}
	for x := 0; x <= f.Cols; x++ {
		rows := 0
		for rows < f.Rows && used(rows) >= max(1, x) {
			rows++
		}
		if rows > 0 {
			fmt.Fprintf(&b, "M%s %sv%s", num(left+f.W*float64(x)), num(top), num(f.H*float64(rows)))
		}
	}
	return b.String()
}
