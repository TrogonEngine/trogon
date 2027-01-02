package chip_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/core/chip"
)

// A screen reader reads a filter chip as a toggle, and a press toggles it.
func TestAccessible(t *testing.T) {
	var got []bool
	filter := chip.New(chip.Label("Open"), chip.Selectable(true), chip.OnSelectedChanged(func(v bool) { got = append(got, v) }))
	if filter.AccessibilityRole() != a11y.RoleToggleButton || filter.AccessibilityLabel() != "Open" || filter.AccessibilityState().Checked != a11y.CheckedFalse {
		t.Errorf("%v %q %+v", filter.AccessibilityRole(), filter.AccessibilityLabel(), filter.AccessibilityState())
	}
	if !a11y.Perform(filter, a11y.ActionClick) || !filter.Selected() || filter.AccessibilityState().Checked != a11y.CheckedTrue || len(got) != 1 || !got[0] || !filter.NeedsRedraw() {
		t.Errorf("after press: %v %+v %v", filter.Selected(), filter.AccessibilityState(), got)
	}

	clicks := 0
	action := chip.New(chip.Label("Retry"), chip.OnClick(func() { clicks++ }))
	if action.AccessibilityRole() != a11y.RoleButton || !a11y.Perform(action, a11y.ActionClick) || clicks != 1 {
		t.Errorf("%v clicks %d", action.AccessibilityRole(), clicks)
	}

	off := chip.New(chip.Label("Off"), chip.OnClick(func() { clicks++ }), chip.Disabled(true))
	if !off.AccessibilityState().Disabled || a11y.Perform(off, a11y.ActionClick) || clicks != 1 {
		t.Error("a disabled chip was pressed")
	}
}
