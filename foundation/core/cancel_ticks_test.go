package core

import "testing"

func TestCancelTicks(t *testing.T) {
	var c Clock
	w := &World{stepOnly: true}
	c.RequestTicks(5)
	w.pending = 5
	for _, step := range []struct{ cancel, left int }{{2, 3}, {-4, 3}, {0, 3}, {9, 0}} {
		c.CancelTicks(step.cancel)
		w.CancelTicks(step.cancel)
		if c.RequestedTicks() != step.left || w.PendingTicks() != step.left {
			t.Errorf("after cancelling %d: %d and %d are left, want %d", step.cancel, c.RequestedTicks(), w.PendingTicks(), step.left)
		}
	}
}
