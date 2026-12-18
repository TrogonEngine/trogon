package together

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestCorrectionResets(t *testing.T) {
	var v presentation
	check := func(tick uint64, x float32, active bool, want float32) {
		t.Helper()
		v.observe(tick, mgl32.Vec3{x, 0, 0}, active)
		if v.offset[0] != want || (v.left > 0) != (want != 0) {
			t.Fatalf("tick %d at %f: offset %v for %v, want %f", tick, x, v.offset, v.left, want)
		}
	}
	check(8, 0, false, 0)
	check(8, 1, true, 0)  // joined while replaying
	check(9, 2, true, 0)  // ordinary motion
	check(6, 0, false, 0) // a replay starts at an older checkpoint
	check(9, 3, true, -1)
	check(9, 4, true, -2) // another correction before the frame is drawn
	check(9, 6, true, 0)  // bounded even when corrections accumulate
	check(9, 5, true, 1)
	check(10, 30, true, 0) // teleport
	check(10, 31, true, -1)
	check(11, 31, false, 0) // left
}
