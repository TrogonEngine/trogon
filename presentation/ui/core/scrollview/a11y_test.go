package scrollview

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
)

// A screen reader reads the scroll position and scrolls a page or a step.
func TestAccessible(t *testing.T) {
	var scrolled []float32
	w := New(&mockWidget{}, ScrollStep(10), OnScroll(func(_, y float32) { scrolled = append(scrolled, y) }))
	w.viewportSize = geometry.Sz(100, 100)
	w.contentSize = geometry.Sz(100, 250)
	if w.AccessibilityRole() != a11y.RoleScrollView {
		t.Errorf("role %v", w.AccessibilityRole())
	}
	if got := w.AccessibilityActions(); !slices.Equal(got, []a11y.Action{a11y.ActionScrollDown}) {
		t.Errorf("actions at the top %v", got)
	}
	bars := w.AccessibilityChildren()
	if len(bars) != 1 {
		t.Fatalf("%d scroll bars", len(bars))
	}
	st := bars[0].AccessibilityState()
	if bars[0].AccessibilityRole() != a11y.RoleScrollBar || bars[0].AccessibilityLabel() != "Vertical" || *st.ValueMin != 0 || *st.ValueMax != 150 || *st.ValueNow != 0 {
		t.Errorf("bar %v %q %+v", bars[0].AccessibilityRole(), bars[0].AccessibilityLabel(), st)
	}

	if !a11y.Perform(w, a11y.ActionScrollDown) {
		t.Fatal("scroll down did nothing")
	}
	if _, y := w.ScrollOffset(); y != 100 || !w.NeedsRedraw() || !slices.Equal(scrolled, []float32{100}) {
		t.Errorf("after a page: %v %v", y, scrolled)
	}
	if got := w.AccessibilityActions(); !slices.Equal(got, []a11y.Action{a11y.ActionScrollUp, a11y.ActionScrollDown}) {
		t.Errorf("actions in the middle %v", got)
	}
	if !a11y.Perform(w, a11y.ActionScrollDown) {
		t.Fatal("the last page did nothing")
	}
	if _, y := w.ScrollOffset(); y != 150 || a11y.Perform(w, a11y.ActionScrollDown) {
		t.Errorf("scrolled past the end: %v", y)
	}

	bar := w.AccessibilityChildren()[0]
	if *bar.AccessibilityState().ValueNow != 150 || !a11y.Perform(bar, a11y.ActionDecrement) {
		t.Fatal("a step up did nothing")
	}
	if _, y := w.ScrollOffset(); y != 140 {
		t.Errorf("after a step up: %v", y)
	}
	if a11y.Perform(w, a11y.ActionScrollLeft) {
		t.Error("a vertical view scrolled left")
	}

	w.SetEnabled(false)
	if a11y.Perform(w, a11y.ActionScrollUp) || a11y.Perform(w.AccessibilityChildren()[0], a11y.ActionDecrement) {
		t.Error("a disabled view scrolled")
	}

	both := New(&mockWidget{}, DirectionOpt(Both))
	both.viewportSize = geometry.Sz(100, 100)
	both.contentSize = geometry.Sz(300, 50)
	bars = both.AccessibilityChildren()
	if len(bars) != 1 || bars[0].AccessibilityLabel() != "Horizontal" || !a11y.Perform(both, a11y.ActionScrollRight) {
		t.Fatalf("horizontal bars %v", bars)
	}
	if x, _ := both.ScrollOffset(); x != 100 {
		t.Errorf("after a page right: %v", x)
	}
}
