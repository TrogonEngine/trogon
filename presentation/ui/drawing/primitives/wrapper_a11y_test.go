package primitives_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/core/chip"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
)

// An action asked of a wrapper reaches its child.
func TestWrapperPerformsChildAction(t *testing.T) {
	clicks := 0
	exp := primitives.Expanded(chip.New(chip.Label("Retry"), chip.OnClick(func() { clicks++ })))
	if !a11y.Perform(exp, a11y.ActionClick) || clicks != 1 {
		t.Errorf("clicks %d", clicks)
	}
	if a11y.Perform(primitives.Expanded(primitives.Box()), a11y.ActionClick) {
		t.Error("a box was clicked")
	}
}
