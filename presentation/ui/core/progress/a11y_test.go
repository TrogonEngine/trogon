package progress_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/core/progress"
)

// A screen reader reads how far the work is, or that it goes on.
func TestAccessible(t *testing.T) {
	ring := progress.New(progress.A11yLabel("Upload"), progress.Value(.4))
	st := ring.AccessibilityState()
	if ring.AccessibilityRole() != a11y.RoleProgressBar || ring.AccessibilityLabel() != "Upload" || ring.AccessibilityValue() != "40%" {
		t.Errorf("%v %q %q", ring.AccessibilityRole(), ring.AccessibilityLabel(), ring.AccessibilityValue())
	}
	if *st.ValueMin != 0 || *st.ValueMax != 100 || *st.ValueNow != 40 || st.ValueText != "40%" || st.Busy {
		t.Errorf("state %+v", st)
	}

	spinner := progress.New(progress.Indeterminate(true))
	st = spinner.AccessibilityState()
	if !st.Busy || st.HasNumericValue() || spinner.AccessibilityValue() != "" || len(spinner.AccessibilityActions()) != 0 {
		t.Errorf("spinner %+v %q", st, spinner.AccessibilityValue())
	}
}
