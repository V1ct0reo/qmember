package label

import (
	"encoding/xml"
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/V1ct0reo/qmember/server/internal/label/labeltest"
)

const testSlug = "20261212-7Q2M9XHP4RT0M"

func spec(t testing.TB, base string, f string, change func(*Look)) Spec {
	t.Helper()
	u, err := URL(base, "m", testSlug)
	if err != nil {
		t.Fatal(err)
	}
	format, ok := FormatByName(f)
	if !ok {
		t.Fatalf("no format %s", f)
	}
	l := DefaultLook()
	if change != nil {
		change(&l)
	}
	return Spec{URL: u, Address: "example.invalid/c", Slug: testSlug, Title: "The bicycle", Line: "He was twelve.", Date: "Summer 1987", Year: 1987, Look: l, Format: format}
}

func render(t testing.TB, s Spec) Label {
	t.Helper()
	l, err := Render(s)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestURL(t *testing.T) {
	for base, want := range map[string]string{
		"https://example.invalid":          "HTTPS://EXAMPLE.INVALID/M/" + testSlug,
		"http://dev.example.invalid:8780":  "HTTP://DEV.EXAMPLE.INVALID:8780/M/" + testSlug,
		"http://192.0.2.1:8780":            "HTTP://192.0.2.1:8780/M/" + testSlug,
		"http://[2001:db8::1]:8780":        "",
		"https://example.invalid/memories": "",
		"https://bücher.example.invalid":   "",
		"ftp://example.invalid":            "",
		"":                                 "",
	} {
		got, err := URL(base, "m", testSlug)
		if got != want || (err != nil) != (want == "") {
			t.Errorf("URL(%q) = %q, %v", base, got, err)
		}
	}
}

// ADR 0003's density table: the symbol a host gets, at exactly the level
// the contract names.
func TestVersionsAndLevels(t *testing.T) {
	for _, c := range []struct {
		base, icon string
		version    int
		ec         string
	}{
		{"https://qmb.invalid", "", 3, "Q"},
		{"https://example.invalid", "", 4, "Q"},
		{"https://example.invalid", "heart", 4, "H"},
		{"http://dev.example.invalid:8780", "star", 5, "H"},
	} {
		l := render(t, spec(t, c.base, "square", func(l *Look) { l.Icon = c.icon }))
		if l.EC != c.ec || l.Version != c.version {
			t.Errorf("%s icon %q: version %d-%s, want %d-%s", c.base, c.icon, l.Version, l.EC, c.version, c.ec)
		}
	}
}

// Every format, frame and arrangement reads back with the words around the
// code, and nothing but paper lies in the four modules around it, whatever
// is asked for (ADR 0014): not the frame, not the words, not a rounded
// corner. The whole matrix of dots, eyes and icons, through the API and the
// viewer, is package admin's golden test.
func TestEveryArrangement(t *testing.T) {
	const px = 8
	long := strings.Repeat("Grandmother's bicycle tour ", 7)[:180]
	i := 0
	for _, f := range formats {
		for _, frame := range frameStyles {
			for _, layout := range layouts {
				i++
				s := spec(t, "https://example.invalid", f.Name, func(l *Look) {
					l.Frame, l.Layout, l.Radius, l.Size = frame, layout, 5, float64(i%5)/4
					l.Dots, l.Eyes, l.Icon = DotStyles[i%3], EyeStyles[i/3%3], Icons[i%6]
					l.Font, l.Paper = fontStyles[i%2], "#fbf3e4"
				})
				if i%2 == 0 {
					s.Title, s.Line = long, long
				}
				name := fmt.Sprintf("%s %s %s size %v icon %q", f.Name, frame, layout, s.Look.Size, s.Look.Icon)
				l := render(t, s)
				if l.Problem != "" {
					t.Errorf("%s: %s (%v mm, %v)", name, l.Problem, l.CodeMM, l.ModuleMM)
				}
				img, err := labeltest.Draw(l.SVG, px)
				if err != nil {
					t.Fatal(err)
				}
				if got, err := labeltest.Read(img); err != nil || got != s.URL {
					t.Errorf("%s: %q %v", name, got, err)
				}
				x, y, ok := labeltest.CodeAt(l.SVG)
				if !ok || x < 0 || y < 0 || x+l.CodeMM > f.W || y+l.CodeMM > f.H {
					t.Fatalf("%s: the code is at %v,%v, %v wide", name, x, y, l.CodeMM)
				}
				q := 4*l.ModuleMM - 2.0/px // the zone, less the pixels its edge shares
				bad := 0
				for py := int(y*px) + 1; py < int((y+l.CodeMM)*px)-1; py++ {
					for x0 := int(x*px) + 1; x0 < int((x+l.CodeMM)*px)-1; x0++ {
						mx, my := float64(x0)/px-x, float64(py)/px-y
						if mx > q && my > q && mx < l.CodeMM-q && my < l.CodeMM-q {
							continue
						}
						if c := img.RGBAAt(x0, py); c.R != 0xfb || c.G != 0xf3 || c.B != 0xe4 {
							bad++
						}
					}
				}
				if bad > 0 {
					t.Errorf("%s: %d pixels in the quiet zone aren't paper", name, bad)
				}
			}
		}
	}
}

// A long address needs a symbol with more than one alignment mark (version 7
// and up); all of them are solid.
func TestLongAddress(t *testing.T) {
	long := "https://" + strings.Repeat("a-rather-long-name.", 5) + "example.invalid"
	for _, dots := range DotStyles {
		for _, icon := range Icons[:2] {
			s := spec(t, long, "square", func(l *Look) { l.Dots, l.Eyes, l.Icon, l.Size, l.Layout = dots, "circle", icon, 1, "only" })
			l := render(t, s)
			if got, err := labeltest.Decode(l.SVG, 16); err != nil || got != s.URL || l.Version < 7 {
				t.Errorf("version %d %s %q: %q %v", l.Version, dots, icon, got, err)
			}
		}
	}
}

// The words give way in the contract's order and never leave the label;
// neither do they push the code under what can be printed.
func TestFitting(t *testing.T) {
	word := "Donaudampfschifffahrtsgesellschaftskapitänswitwe"
	for _, f := range formats {
		full := spec(t, "https://example.invalid", f.Name, nil)
		bare := full
		bare.Title, bare.Line, bare.Date, bare.Look.ShowCode = "", "", "", false
		roomy := render(t, bare)
		for _, words := range [][2]string{{word, word}, {strings.Repeat("a ", 100), strings.Repeat("W", 200)}, {strings.Repeat("W", 200), strings.Repeat("wide words ", 18)}} {
			full.Title, full.Line = words[0], words[1]
			tight := render(t, full)
			if tight.Problem != "" || tight.CodeMM < 17 || tight.CodeMM > roomy.CodeMM {
				t.Errorf("%s: code %v mm (%v without words), problem %q", f.Name, tight.CodeMM, roomy.CodeMM, tight.Problem)
			}
			const px = 6
			img, err := labeltest.Draw(tight.SVG, px)
			if err != nil {
				t.Fatal(err)
			}
			b, worst := img.Bounds(), 99
			for y := 0; y < b.Dy(); y++ {
				for x := 0; x < b.Dx(); x++ {
					if edge := min(x, y, b.Dx()-1-x, b.Dy()-1-y); edge < worst && img.RGBAAt(x, y).R < 0x80 {
						worst = edge
					}
				}
			}
			if worst < 2*px {
				t.Errorf("%s: ink %d/%d mm from the edge with %.20q", f.Name, worst, px, words[0])
			}
		}
	}
	// The slider's ends.
	for size, want := range map[float64]float64{0: 17, 1: 42} {
		s := spec(t, "https://example.invalid", "pocket", func(l *Look) { l.Size, l.Layout, l.ShowCode, l.ShowDate = size, "only", false, false })
		if l := render(t, s); l.CodeMM != want || math.Abs(l.ModuleMM-want/41) > 0.001 {
			t.Errorf("size %v = %v mm, module %v, want %v", size, l.CodeMM, l.ModuleMM, want)
		}
	}
}

func TestProblems(t *testing.T) {
	for i, c := range []struct {
		change func(*Look)
		base   string
		want   string
	}{
		{nil, "https://example.invalid", ""},
		{func(l *Look) { l.Ink = "#888888" }, "https://example.invalid", ProblemContrast},
		{func(l *Look) { l.Ink, l.Paper = "#ffffff", "#000000" }, "https://example.invalid", ProblemContrast},
		{func(l *Look) { l.Ink, l.Paper = "#767676", "#ffffff" }, "https://example.invalid", ""},
		{func(l *Look) { l.Size, l.Icon = 0, "heart" }, "http://dev.example.invalid:8780", ProblemTooSmall},
		{func(l *Look) { l.Size = 0 }, "https://example.invalid", ""},
	} {
		if l := render(t, spec(t, c.base, "pocket", c.change)); l.Problem != c.want {
			t.Errorf("%d: problem = %q, want %q (module %v)", i, l.Problem, c.want, l.ModuleMM)
		}
	}
	// Every decade's own colours pass.
	for year := 0; year < 2100; year += 7 {
		s := spec(t, "https://example.invalid", "pocket", func(l *Look) { l.Ink, l.Paper = ColourDecade, ColourDecade })
		s.Year = year
		if l := render(t, s); l.Problem != "" {
			t.Errorf("year %d: %s", year, l.Problem)
		}
	}
}

// What an SVG may hold (api.md §3.14): shapes and presentation attributes.
// No text, so nothing a person typed can get in as markup.
func TestSVGIsOnlyShapes(t *testing.T) {
	elements := map[string]bool{"svg": true, "path": true, "rect": true, "g": true, "circle": true}
	attrs := map[string]bool{"viewBox": true, "x": true, "y": true, "width": true, "height": true, "rx": true, "cx": true, "cy": true, "r": true,
		"d": true, "transform": true, "fill": true, "fill-opacity": true, "stroke": true, "stroke-width": true, "stroke-opacity": true, "stroke-dasharray": true}
	for i, frame := range frameStyles {
		s := spec(t, "https://example.invalid", formats[i].Name, func(l *Look) { l.Frame, l.Icon, l.Dots = frame, "flower", "round" })
		s.Title, s.Line = `</svg><script>alert("Größe")</script>`, "日本語 only — кириллица 🚲 é"
		l := render(t, s)
		dec := xml.NewDecoder(strings.NewReader(l.SVG))
		for {
			tok, err := dec.Token()
			if tok == nil {
				if err.Error() != "EOF" {
					t.Fatal(err)
				}
				break
			}
			switch e := tok.(type) {
			case xml.StartElement:
				if !elements[e.Name.Local] {
					t.Errorf("<%s>", e.Name.Local)
				}
				for _, a := range e.Attr {
					if a.Name.Local != "xmlns" && (!attrs[a.Name.Local] || strings.ContainsAny(a.Value, ":&<")) {
						t.Errorf("<%s %s=%.40q>", e.Name.Local, a.Name.Local, a.Value)
					}
				}
			case xml.CharData:
				t.Errorf("text %q", e)
			}
		}
	}
}

// Characters the font lacks are dropped, never an error (ADR 0025).
func TestText(t *testing.T) {
	f := faces()
	for in, want := range map[string]string{
		"Tante Käthe’s „Straße“ – 5 €": "Tante Käthe’s „Straße“ – 5 €",
		"Łódź, Čáslav, Århus, Iğdır":   "Łódź, Čáslav, Århus, Iğdır",
		"a 日本 b\t\n c 🚲":               "a b c",
		"日本":                           "",
	} {
		for name, face := range map[string]*face{"serif": f.serif, "sans": f.sans, "bold": f.sansBold} {
			if got := face.clean(in); got != want {
				t.Errorf("%s: clean(%q) = %q, want %q", name, in, got, want)
			}
		}
	}
	if av, a, v := f.sansBold.width("AV", 0), f.sansBold.width("A", 0), f.sansBold.width("V", 0); av >= a+v {
		t.Errorf("no kerning: AV %v, A+V %v", av, a+v)
	}
	lines := f.sans.wrap("20261212-7Q2M9XHP4RT0M", 0, 9.5, "-")
	if len(lines) != 2 || lines[0] != "20261212-" {
		t.Errorf("a slug wraps as %q", lines)
	}
	if got := f.sans.truncate([]string{"one two", "three four", "five"}, 2, 0, 9); len(got) != 2 || got[1] != "three four…" {
		t.Errorf("truncate = %q", got)
	}
	if got := strings.Join(f.sans.wrap(strings.Repeat("ä", 50), 0, 0.1, ""), ""); got != strings.Repeat("ä", 50) {
		t.Errorf("a hopelessly narrow line lost characters: %q", got)
	}
}

func TestPage(t *testing.T) {
	for _, c := range []struct {
		format string
		n      int
		pages  int
		size   string
	}{
		{"pocket", 3, 3, "size: 50mm 76mm"},
		{"a4-24", 24, 1, "size: 210mm 297mm"},
		{"a4-12", 13, 2, "size: 210mm 297mm"},
		{"a4-8", 1, 1, "size: 210mm 297mm"},
	} {
		f, _ := FormatByName(c.format)
		var svgs []string
		for i := 0; i < c.n; i++ {
			svgs = append(svgs, fmt.Sprintf(`<svg id="n%d"/>`, i))
		}
		html, pages := Page(f, svgs)
		if pages != c.pages || strings.Count(html, `<div class="page">`) != c.pages || !strings.Contains(html, c.size) {
			t.Errorf("%s with %d: %d pages", c.format, c.n, pages)
		}
		for _, svg := range svgs {
			if strings.Count(html, svg) != 1 {
				t.Errorf("%s: %s is there %d times", c.format, svg, strings.Count(html, svg))
			}
		}
		if strings.Contains(html, "<script") || strings.Contains(html, "src=") || strings.Contains(html, "href") {
			t.Errorf("%s: the page isn't self-contained", c.format)
		}
		if (strings.Count(html, "stroke-dasharray") > 0) != f.Sheet() {
			t.Errorf("%s: cut lines", c.format)
		}
	}
	// One label on a sheet of three columns: four lines, two each way.
	f, _ := FormatByName("a4-12")
	if d := cutLines(f, 1, 0, 0); strings.Count(d, "h63.3") != 2 || strings.Count(d, "v69") != 2 || strings.Count(d, "M") != 4 {
		t.Errorf("cut lines of one label = %s", d)
	}
	if d := cutLines(f, 4, 0, 0); strings.Count(d, "h189.9") != 2 || strings.Count(d, "h63.3") != 1 || strings.Count(d, "v138") != 2 || strings.Count(d, "v69") != 2 {
		t.Errorf("cut lines of four labels = %s", d)
	}
}

func BenchmarkRender(b *testing.B) {
	s := spec(b, "https://example.invalid", "a4-12", func(l *Look) { l.Dots, l.Eyes, l.Icon = "round", "circle", "flower" })
	for b.Loop() {
		l := render(b, s)
		b.ReportMetric(float64(len(l.SVG)), "bytes")
	}
}
