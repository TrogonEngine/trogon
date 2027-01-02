package anim

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Inertia settles an inertialized transition: it samples only the new pose,
// and hides the change with a difference that eases out. It remembers the
// last two poses it gave out. In the tick a transition fires, each joint goes
// on as it moved, and the difference from the new pose, and how fast that
// changes, ease to zero over the fade along a quintic that ends without speed
// or acceleration. A transition that fires while another settles starts from
// the settling pose, so it carries what was left of the old difference.
//
// A [Layer] with an Inertia settles its graph's transitions. Elsewhere call
// Apply with the times from [Graph.Settling], or count them yourself. Apply
// once a tick, every tick: a pose that was skipped cannot be gone on from. A
// layer starts anew after it had no weight.
// Each layer needs its own Inertia. The results are the same bits on every
// processor.
type Inertia struct {
	// Joints and Morphs are all that is remembered, one for each joint and
	// morph of the rig. Copy them to take a snapshot. Empty starts anew.
	Joints []Trail
	Morphs []MorphTrail
}

// Trail is what an [Inertia] remembers of a joint.
type Trail struct {
	Last, Before Local // the latest pose given out and the one before, zero for none
	Offset, Rate Shift // the difference at the transition, and its change per tick
}

// Shift is the difference of one transform from another. Turn is the vector
// part of the rotation between them, the short way round.
type Shift struct {
	Position, Turn, Scale mgl32.Vec3
}

// MorphTrail is what an [Inertia] remembers of a morph weight. Last is NaN
// before the first weight.
type MorphTrail struct {
	Last, Before, Offset, Rate float32
}

// Validate checks what the Inertia remembers, such as a loaded snapshot.
func (in *Inertia) Validate(r *Rig) error {
	if n := len(in.Joints); n != 0 && n != len(r.Joints) {
		return fmt.Errorf("inertia remembers %d of %d joints", n, len(r.Joints))
	}
	if n := len(in.Morphs); n != 0 && n != len(r.Morphs) {
		return fmt.Errorf("inertia remembers %d of %d morphs", n, len(r.Morphs))
	}
	for i, t := range in.Joints {
		fresh := t.Last.Rotation == (mgl32.Quat{})
		if fresh && t != (Trail{}) || !fresh && (!t.Last.finite() || !t.Before.finite() || !t.Offset.finite() || length2(t.Offset.Turn) > 1.0001 || !t.Rate.finite()) {
			return fmt.Errorf("inertia remembers joint %d as %+v", i, t)
		}
	}
	for i, m := range in.Morphs {
		if fresh := m.Last != m.Last; fresh && (m.Before != 0 || m.Offset != 0 || m.Rate != 0) || !fresh && !finite(m.Last, m.Before, m.Offset, m.Rate) {
			return fmt.Errorf("inertia remembers morph %d as %+v", i, m)
		}
	}
	return nil
}

func (s Shift) finite() bool {
	return finiteVec(s.Position) && finiteVec(s.Turn) && finiteVec(s.Scale)
}

// Hold makes p the pose that the next transition starts from, as if it had
// been given out last, moving from before, which may be nil for a pose at
// rest. Use it for a pose from elsewhere, such as a ragdoll's in model space
// turned back into joint-local transforms, in the tick its transition fires.
func (in *Inertia) Hold(p, before Pose) {
	in.fit(len(p))
	for i := range p {
		t := &in.Joints[i]
		t.Last, t.Before = p[i], p[i]
		if before != nil {
			t.Before = before[i]
		}
	}
}

// Apply settles p, which holds the new animation. done counts the ticks since
// the transition fired, from 1 in that tick, and fade is its length. When done
// is 0 or reaches fade, p stays as it is. The mask picks the joints to settle,
// nil for all. Apply allocates only when the Inertia is empty.
func (in *Inertia) Apply(p Pose, done, fade uint16, mask Mask) {
	in.fit(len(p))
	for i := range p {
		if mask == nil || mask[i] > 0 {
			p[i] = in.Joints[i].settle(p[i], done, fade)
		}
	}
}

// ApplyMorphs settles morph weights as Apply does a pose.
func (in *Inertia) ApplyMorphs(weights []float32, done, fade uint16) {
	in.fitMorphs(len(weights))
	for i := range weights {
		weights[i] = in.Morphs[i].settle(weights[i], done, fade)
	}
}

func (in *Inertia) fit(joints int) {
	if len(in.Joints) != joints {
		in.Joints = make([]Trail, joints)
	}
}

func (in *Inertia) fitMorphs(morphs int) {
	if len(in.Morphs) != morphs {
		in.Morphs = make([]MorphTrail, morphs)
		in.forgetMorphs()
	}
}

// noMorph is the trail of a morph without a weight yet.
var noMorph = MorphTrail{Last: float32(math.NaN())}

func (in *Inertia) forgetMorphs() {
	for i := range in.Morphs {
		in.Morphs[i] = noMorph
	}
}

// settle gives out the pose of a joint and remembers it.
func (t *Trail) settle(pose Local, done, fade uint16) Local {
	if t.Last.Rotation == (mgl32.Quat{}) {
		t.Last, t.Before = pose, pose
	}
	out := pose
	switch {
	case done == 0 || done >= fade:
	case done == 1:
		out = onward(t.Before, t.Last)
		t.Offset, t.Rate = shiftOf(out, pose), Shift{}
	default:
		if done == 2 {
			// The new pose has moved for one tick now, so the change of
			// the difference is known: how the old pose would have gone on,
			// less how the new one goes.
			t.Rate = shiftOf(onward(t.Before, t.Last), pose).less(t.Offset)
		}
		out = t.Offset.ease(t.Rate, done-1, fade-1).onto(pose)
	}
	t.Before, t.Last = t.Last, out
	return out
}

func (m *MorphTrail) settle(w float32, done, fade uint16) float32 {
	if m.Last != m.Last {
		m.Last, m.Before = w, w
	}
	out := w
	switch {
	case done == 0 || done >= fade:
	case done == 1:
		out = m.Last + (m.Last - m.Before)
		m.Offset, m.Rate = out-w, 0
	default:
		if done == 2 {
			m.Rate = m.Last + (m.Last - m.Before) - w - m.Offset
		}
		e := easing(done-1, fade-1)
		out = w + e.at(m.Offset, m.Rate)
	}
	m.Before, m.Last = m.Last, out
	return out
}

// onward is where a transform goes in the tick after last, at the speed with
// which it came from before.
func onward(before, last Local) Local {
	out := Local{Position: last.Position.Add(last.Position.Sub(before.Position)), Scale: last.Scale.Add(last.Scale.Sub(before.Scale))}
	step := turnMul(unit(last.Rotation), unit(before.Rotation).Conjugate())
	out.Rotation = unit(turnMul(step, unit(last.Rotation)))
	return out
}

// shiftOf returns the shift that takes b to a.
func shiftOf(a, b Local) Shift {
	q := turnMul(unit(a.Rotation), unit(b.Rotation).Conjugate())
	if q.W < 0 {
		q.V = negative(q.V)
	}
	return Shift{Position: a.Position.Sub(b.Position), Turn: q.V, Scale: a.Scale.Sub(b.Scale)}
}

// less subtracts the turns on the side of s, so that a difference near half
// a turn does not flip.
func (s Shift) less(o Shift) Shift {
	if dot := float64(float64(turnW(s.Turn))*float64(turnW(o.Turn))) + dot3(s.Turn, o.Turn); dot < 0 {
		s.Turn = negative(s.Turn)
	}
	return Shift{s.Position.Sub(o.Position), s.Turn.Sub(o.Turn), s.Scale.Sub(o.Scale)}
}

func (s Shift) onto(l Local) Local {
	v := s.Turn
	w := float32(0)
	if n := length2(v); n >= 1 {
		r := math.Sqrt(n)
		v = mgl32.Vec3{float32(float64(v[0]) / r), float32(float64(v[1]) / r), float32(float64(v[2]) / r)}
	} else {
		w = float32(math.Sqrt(1 - n))
	}
	return Local{
		Position: l.Position.Add(s.Position),
		Scale:    l.Scale.Add(s.Scale),
		Rotation: unit(turnMul(mgl32.Quat{W: w, V: v}, l.Rotation)),
	}
}

// turnW is the scalar part of the short rotation with vector part v.
func turnW(v mgl32.Vec3) float32 { return float32(math.Sqrt(max(0, 1-length2(v)))) }

// ease is the difference t ticks into a settle of n.
func (s Shift) ease(rate Shift, t, n uint16) Shift {
	e := easing(t, n)
	var out Shift
	for i := range 3 {
		out.Position[i] = e.at(s.Position[i], rate.Position[i])
		out.Turn[i] = e.at(s.Turn[i], rate.Turn[i])
		out.Scale[i] = e.at(s.Scale[i], rate.Scale[i])
	}
	return out
}

// curve weighs a difference x and its change per tick v. With s the part of
// the settle done, x eases as (1-s)³ (x (1 + 3s + 6s²) + v t (1 + 3s)): from
// x at speed v to 0 with no speed or acceleration left.
type curve struct{ x, v float64 }

func easing(t, n uint16) curve {
	s := float64(t) / float64(n)
	u := 1 - s
	u3 := float64(float64(u*u) * u)
	x := 1 + float64(3*s) + float64(float64(6*s)*s)
	v := float64(float64(t) * float64(1+float64(3*s)))
	return curve{float64(u3 * x), float64(u3 * v)}
}

func (c curve) at(x, v float32) float32 {
	return float32(float64(c.x*float64(x)) + float64(c.v*float64(v)))
}

// turnMul multiplies rotations, rounding each product so that no processor
// fuses it into a sum.
func turnMul(a, b mgl32.Quat) mgl32.Quat {
	p := func(x, y float32) float64 { return float64(float64(x) * float64(y)) }
	aw, ax, ay, az := a.W, a.V[0], a.V[1], a.V[2]
	bw, bx, by, bz := b.W, b.V[0], b.V[1], b.V[2]
	return mgl32.Quat{
		W: float32(p(aw, bw) - p(ax, bx) - p(ay, by) - p(az, bz)),
		V: mgl32.Vec3{
			float32(p(aw, bx) + p(ax, bw) + p(ay, bz) - p(az, by)),
			float32(p(aw, by) - p(ax, bz) + p(ay, bw) + p(az, bx)),
			float32(p(aw, bz) + p(ax, by) - p(ay, bx) + p(az, bw)),
		},
	}
}

func negative(v mgl32.Vec3) mgl32.Vec3 { return mgl32.Vec3{-v[0], -v[1], -v[2]} }

func dot3(a, b mgl32.Vec3) float64 {
	return float64(float64(a[0])*float64(b[0])) + float64(float64(a[1])*float64(b[1])) + float64(float64(a[2])*float64(b[2]))
}
