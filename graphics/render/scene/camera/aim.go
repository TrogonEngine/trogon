package camera

import (
	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/exact"
)

// AimAssist helps a player who aims with a stick, a touch screen or limited
// movement. It slows the turn near a target, so that the aim does not jump
// over it, and pulls it along. The zero value does nothing. Leave it off for a
// mouse, and let the player choose.
type AimAssist struct {
	// Slow is how much of the turn it takes away on a target, from 0 to 1.
	Slow float32
	// Pull is how fast it turns the camera to a target, in radians per
	// second. It pulls only while the player turns or moves.
	Pull float32
	// Angle is how far beside a target it begins, in radians. 0 means 0.1.
	Angle float32
	// Range is how far away a target can be, in metres. 0 means 50.
	Range float32
	// Layers are the colliders that hide a target: walls, without the
	// targets' own and the player's. 0 means that nothing does.
	Layers uint32
}

// AimTarget is something to aim at: a ball around a point.
type AimTarget struct {
	Position mgl32.Vec3
	Radius   float32
}

// Turn returns the turn to give to [Follow.Turn] in place of the player's own,
// both to the right and up in radians. from is the camera's last pose, moving
// is whether the character walks, and space can be nil.
func (a AimAssist) Turn(space physics.Space, from Pose, right, up float32, moving bool, dt float32, targets []AimTarget) (float32, float32) {
	reach, angle := a.Range, a.Angle
	if reach <= 0 {
		reach = 50
	}
	if angle <= 0 {
		angle = .1
	}
	inverse := mgl32.Quat{W: from.Rotation.W, V: mgl32.Vec3{-from.Rotation.V[0], -from.Rotation.V[1], -from.Rotation.V[2]}}
	var power, dx, dy, inside float32
	for _, t := range targets {
		d := add(t.Position, from.Position, -1)
		far := length(d)
		if far > reach || far < 1e-3 {
			continue
		}
		v := rotate(inverse, d)
		if v[2] >= 0 {
			continue // behind
		}
		// The angles to the target, to the right and up, and beside its edge.
		x := float32(exact.Atan2(float64(v[0]), float64(-v[2])))
		y := float32(exact.Atan2(float64(v[1]), exact.Hypot(float64(v[0]), float64(v[2]))))
		size := float32(exact.Atan2(float64(t.Radius), float64(far)))
		off := float32(exact.Hypot(float64(x), float64(y)))
		p := 1 - max(0, off-size)/angle
		if p <= power || a.hidden(space, from.Position, d, far-t.Radius) {
			continue
		}
		power, dx, dy, inside = min(p, 1), x, y, size
	}
	if power <= 0 {
		return right, up
	}
	turning := right != 0 || up != 0
	keep := 1 - float32(mgl32.Clamp(a.Slow, 0, 1)*power)
	right, up = float32(right*keep), float32(up*keep)
	if off := float32(exact.Hypot(float64(dx), float64(dy))); a.Pull > 0 && (turning || moving) && off > 1e-5 {
		// It stops inside the target, so that the player still picks the spot.
		if far := off - float32(inside/2); far > 0 {
			step := float32(min(float32(float32(a.Pull*power)*dt), far) / off)
			right, up = right+float32(dx*step), up+float32(dy*step)
		}
	}
	return right, up
}

func (a AimAssist) hidden(space physics.Space, from, d mgl32.Vec3, far float32) bool {
	if space == nil || a.Layers == 0 || far <= 0 {
		return false
	}
	l := length(d)
	_, hit := space.SphereCast(from, .01, mgl32.Vec3{d[0] / l, d[1] / l, d[2] / l}, far, a.Layers)
	return hit
}

// Mark is where a sign for a place in the world goes on the screen, such as
// one for a goal, a team mate or damage.
type Mark struct {
	// X and Y are the spot, from 0 at the left and the top to 1 at the right
	// and the bottom.
	X, Y float32
	// Seen is whether the place itself is there. Otherwise the spot is on the
	// screen's edge, towards the place.
	Seen bool
	// Angle is where an arrow at the edge points: clockwise from up, in
	// radians.
	Angle float32
	// Distance is how far away the place is, in metres.
	Distance float32
}

// MarkOf returns the mark of a place for a camera with a field of view of fovY
// radians and a screen that is aspect times as wide as high. edge is the
// margin kept to the screen's edges, as a share of its height.
func MarkOf(from Pose, fovY, aspect float32, place mgl32.Vec3, edge float32) Mark {
	inverse := mgl32.Quat{W: from.Rotation.W, V: mgl32.Vec3{-from.Rotation.V[0], -from.Rotation.V[1], -from.Rotation.V[2]}}
	d := add(place, from.Position, -1)
	v := rotate(inverse, d)
	m := Mark{Distance: length(d)}
	s, c := sincos(float64(fovY) / 2)
	half := s / c
	// The spot from the middle, in halves of the screen's height, Y up.
	x, y, ahead := v[0]/half, v[1]/half, -v[2]
	w, h := aspect-2*edge, 1-2*edge
	if ahead > 1e-4 {
		x, y = x/ahead, y/ahead
		m.Seen = max(x, -x) <= w && max(y, -y) <= h
	}
	if !m.Seen {
		if max(x, -x, y, -y) < 1e-5 {
			y = -1 // straight behind: down, as if to turn around
		}
		k := min(w/max(x, -x, 1e-6), h/max(y, -y, 1e-6))
		x, y = float32(x*k), float32(y*k)
	}
	m.Angle = float32(exact.Atan2(float64(x), float64(y)))
	m.X, m.Y = .5+float32(x/float32(2*aspect)), .5-float32(y/2)
	return m
}
