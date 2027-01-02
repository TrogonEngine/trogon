package tabview

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
)

// A screen reader reads the tabs, which one is chosen, and chooses one.
func TestAccessible(t *testing.T) {
	var selected, closed []int
	w := New([]Tab{{Label: "Scene"}, {Label: "Script", Closeable: true}, {Label: "Locked", Disabled: true}},
		OnSelect(func(i int) { selected = append(selected, i) }), OnClose(func(i int) { closed = append(closed, i) }))
	if w.AccessibilityRole() != a11y.RoleTabList || w.AccessibilityValue() != "Scene" {
		t.Errorf("%v %q", w.AccessibilityRole(), w.AccessibilityValue())
	}
	tabs := w.AccessibilityChildren()
	if len(tabs) != 3 {
		t.Fatalf("%d tabs", len(tabs))
	}
	for i, want := range []a11y.State{{Selected: true}, {}, {Disabled: true}} {
		if tabs[i].AccessibilityRole() != a11y.RoleTab || tabs[i].AccessibilityState() != want {
			t.Errorf("tab %d: %v %+v", i, tabs[i].AccessibilityRole(), tabs[i].AccessibilityState())
		}
	}
	if a11y.HasAction(tabs[0], a11y.ActionDismiss) || !a11y.HasAction(tabs[1], a11y.ActionDismiss) {
		t.Errorf("close actions %v %v", tabs[0].AccessibilityActions(), tabs[1].AccessibilityActions())
	}

	if !a11y.Perform(tabs[1], a11y.ActionSelect) {
		t.Fatal("select did nothing")
	}
	if w.SelectedIndex() != 1 || len(selected) != 1 || selected[0] != 1 || w.AccessibilityValue() != "Script" {
		t.Errorf("after select: %d %v %q", w.SelectedIndex(), selected, w.AccessibilityValue())
	}
	tabs = w.AccessibilityChildren()
	if tabs[0].AccessibilityState().Selected || !tabs[1].AccessibilityState().Selected {
		t.Error("the selected state did not move")
	}
	if a11y.Perform(tabs[1], a11y.ActionSelect) || a11y.Perform(tabs[2], a11y.ActionSelect) {
		t.Error("the chosen or a disabled tab was selected")
	}
	if !a11y.Perform(tabs[1], a11y.ActionDismiss) || len(closed) != 1 || closed[0] != 1 {
		t.Errorf("closed %v", closed)
	}
	if a11y.Perform(tabs[0], a11y.ActionDismiss) {
		t.Error("a tab that cannot close closed")
	}
}
