package splitview_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/core/splitview"
)

// A screen reader reads where the divider is, moves it and collapses the
// first panel.
func TestAccessible(t *testing.T) {
	var ratios []float32
	w := splitview.New(splitview.InitialRatio(.5), splitview.CollapsibleOpt(true), splitview.OnRatioChange(func(r float32) { ratios = append(ratios, r) }))
	if w.AccessibilityRole() != a11y.RoleGroup {
		t.Errorf("role %v", w.AccessibilityRole())
	}
	divider := w.AccessibilityChildren()[0]
	st := divider.AccessibilityState()
	if divider.AccessibilityRole() != a11y.RoleSeparator || divider.AccessibilityLabel() != "Vertical divider" || *st.ValueNow != 50 || *st.ValueMax != 100 || !st.IsExpanded() {
		t.Errorf("divider %v %q %+v", divider.AccessibilityRole(), divider.AccessibilityLabel(), st)
	}

	if !a11y.Perform(divider, a11y.ActionIncrement) {
		t.Fatal("increment did nothing")
	}
	if now := *w.AccessibilityChildren()[0].AccessibilityState().ValueNow; now < 54.9 || now > 55.1 || len(ratios) != 1 {
		t.Errorf("after increment: %v %v", now, ratios)
	}

	if !a11y.Perform(divider, a11y.ActionCollapse) {
		t.Fatal("collapse did nothing")
	}
	divider = w.AccessibilityChildren()[0]
	if st := divider.AccessibilityState(); st.IsExpanded() || *st.ValueNow != 0 || !a11y.HasAction(divider, a11y.ActionExpand) {
		t.Errorf("after collapse: %+v %v", st, divider.AccessibilityActions())
	}
	if !a11y.Perform(divider, a11y.ActionExpand) {
		t.Fatal("expand did nothing")
	}
	if now := *w.AccessibilityChildren()[0].AccessibilityState().ValueNow; now < 54.9 || now > 55.1 {
		t.Errorf("after expand: %v", now)
	}

	fixed := splitview.New(splitview.InitialRatio(1))
	if d := fixed.AccessibilityChildren()[0]; a11y.Perform(d, a11y.ActionIncrement) || a11y.HasAction(d, a11y.ActionCollapse) || d.AccessibilityState().IsExpandable() {
		t.Error("a divider at the end moved, or one that cannot collapse can")
	}
}
