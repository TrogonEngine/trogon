package progressbar_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/core/progressbar"
)

// A screen reader reads how far the work is.
func TestAccessible(t *testing.T) {
	bar := progressbar.New(progressbar.A11yLabel("Download"), progressbar.Value(.25))
	st := bar.AccessibilityState()
	if bar.AccessibilityRole() != a11y.RoleProgressBar || bar.AccessibilityLabel() != "Download" || bar.AccessibilityValue() != "25%" {
		t.Errorf("%v %q %q", bar.AccessibilityRole(), bar.AccessibilityLabel(), bar.AccessibilityValue())
	}
	if *st.ValueMin != 0 || *st.ValueMax != 100 || *st.ValueNow != 25 || st.ValueText != "25%" || st.Disabled {
		t.Errorf("state %+v", st)
	}
	if len(bar.AccessibilityActions()) != 0 {
		t.Errorf("actions %v", bar.AccessibilityActions())
	}

	bar.SetValue(.5)
	if *bar.AccessibilityState().ValueNow != 50 {
		t.Errorf("after SetValue: %v", *bar.AccessibilityState().ValueNow)
	}

	custom := progressbar.New(progressbar.Value(.5), progressbar.FormatLabelFn(func(float64) string { return "3 of 6" }), progressbar.Disabled(true))
	if custom.AccessibilityValue() != "3 of 6" || custom.AccessibilityState().ValueText != "3 of 6" || !custom.AccessibilityState().Disabled {
		t.Errorf("%q %+v", custom.AccessibilityValue(), custom.AccessibilityState())
	}
}
