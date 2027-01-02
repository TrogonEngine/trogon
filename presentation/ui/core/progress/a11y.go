package progress

import (
	"fmt"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
)

// AccessibilityRole returns that of a progress indicator.
func (*Widget) AccessibilityRole() a11y.Role { return a11y.RoleProgressBar }

// AccessibilityLabel returns the [A11yLabel].
func (w *Widget) AccessibilityLabel() string { return w.cfg.a11yLabel }

// AccessibilityHint returns nothing.
func (*Widget) AccessibilityHint() string { return "" }

// AccessibilityValue returns the value as [FormatLabelFn] writes it, or
// else as a percentage. An indeterminate spinner has none.
func (w *Widget) AccessibilityValue() string {
	if w.cfg.indeterminate {
		return ""
	}
	return valueText(w.cfg.formatLabel, w.Value())
}

// AccessibilityState returns the percentage done, or that work goes on
// for a spinner, and whether it is used.
func (w *Widget) AccessibilityState() a11y.State {
	if w.cfg.indeterminate {
		return a11y.State{Disabled: w.cfg.ResolvedDisabled(), Busy: true}
	}
	v := w.Value()
	return a11y.State{
		Disabled:  w.cfg.ResolvedDisabled(),
		ValueMin:  a11y.Float64Ptr(0),
		ValueMax:  a11y.Float64Ptr(percentMultiplier),
		ValueNow:  a11y.Float64Ptr(v * percentMultiplier),
		ValueText: valueText(w.cfg.formatLabel, v),
	}
}

// AccessibilityActions returns nil: it only shows progress.
func (*Widget) AccessibilityActions() []a11y.Action { return nil }

func valueText(format func(float64) string, v float64) string {
	if format != nil {
		return format(v)
	}
	return fmt.Sprintf("%.0f%%", v*percentMultiplier)
}

var _ a11y.Accessible = (*Widget)(nil)
