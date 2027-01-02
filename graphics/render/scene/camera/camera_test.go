package camera

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/exact/exacttest"
)

// wall is a space with one wall, at z.
type wall struct {
	physics.Space
	z float32
}

func (w wall) SphereCast(from mgl32.Vec3, radius float32, dir mgl32.Vec3, dist float32, _ uint32) (physics.Hit, bool) {
	gap := w.z - from[2]
	side := float32(math.Copysign(1, float64(gap)))
	if gap*dir[2] <= 0 {
		return physics.Hit{}, false
	}
	d := max((gap*side-radius)/(dir[2]*side), 0)
	return physics.Hit{Distance: d, Normal: mgl32.Vec3{0, 0, -side}}, d <= dist
}

func near(t *testing.T, what string, got, want mgl32.Vec3) {
	t.Helper()
	if got.Sub(want).Len() > 1e-4 {
		t.Errorf("%s is %v, want %v", what, got, want)
	}
}

func ahead(p Pose) mgl32.Vec3 { return p.Rotation.Rotate(mgl32.Vec3{0, 0, -1}) }

func TestLook(t *testing.T) {
	for _, at := range []mgl32.Vec3{{0, 0, -5}, {3, 2, 1}, {-4, -1, 2}, {0, 1, 7}, {2, 0, 0}} {
		eye := mgl32.Vec3{.5, 1, .2}
		p := Look(eye, at)
		near(t, "the direction", ahead(p), at.Sub(eye).Normalize())
		if right := p.Rotation.Rotate(mgl32.Vec3{1, 0, 0}); math.Abs(float64(right[1])) > 1e-5 {
			t.Errorf("the horizon is tilted: %v", right)
		}
	}
}

func TestFollowLooksAtSubject(t *testing.T) {
	f := Follow{Distance: 4, Offset: mgl32.Vec3{0, 1.5, 0}}
	subject := mgl32.Vec3{3, 1, -2}
	for range 40 {
		f.Turn(.4, -.05)
		p := f.Update(nil, subject, .02)
		at := subject.Add(f.Offset)
		near(t, "the point 4 m ahead", p.Position.Add(ahead(p).Mul(4)), at)
	}
	if f.Pitch != 1.5 {
		t.Errorf("the pitch is %g, past its limit", f.Pitch)
	}
}

func TestTurnAndDirection(t *testing.T) {
	var f Follow
	near(t, "forward", f.Direction(0, 1), mgl32.Vec3{0, 0, -1})
	near(t, "right", f.Direction(1, 0), mgl32.Vec3{1, 0, 0})
	f.Turn(math.Pi/2, 0)
	near(t, "forward after a right turn", f.Direction(0, 1), mgl32.Vec3{1, 0, 0})
	near(t, "the view", ahead(f.Update(nil, mgl32.Vec3{}, .02)), mgl32.Vec3{1, 0, 0})
	f.Turn(0, .5)
	if d := ahead(f.Update(nil, mgl32.Vec3{}, .02)); d[1] <= 0 {
		t.Errorf("looking up looks along %v", d)
	}
}

func TestShoulderIsOnTheRight(t *testing.T) {
	f := Follow{Distance: 3, Shoulder: .5}
	near(t, "the camera", f.Update(nil, mgl32.Vec3{}, .02).Position, mgl32.Vec3{.5, 0, 3})
}

func TestStopsAtWallAndReturns(t *testing.T) {
	f := Follow{Distance: 4, Return: 5}
	if z := f.Update(wall{z: 2}, mgl32.Vec3{}, .1).Position[2]; z > 1.8 || z < 1.7 {
		t.Fatalf("the camera is at z %g, with a wall at 2", z)
	}
	z := f.Update(nil, mgl32.Vec3{}, .1).Position[2]
	if z < 2.2 || z > 2.3 {
		t.Errorf("0.1 s after the wall went, the camera is at z %g", z)
	}
	for range 10 {
		z = f.Update(nil, mgl32.Vec3{}, .1).Position[2]
	}
	if z != 4 || f.Behind() != 4 {
		t.Errorf("the camera came back to %g", z)
	}
	if z = f.Update(wall{z: .1}, mgl32.Vec3{}, .1).Position[2]; z != 0 {
		t.Errorf("against a wall the camera is at %g", z)
	}
}

func TestLag(t *testing.T) {
	f := Follow{Lag: .2}
	f.Update(nil, mgl32.Vec3{}, .02)
	x := float32(0)
	for range 200 { // 5 m/s
		x += .1
		at := f.Update(nil, mgl32.Vec3{x}, .02).Position[0]
		if at >= x {
			t.Fatalf("the camera at %g does not trail %g", at, x)
		}
	}
	if behind := x - f.pivot[0]; behind < .9 || behind > 1.1 {
		t.Errorf("at 5 m/s with 0.2 s of lag the camera is %g m behind", behind)
	}
	// Trailing does not leave the camera on the other side of a wall.
	f = Follow{Lag: 10}
	f.Update(nil, mgl32.Vec3{}, .02)
	if z := f.Update(wall{z: 1}, mgl32.Vec3{0, 0, 2}, .02).Position[2]; z < 1 {
		t.Errorf("the camera is at z %g, behind the wall at 1", z)
	}
	f.Cut()
	near(t, "the camera after a cut", f.Update(nil, mgl32.Vec3{9, 0, 0}, .02).Position, mgl32.Vec3{9, 0, 0})
}

func TestMix(t *testing.T) {
	a, b := Look(mgl32.Vec3{}, mgl32.Vec3{0, 0, -1}), Look(mgl32.Vec3{2, 0, 0}, mgl32.Vec3{3, 0, 0})
	if Mix(a, b, 0).Position != a.Position || Mix(a, b, 2).Position != b.Position {
		t.Error("the ends are not the two cameras")
	}
	b.Rotation = b.Rotation.Scale(-1) // the same rotation
	m := Mix(a, b, .5)
	near(t, "the middle", m.Position, mgl32.Vec3{1, 0, 0})
	near(t, "the middle's direction", ahead(m), mgl32.Vec3{1, 0, -1}.Normalize())
}

func TestShake(t *testing.T) {
	still := Look(mgl32.Vec3{1, 2, 3}, mgl32.Vec3{4, 2, 0})
	s := Shake{Move: .1, Turn: .05, Seconds: .5}
	if s.Update(still, .02) != still {
		t.Error("the camera shakes without a hit")
	}
	s.Hit(.7)
	s.Hit(.7)
	saved := s
	var most float32
	for i := range 25 {
		p := s.Update(still, .02)
		if p != saved.Update(still, .02) {
			t.Fatalf("a copy shakes differently at frame %d", i)
		}
		most = max(most, p.Position.Sub(still.Position).Len())
		if d := math.Abs(float64(p.Rotation.Len() - 1)); d > 1e-5 {
			t.Fatalf("the rotation is %g off", d)
		}
	}
	if most < .02 || most > .15 {
		t.Errorf("the strongest shake is %g m", most)
	}
	if s.Update(still, .02) != still {
		t.Error("the shake did not end after half a second")
	}
	off := Shake{}
	off.Hit(1)
	if d := off.Update(still, .02).Position.Sub(still.Position).Len(); d != 0 {
		t.Errorf("a shake that is off moves the camera by %g", d)
	}
}

// The same input gives the same bits on every processor.
func TestSameOnEveryProcessor(t *testing.T) { exacttest.Check(t, []string{"."}) }
