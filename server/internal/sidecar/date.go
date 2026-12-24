package sidecar

import (
	"fmt"

	"github.com/V1ct0reo/qmember/server/internal/slug"
)

// DateText renders the date at its precision, or date_label when set.
// An unknown precision value is shown at year precision (sidecar-schema §4).
func (m *Memory) DateText() string {
	if m.DateLabel != "" {
		return m.DateLabel
	}
	t := m.RecordedTime()
	if t == nil {
		return "Date unknown"
	}
	switch m.RecordedAtPrecision {
	case slug.PrecisionExact:
		return t.Format("2 January 2006, 15:04")
	case slug.PrecisionDay:
		return t.Format("2 January 2006")
	case slug.PrecisionMonth:
		return t.Format("January 2006")
	case slug.PrecisionDecade:
		return fmt.Sprintf("The %ds", t.Year()/10*10)
	default: // year, and any precision this version doesn't know
		return t.Format("2006")
	}
}

// LabelDate is the date as it goes on a printed label or into a list: like
// DateText, but the day is enough, and no date is no words.
func (m *Memory) LabelDate() string {
	if m.DateLabel == "" {
		t := m.RecordedTime()
		if t == nil {
			return ""
		}
		if m.RecordedAtPrecision == slug.PrecisionExact {
			return t.Format("2 January 2006")
		}
	}
	return m.DateText()
}

// Year is the year of the memory, 0 without a date.
func (m *Memory) Year() int {
	if t := m.RecordedTime(); t != nil {
		return t.Year()
	}
	return 0
}

// YearSpan is the span of the memories' years, "1985 to 1987", or one year,
// or "" when none has a date.
func YearSpan(mems []*Memory) string {
	from, to := 0, 0
	for _, m := range mems {
		if y := m.Year(); y != 0 {
			if from == 0 || y < from {
				from = y
			}
			to = max(to, y)
		}
	}
	switch {
	case from == 0:
		return ""
	case from == to:
		return fmt.Sprint(from)
	}
	return fmt.Sprintf("%d to %d", from, to)
}
