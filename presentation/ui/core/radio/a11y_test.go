package radio_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/core/radio"
)

// A screen reader reads the group and its items, and a press chooses one.
func TestAccessible(t *testing.T) {
	var changed []string
	rg := radio.NewGroup(
		radio.GroupA11yLabel("Size"),
		radio.Items(radio.ItemDef{Value: "s", Label: "Small"}, radio.ItemDef{Value: "m", Label: "Medium"}),
		radio.Selected("s"),
		radio.OnChange(func(v string) { changed = append(changed, v) }),
	)
	if rg.AccessibilityRole() != a11y.RoleRadioGroup || rg.AccessibilityLabel() != "Size" || rg.AccessibilityValue() != "Small" {
		t.Errorf("group: %v %q %q", rg.AccessibilityRole(), rg.AccessibilityLabel(), rg.AccessibilityValue())
	}
	small, medium := rg.ItemAt(0), rg.ItemAt(1)
	if small.AccessibilityRole() != a11y.RoleRadio || small.AccessibilityLabel() != "Small" {
		t.Errorf("item: %v %q", small.AccessibilityRole(), small.AccessibilityLabel())
	}
	if small.AccessibilityState().Checked != a11y.CheckedTrue || medium.AccessibilityState().Checked != a11y.CheckedFalse {
		t.Errorf("checked: %v %v", small.AccessibilityState(), medium.AccessibilityState())
	}
	if !a11y.HasAction(medium, a11y.ActionClick) {
		t.Errorf("actions %v", medium.AccessibilityActions())
	}

	if !a11y.Perform(medium, a11y.ActionClick) {
		t.Fatal("a press did nothing")
	}
	if rg.Selected() != "m" || medium.AccessibilityState().Checked != a11y.CheckedTrue || small.AccessibilityState().Checked != a11y.CheckedFalse {
		t.Errorf("after press: %q %v %v", rg.Selected(), medium.AccessibilityState(), small.AccessibilityState())
	}
	if len(changed) != 1 || changed[0] != "m" || !medium.NeedsRedraw() || !small.NeedsRedraw() {
		t.Errorf("changed %v, redraw %v %v", changed, medium.NeedsRedraw(), small.NeedsRedraw())
	}
	if rg.AccessibilityValue() != "Medium" {
		t.Errorf("group value %q", rg.AccessibilityValue())
	}
	if a11y.Perform(medium, a11y.ActionExpand) {
		t.Error("an action it does not report did something")
	}

	off := radio.NewGroup(radio.Items(radio.ItemDef{Value: "a", Label: "A"}), radio.GroupDisabled(true))
	if !off.AccessibilityState().Disabled || !off.ItemAt(0).AccessibilityState().Disabled || a11y.Perform(off.ItemAt(0), a11y.ActionClick) || off.Selected() != "" {
		t.Error("a disabled item was chosen")
	}
}
