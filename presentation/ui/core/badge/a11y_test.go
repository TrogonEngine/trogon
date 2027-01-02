package badge_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/core/badge"
)

// A screen reader reads the count, and skips a badge that shows nothing.
func TestAccessible(t *testing.T) {
	b := badge.New(badge.A11yLabel("Unread"), badge.Count(120), badge.Max(99))
	if b.AccessibilityRole() != a11y.RoleBadge || b.AccessibilityLabel() != "Unread" || b.AccessibilityValue() != "99+" || b.AccessibilityState() != (a11y.State{}) {
		t.Errorf("%v %q %q %+v", b.AccessibilityRole(), b.AccessibilityLabel(), b.AccessibilityValue(), b.AccessibilityState())
	}
	b.SetCount(0)
	if !b.AccessibilityState().Hidden {
		t.Error("an empty badge is read")
	}
	dot := badge.New(badge.Dot(true), badge.A11yLabel("New"))
	if dot.AccessibilityValue() != "" || dot.AccessibilityState().Hidden || len(dot.AccessibilityActions()) != 0 {
		t.Errorf("dot %q %+v", dot.AccessibilityValue(), dot.AccessibilityState())
	}
}
