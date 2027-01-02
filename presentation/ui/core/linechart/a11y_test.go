package linechart

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// A screen reader reads the title and what the series hold.
func TestAccessible(t *testing.T) {
	c := New(A11yLabel("Load"))
	if c.AccessibilityRole() != a11y.RoleImage || c.AccessibilityLabel() != "Load" || c.AccessibilityHint() != "No data" || len(c.AccessibilityActions()) != 0 {
		t.Errorf("%v %q %q", c.AccessibilityRole(), c.AccessibilityLabel(), c.AccessibilityHint())
	}
	c.AddSeries("CPU", widget.ColorWhite)
	c.AddSeries("GPU", widget.ColorWhite)
	for _, v := range []float64{10, 80, 42.5} {
		c.PushValue("CPU", v)
	}
	if want := "CPU: 3 values from 10 to 80, last 42.5; GPU: no data"; c.AccessibilityHint() != want {
		t.Errorf("hint %q, want %q", c.AccessibilityHint(), want)
	}
	c.PushValue("GPU", 7)
	if want := "CPU: 3 values from 10 to 80, last 42.5; GPU: 1 value, 7"; c.AccessibilityHint() != want {
		t.Errorf("hint %q, want %q", c.AccessibilityHint(), want)
	}

	fixed := New(SeriesData([]Series{{Points: []DataPoint{{Value: 1}, {Value: 3}}}}))
	if want := "Series 1: 2 values from 1 to 3, last 3"; fixed.AccessibilityHint() != want {
		t.Errorf("hint %q, want %q", fixed.AccessibilityHint(), want)
	}
}
