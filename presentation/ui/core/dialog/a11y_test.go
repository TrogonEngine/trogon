package dialog

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func showForA11y(t *testing.T, w *Widget) *surfaceWidget {
	t.Helper()
	ctx := widget.NewContext()
	ctx.SetWindowSize(geometry.Sz(800, 600))
	ctx.SetOverlayManager(&internalMockOverlayManager{})
	w.Show(ctx)
	if w.surface == nil {
		t.Fatal("not shown")
	}
	return w.surface
}

// A screen reader reads an open dialog as modal, with its content and
// buttons, presses a button and dismisses it.
func TestAccessible(t *testing.T) {
	var log []string
	w := New(Title("Save changes?"), Content(primitives.Text("Unsaved work is lost.")),
		Actions(Action{Label: "Discard", OnClick: func() { log = append(log, "discard") }}, Action{Label: "Save", Default: true, OnClick: func() { log = append(log, "save") }}),
		OnClose(func() { log = append(log, "close") }))
	s := showForA11y(t, w)
	if s.AccessibilityRole() != a11y.RoleDialog || s.AccessibilityLabel() != "Save changes?" || !s.AccessibilityState().Modal || !a11y.HasAction(s, a11y.ActionDismiss) {
		t.Errorf("%v %q %+v %v", s.AccessibilityRole(), s.AccessibilityLabel(), s.AccessibilityState(), s.AccessibilityActions())
	}
	children := s.AccessibilityChildren()
	if len(children) != 3 || children[0].AccessibilityLabel() != "Unsaved work is lost." {
		t.Fatalf("children %v", children)
	}
	discard, save := children[1], children[2]
	if discard.AccessibilityRole() != a11y.RoleButton || discard.AccessibilityLabel() != "Discard" || discard.AccessibilityState().Focused || !save.AccessibilityState().Focused {
		t.Errorf("buttons %q %+v %+v", discard.AccessibilityLabel(), discard.AccessibilityState(), save.AccessibilityState())
	}

	if !a11y.Perform(save, a11y.ActionClick) || w.IsOpen() || len(log) != 2 || log[0] != "save" || log[1] != "close" {
		t.Errorf("after save: open %v, %v", w.IsOpen(), log)
	}
	if a11y.Perform(save, a11y.ActionClick) || a11y.Perform(s, a11y.ActionDismiss) {
		t.Error("a closed dialog acted")
	}

	s = showForA11y(t, w)
	if !a11y.Perform(s, a11y.ActionDismiss) || w.IsOpen() {
		t.Error("dismiss did not close it")
	}

	locked := New(Title("Wait"), DismissibleOpt(false), EscapeToCloseOpt(false))
	s = showForA11y(t, locked)
	if a11y.HasAction(s, a11y.ActionDismiss) || a11y.Perform(s, a11y.ActionDismiss) || !locked.IsOpen() {
		t.Error("a dialog that cannot be dismissed was")
	}
}
