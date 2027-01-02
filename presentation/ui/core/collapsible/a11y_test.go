package collapsible

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// A screen reader reads the header as a button that expands the section.
func TestAccessible(t *testing.T) {
	var toggled []bool
	w := New(Title("Advanced"), Animated(false), OnToggle(func(v bool) { toggled = append(toggled, v) }))
	if w.AccessibilityRole() != a11y.RoleGroup || w.AccessibilityLabel() != "Advanced" {
		t.Errorf("section %v %q", w.AccessibilityRole(), w.AccessibilityLabel())
	}
	header, ok := w.Children()[0].(a11y.Accessible)
	if !ok {
		t.Fatal("the header is not accessible")
	}
	st := header.AccessibilityState()
	if header.AccessibilityRole() != a11y.RoleButton || header.AccessibilityLabel() != "Advanced" || !st.IsExpandable() || st.IsExpanded() {
		t.Errorf("header %v %q %+v", header.AccessibilityRole(), header.AccessibilityLabel(), st)
	}
	if a11y.Perform(header, a11y.ActionCollapse) {
		t.Error("a collapsed section collapsed")
	}

	if !a11y.Perform(header, a11y.ActionExpand) {
		t.Fatal("expand did nothing")
	}
	if !w.IsExpanded() || !header.AccessibilityState().IsExpanded() || len(toggled) != 1 || !toggled[0] || !w.NeedsRedraw() {
		t.Errorf("after expand: %v %+v %v", w.IsExpanded(), header.AccessibilityState(), toggled)
	}
	if !a11y.HasAction(header, a11y.ActionCollapse) || a11y.HasAction(header, a11y.ActionExpand) {
		t.Errorf("actions %v", header.AccessibilityActions())
	}
	if !a11y.Perform(header, a11y.ActionCollapse) || w.IsExpanded() {
		t.Error("collapse did nothing")
	}

	w.SetEnabled(false)
	if !header.AccessibilityState().Disabled || a11y.Perform(header, a11y.ActionExpand) {
		t.Error("a disabled section expanded")
	}
}

var _ widget.Widget = (*headerTextWidget)(nil)
