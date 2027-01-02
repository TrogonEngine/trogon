package linechart

import (
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
)

// AccessibilityRole returns that of an image: a screen reader reads the
// chart as a whole.
func (*Widget) AccessibilityRole() a11y.Role { return a11y.RoleImage }

// AccessibilityLabel returns the [A11yLabel].
func (w *Widget) AccessibilityLabel() string { return w.cfg.a11yLabel }

// AccessibilityHint describes the data: for each series its name, how many
// values it has, their range and the last one, such as
// "CPU: 3 values from 10 to 80, last 42".
func (w *Widget) AccessibilityHint() string {
	series := w.currentSeries()
	if len(series) == 0 {
		return "No data"
	}
	var b strings.Builder
	for i, s := range series {
		if i > 0 {
			b.WriteString("; ")
		}
		name := s.Label
		if name == "" {
			name = "Series " + strconv.Itoa(i+1)
		}
		b.WriteString(name)
		b.WriteString(": ")
		if len(s.Points) == 0 {
			b.WriteString("no data")
			continue
		}
		lo, hi := s.Points[0].Value, s.Points[0].Value
		for _, p := range s.Points[1:] {
			lo, hi = min(lo, p.Value), max(hi, p.Value)
		}
		last := s.Points[len(s.Points)-1].Value
		if len(s.Points) == 1 {
			b.WriteString("1 value, " + number(last))
			continue
		}
		b.WriteString(strconv.Itoa(len(s.Points)) + " values from " + number(lo) + " to " + number(hi) + ", last " + number(last))
	}
	return b.String()
}

func number(v float64) string { return strconv.FormatFloat(v, 'g', 4, 64) }

// AccessibilityValue returns nothing: the hint describes the data.
func (*Widget) AccessibilityValue() string { return "" }

// AccessibilityState returns whether it is used.
func (w *Widget) AccessibilityState() a11y.State { return a11y.State{Disabled: !w.IsEnabled()} }

// AccessibilityActions returns nil: it only shows data.
func (*Widget) AccessibilityActions() []a11y.Action { return nil }

var _ a11y.Accessible = (*Widget)(nil)
