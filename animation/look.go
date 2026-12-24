package anim

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

const maxLook = 8

// LookAt turns a chain, such as spine, neck and head, so that its last joint
// faces a model-space target. Each joint takes a share of the turn. Limits
// are measured from where the animation already looks. A target so close under
// the chin that leaning in loses sight of it is faced as nearly as possible.
type LookAt struct {
	Joints  []int      // from the body outwards, at most 8
	Shares  []float32  // per joint, equal when nil, need not sum to one
	Forward mgl32.Vec3 // the last joint's facing, in its own space
	Up      mgl32.Vec3 // model-space yaw axis
	Target  mgl32.Vec3
	// Limits in radians, up to π and π/2. A target behind the body relaxes
	// the yaw, so the head does not whip from one side to the other.
	MaxYaw, MaxPitch float32
	Weight           float32
}

func (l LookAt) Validate(r *Rig) error {
	if len(l.Joints) == 0 || len(l.Joints) > maxLook {
		return fmt.Errorf("look-at has %d joints, needs 1 to %d", len(l.Joints), maxLook)
	}
	for i, j := range l.Joints {
		if !r.has(j) || i > 0 && (j == l.Joints[i-1] || !r.descends(j, l.Joints[i-1])) {
			return fmt.Errorf("look-at joint %d does not continue the chain", j)
		}
	}
	if l.Shares != nil && len(l.Shares) != len(l.Joints) {
		return fmt.Errorf("look-at has %d shares for %d joints", len(l.Shares), len(l.Joints))
	}
	var total float32
	for i, s := range l.Shares {
		if !(s >= 0) || !finite(s) {
			return fmt.Errorf("look-at joint %d has share %v", l.Joints[i], s)
		}
		total += s
	}
	if l.Shares != nil && !(total > 0 && finite(total)) {
		return fmt.Errorf("look-at shares add up to %v", total)
	}
	if !finiteVec(l.Forward) || !finiteVec(l.Up) || length2(l.Forward) < 1e-12 || length2(l.Up) < 1e-12 {
		return fmt.Errorf("look-at needs forward and up directions")
	}
	if !(l.MaxYaw >= 0 && float64(l.MaxYaw) <= math.Pi+1e-6 && l.MaxPitch >= 0 && float64(l.MaxPitch) <= math.Pi/2+1e-6) {
		return fmt.Errorf("look-at limits %v and %v are out of range", l.MaxYaw, l.MaxPitch)
	}
	if !finite(l.Weight) {
		return fmt.Errorf("look-at has weight %v", l.Weight)
	}
	return nil
}

func (l LookAt) Apply(r *Rig, p Pose) {
	if !(l.Weight > 0) || !finiteVec(l.Target) {
		return
	}
	n := len(l.Joints)
	var at [maxLook]Local
	var share [maxLook]float32
	var total float32
	for i, j := range l.Joints {
		if i == 0 {
			at[i] = r.Global(p, j)
		} else {
			at[i] = at[i-1].then(r.below(p, l.Joints[i-1], j))
		}
		share[i] = 1
		if l.Shares != nil {
			share[i] = l.Shares[i]
		}
		total += share[i]
	}
	up := direction(l.Up, mgl32.Vec3{0, 1, 0})
	facing := at[n-1].Rotation.Rotate(direction(l.Forward, mgl32.Vec3{0, 0, 1}))
	eye := at[n-1].Position
	moved := func(turn mgl32.Quat) mgl32.Vec3 {
		eye := at[0].Position
		var done float32
		for i := 1; i < n; i++ {
			done += share[i-1] / total
			eye = eye.Add(power(turn, done).Rotate(at[i].Position.Sub(at[i-1].Position)))
		}
		return eye
	}
	// Turning the lower joints moves the eye, so aim again from there. Near
	// targets need the secant step, plain repetition may swing around them.
	var turn mgl32.Quat
	var lastEye, lastMiss mgl32.Vec3
	best := math.Inf(1)
	for i := range 16 {
		try := l.aim(facing, up, l.Target.Sub(eye))
		next := moved(try)
		miss := next.Sub(eye)
		if m := length2(miss); m < best {
			best, turn = m, try
		}
		if !(best > 1e-12) {
			break
		}
		step := next
		if d := miss.Sub(lastMiss); i > 0 && length2(d) > 1e-16 {
			back := max(-2, min(float32(float64(miss.Dot(d))/length2(d)), 2))
			step = next.Sub(next.Sub(lastEye).Mul(back))
		}
		lastEye, lastMiss = next, miss
		eye = step
	}
	// All shares turn about one axis, so each joint's part is the same
	// whether or not the joints below it have moved.
	for i, j := range l.Joints {
		g := at[i].Rotation
		part := power(turn, share[i]/total*min(l.Weight, 1))
		p[j].Rotation = unit(p[j].Rotation.Mul(g.Conjugate().Mul(part).Mul(g)))
	}
}

func power(q mgl32.Quat, t float32) mgl32.Quat { return mgl32.QuatSlerp(mgl32.QuatIdent(), q, t) }

// aim is the limited model-space turn from facing to a direction.
func (l LookAt) aim(facing, up, to mgl32.Vec3) mgl32.Quat {
	to = direction(to, facing)
	f, t := side(facing, up, mgl32.Vec3{}), side(to, up, mgl32.Vec3{})
	if f == (mgl32.Vec3{}) {
		return mgl32.QuatIdent() // already looks along the yaw axis
	}
	yaw := 0.0
	if t != (mgl32.Vec3{}) {
		yaw = math.Atan2(float64(up.Dot(f.Cross(t))), float64(f.Dot(t)))
	}
	if most := float64(l.MaxYaw); math.Abs(yaw) > most {
		behind := math.Pi - math.Abs(yaw)
		yaw = math.Copysign(most*min(1, behind/max(1e-3, min(.5, math.Pi-most))), yaw)
	}
	pitch := rise(to, up) - rise(facing, up)
	pitch = max(-float64(l.MaxPitch), min(pitch, float64(l.MaxPitch)))
	turn := mgl32.QuatRotate(float32(yaw), up)
	right := direction(turn.Rotate(f).Cross(up), f)
	return unit(mgl32.QuatRotate(float32(pitch), right).Mul(turn))
}

func rise(v, up mgl32.Vec3) float64 { return math.Asin(max(-1, min(float64(v.Dot(up)), 1))) }
