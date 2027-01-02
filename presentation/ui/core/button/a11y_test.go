package button_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/checkbox"
	"github.com/trogonengine/trogon/presentation/ui/core/slider"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/state"
)

// What a screen reader gets from the controls of a form.
func TestAccessible(t *testing.T) {
	for _, c := range []struct {
		w                  a11y.Accessible
		role               a11y.Role
		label, hint, value string
		state              a11y.State
	}{
		{button.New(button.Text("Save"), button.A11yHint("Writes the file"), button.Disabled(true)), a11y.RoleButton, "Save", "Writes the file", "", a11y.State{Disabled: true}},
		{checkbox.New(checkbox.LabelOpt("Sound"), checkbox.Checked(true)), a11y.RoleCheckbox, "Sound", "", "", a11y.State{Checked: a11y.CheckedTrue}},
		{checkbox.New(checkbox.Indeterminate(true)), a11y.RoleCheckbox, "", "", "", a11y.State{Checked: a11y.CheckedMixed}},
		{slider.New(slider.A11yHint("Volume"), slider.Max(1), slider.Value(.25)), a11y.RoleSlider, "Volume", "", "0.25", a11y.State{}},
		{textfield.New(textfield.Placeholder("Name"), textfield.Value(state.NewSignal("Ann"))), a11y.RoleTextField, "Name", "", "Ann", a11y.State{}}, //nolint:staticcheck // the old option must work too
		{textfield.New(textfield.InputTypeOpt(textfield.TypeSearch)), a11y.RoleSearchBox, "", "", "", a11y.State{}},
	} {
		if c.w.AccessibilityRole() != c.role || c.w.AccessibilityLabel() != c.label || c.w.AccessibilityHint() != c.hint || c.w.AccessibilityValue() != c.value || c.w.AccessibilityState() != c.state {
			t.Errorf("%v %q: %v %q %q %q %v", c.role, c.label, c.w.AccessibilityRole(), c.w.AccessibilityLabel(), c.w.AccessibilityHint(), c.w.AccessibilityValue(), c.w.AccessibilityState())
		}
		if len(c.w.AccessibilityActions()) == 0 {
			t.Errorf("%v has no actions", c.role)
		}
	}
}
