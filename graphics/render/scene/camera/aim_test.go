package camera

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestAimAssist(t *testing.T) {
	from := Look(mgl32.Vec3{0, 1, 0}, mgl32.Vec3{0, 1, -10})
	a := AimAssist{Slow: .5, Pull: 1, Angle: .1}
	right := []AimTarget{{Position: mgl32.Vec3{1.2, 1, -10}, Radius: .3}}
	if r, u := a.Turn(nil, from, 0, 0, false, .1, right); r != 0 || u != 0 {
		t.Errorf("it turned by itself: %v %v", r, u)
	}
	r, u := a.Turn(nil, from, 0, 0, true, .01, right)
	if r <= 0 || r > .01 || abs(u) > 1e-6 {
		t.Errorf("walking: %v %v", r, u)
	}
	// On the target it takes half of the turn away and does not pull.
	ahead := []AimTarget{{Position: mgl32.Vec3{0, 1, -10}, Radius: .5}, right[0]}
	if r, _ := a.Turn(nil, from, .2, 0, true, .01, ahead); abs(r-.1) > 1e-6 {
		t.Errorf("on the target: %v", r)
	}
	for name, target := range map[string]mgl32.Vec3{"behind": {0, 1, 10}, "beside": {9, 1, -10}, "far": {0, 1, -80}} {
		if r, u := a.Turn(nil, from, .2, .1, true, .01, []AimTarget{{Position: target}}); r != .2 || u != .1 {
			t.Errorf("%s: %v %v", name, r, u)
		}
	}
	// A wall hides the target.
	a.Layers = 1
	if r, _ := a.Turn(wall{z: -5}, from, .2, 0, true, .01, ahead); r != .2 {
		t.Errorf("through a wall: %v", r)
	}
	// It ends on the target and never swings past it.
	a = AimAssist{Pull: 3, Angle: .5}
	f := Follow{}
	far := []AimTarget{{Position: mgl32.Vec3{3, 2, -10}, Radius: .1}}
	for range 200 {
		f.Turn(a.Turn(nil, f.Update(nil, mgl32.Vec3{}, .1), 0, 0, true, .1, far))
	}
	if x := math.Atan2(3, 10); math.Abs(float64(-f.Yaw)-x) > .02 {
		t.Errorf("it ends at %v, want %v", -f.Yaw, x)
	}
}

func TestMark(t *testing.T) {
	from := Look(mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	fov := float32(math.Pi / 2) // half the height is as far as the depth
	m := MarkOf(from, fov, 2, mgl32.Vec3{10, 5, -10}, .1)
	if !m.Seen || abs(m.X-.75) > 1e-4 || abs(m.Y-.25) > 1e-4 || abs(m.Distance-15) > 1e-4 {
		t.Errorf("ahead: %+v", m)
	}
	m = MarkOf(from, fov, 2, mgl32.Vec3{100, 0, -10}, .1)
	if m.Seen || abs(m.X-.95) > 1e-4 || abs(m.Y-.5) > 1e-4 || abs(m.Angle-math.Pi/2) > 1e-4 {
		t.Errorf("right: %+v", m)
	}
	m = MarkOf(from, fov, 2, mgl32.Vec3{-1, 0, 10}, .1)
	if m.Seen || abs(m.X-.05) > 1e-4 || m.Angle > 0 {
		t.Errorf("behind to the left: %+v", m)
	}
	if m = MarkOf(from, fov, 2, mgl32.Vec3{0, 0, 10}, .1); m.Seen || abs(m.Y-.9) > 1e-4 {
		t.Errorf("behind: %+v", m)
	}
}

func abs(v float32) float32 { return max(v, -v) }
