// Package label draws the labels that carry a memory's or an album's QR code
// (ADR 0014, ADR 0025, api.md §3.14): one label as one SVG in millimetres,
// its text turned into outlines, and the page of labels that goes to the
// printer. Preview, print and archive are the same SVG, so they can't
// differ, and the archived page needs no font in 2046.
//
// The look may vary, what keeps a code readable may not: a quiet zone of
// four modules, error correction Q (H with an icon), dots of at least 0.92
// of a module, solid alignment marks, and a check of contrast and size that
// names the problem instead of hiding it.
package label

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Format is a size of label (api.md §3.14). Cols and Rows are set for the
// sizes that share an A4 page.
type Format struct {
	Name       string
	W, H       float64 // millimetres
	Cols, Rows int
}

// Sheet reports whether labels of this format share an A4 page.
func (f Format) Sheet() bool { return f.Cols > 0 }

// PerPage is the number of labels on one page.
func (f Format) PerPage() int { return max(1, f.Cols*f.Rows) }

// The formats a member starts with.
const (
	DefaultSheetFormat = "a4-12"
	DefaultPaper       = "pocket"
)

var formats = []Format{
	{Name: "pocket", W: 50, H: 76},
	{Name: "mini", W: 46, H: 62},
	{Name: "square", W: 62, H: 62},
	{Name: "roll", W: 50, H: 30},
	{Name: "a4-24", W: 47.5, H: 46, Cols: 4, Rows: 6},
	{Name: "a4-12", W: 63.3, H: 69, Cols: 3, Rows: 4},
	{Name: "a4-8", W: 95, H: 69, Cols: 2, Rows: 4},
}

// FormatByName finds a format.
func FormatByName(name string) (Format, bool) {
	for _, f := range formats {
		if f.Name == name {
			return f, true
		}
	}
	return Format{}, false
}

// ColourDecade as ink or paper takes the colour of the target's decade.
const ColourDecade = "decade"

// Look is how a label is drawn (api.md §3.14). Its JSON is always complete:
// what a client left out is filled in with the defaults.
type Look struct {
	Template string  `json:"template"`
	Dots     string  `json:"dots"`
	Eyes     string  `json:"eyes"`
	Icon     string  `json:"icon"`
	Ink      string  `json:"ink"`
	Paper    string  `json:"paper"`
	Frame    string  `json:"frame"`
	Font     string  `json:"font"`
	Layout   string  `json:"layout"`
	Size     float64 `json:"size"`
	Radius   float64 `json:"radius"`
	ShowDate bool    `json:"show_date"`
	ShowCode bool    `json:"show_code"`
}

// DefaultLook is the plain label.
func DefaultLook() Look {
	return Look{
		Dots: "square", Eyes: "square", Ink: "#2b1f26", Paper: "#ffffff", Frame: "none",
		Font: "sans", Layout: "auto", Size: 0.75, Radius: 2, ShowDate: true, ShowCode: true,
	}
}

// Values of the look's enums, for the parser and the golden test.
var (
	DotStyles   = []string{"square", "soft", "round"}
	EyeStyles   = []string{"square", "round", "circle"}
	Icons       = []string{"", "heart", "flower", "note", "play", "star"}
	frameStyles = []string{"none", "line", "stitch", "soft", "band"}
	fontStyles  = []string{"sans", "serif"}
	layouts     = []string{"auto", "side", "stack", "only"}
)

// MaxTemplateLen bounds the app's name for a look.
const MaxTemplateLen = 40

// FieldError names a field of the look that isn't valid.
type FieldError struct{ Field, Message string }

func (e *FieldError) Error() string { return e.Field + " " + e.Message }

var colourRe = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// ParseLook reads a look from JSON. Every field is optional; absent and null
// mean the default, unknown fields are ignored. Only values from the lists
// above, checked colours and numbers in range get through, so nothing a
// client wrote ever reaches an SVG as text.
func ParseLook(b []byte) (Look, *FieldError) {
	l := DefaultLook()
	b = bytes.TrimSpace(b)
	if len(b) == 0 || bytes.Equal(b, []byte("null")) {
		return l, nil
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		return l, &FieldError{"", "must be an object"}
	}
	field := func(name string, into any) *FieldError {
		m := raw[name]
		if len(m) == 0 || bytes.Equal(m, []byte("null")) {
			return nil
		}
		if json.Unmarshal(m, into) != nil {
			return &FieldError{name, "has the wrong type"}
		}
		return nil
	}
	oneOf := func(name string, into *string, values []string) *FieldError {
		if err := field(name, into); err != nil {
			return err
		}
		if !slices.Contains(values, *into) {
			return &FieldError{name, "has an unknown value"}
		}
		return nil
	}
	colour := func(name string, into *string) *FieldError {
		if err := field(name, into); err != nil {
			return err
		}
		*into = strings.ToLower(*into)
		if *into != ColourDecade && !colourRe.MatchString(*into) {
			return &FieldError{name, `must be #rrggbb or "decade"`}
		}
		return nil
	}
	number := func(name string, into *float64, max float64) *FieldError {
		if err := field(name, into); err != nil {
			return err
		}
		if !(*into >= 0 && *into <= max) {
			return &FieldError{name, "is out of range"}
		}
		return nil
	}
	template := func() *FieldError {
		if err := field("template", &l.Template); err != nil {
			return err
		}
		if utf8.RuneCountInString(l.Template) > MaxTemplateLen || strings.IndexFunc(l.Template, unicode.IsControl) >= 0 {
			return &FieldError{"template", "must be a name of at most 40 characters"}
		}
		return nil
	}
	for _, err := range []*FieldError{
		template(),
		oneOf("dots", &l.Dots, DotStyles),
		oneOf("eyes", &l.Eyes, EyeStyles),
		oneOf("icon", &l.Icon, Icons),
		colour("ink", &l.Ink),
		colour("paper", &l.Paper),
		oneOf("frame", &l.Frame, frameStyles),
		oneOf("font", &l.Font, fontStyles),
		oneOf("layout", &l.Layout, layouts),
		number("size", &l.Size, 1),
		number("radius", &l.Radius, 5),
		field("show_date", &l.ShowDate),
		field("show_code", &l.ShowCode),
	} {
		if err != nil {
			return l, err
		}
	}
	return l, nil
}
