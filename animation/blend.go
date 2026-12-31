package anim

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// Pose holds one joint-local transform per rig joint. Operations on two
// poses need buffers of the same rig. None of them allocate.
type Pose []Local

// NewPose returns a buffer holding the bind pose.
func (r *Rig) NewPose() Pose {
	p := make(Pose, len(r.Joints))
	r.BindPose(p)
	return p
}

func (r *Rig) BindPose(dst Pose) {
	for i := range r.Joints {
		dst[i] = r.Joints[i].Bind
	}
}

// SampleClip writes a clip's pose at a 16.16 tick, held at the last key.
func (r *Rig) SampleClip(dst Pose, clip uint16, tick uint64) {
	for i := range r.Joints {
		dst[i] = r.Tracks[clip][i].at(r.Joints[i].Bind, tick)
	}
}

// SampleClipAt samples local transforms and optional morph weights at a
// fractional key time. Use it for imported tracks whose adjacent keys can
// be closer together than one 16.16 clock increment. Time is expressed in
// the same units as Key.Tick. Values beyond the endpoints are held.
func (r *Rig) SampleClipAt(dst Pose, weights []float32, clip uint16, time float64) {
	for i, j := range r.Joints {
		dst[i] = r.Tracks[clip][i].valueAt(j.Bind, time)
	}
	for i := range weights {
		weights[i] = r.morphAt(clip, i, time)
	}
}

// SampleClock writes the same transforms that [Rig.Pose] evaluates.
func (r *Rig) SampleClock(dst Pose, c Clock) {
	for i := range r.Joints {
		dst[i] = r.local(c, i)
	}
}

// Matrices writes model-space matrices and an optional skin palette.
func (r *Rig) Matrices(p Pose, model, skin []mgl32.Mat4) {
	for i := range r.Joints {
		j := &r.Joints[i]
		m := p[i].Matrix()
		if j.Parent >= 0 {
			m = model[j.Parent].Mul4(m)
		}
		model[i] = m
		if skin != nil {
			skin[i] = m.Mul4(j.InverseBind)
		}
	}
}

// Mask scales a blend per joint with weights in [0, 1]. A nil mask covers the
// whole body.
type Mask []float32

// Branch masks a joint and everything below it.
func (r *Rig) Branch(joint int, weight float32) Mask {
	m := make(Mask, len(r.Joints))
	for i, j := range r.Joints {
		if i == joint || j.Parent >= 0 && i > joint && m[j.Parent] != 0 {
			m[i] = weight
		}
	}
	return m
}

func (m Mask) Validate(r *Rig) error {
	if m != nil && len(m) != len(r.Joints) {
		return fmt.Errorf("mask has %d weights for %d joints", len(m), len(r.Joints))
	}
	for i, w := range m {
		if !(w >= 0 && w <= 1) {
			return fmt.Errorf("mask weight %v of joint %d is outside [0, 1]", w, i)
		}
	}
	return nil
}

func (m Mask) at(i int, weight float32) float32 {
	weight = min(weight, 1)
	if m == nil {
		return weight
	}
	return weight * m[i]
}

// Blend moves p towards to. Weight 0 keeps p and weight 1 copies to, bit for
// bit. Rotations take the shortest arc.
func (p Pose) Blend(to Pose, weight float32, mask Mask) {
	for i := range p {
		p[i] = blend(p[i], to[i], mask.at(i, weight))
	}
}

// Average writes the mean of several poses. Weights need not sum to one.
// Negative and non-finite weights count as zero, and p stays as it is when
// nothing is left.
func (p Pose) Average(poses []Pose, weights []float32) {
	var total float64
	for _, w := range weights {
		total += share(w)
	}
	if total == 0 {
		return
	}
	for i := range p {
		var sum Local
		for k, w := range weights {
			if w := share(w); w > 0 {
				sum.accumulate(poses[k][i], float32(w/total))
			}
		}
		sum.Rotation = unit(sum.Rotation)
		p[i] = sum
	}
}

func share(w float32) float64 {
	if !(w > 0 && w <= math.MaxFloat32) {
		return 0
	}
	return float64(w)
}

// Difference writes src relative to a reference pose, for use with [Pose.Add].
// An axis the reference scales to zero keeps its base scale.
func (p Pose) Difference(src, reference Pose) {
	for i := range p {
		p[i] = difference(src[i], reference[i])
	}
}

// Add layers a difference over p.
func (p Pose) Add(diff Pose, weight float32, mask Mask) {
	for i := range p {
		p[i] = add(p[i], diff[i], mask.at(i, weight))
	}
}

func blend(a, b Local, w float32) Local {
	if !(w > 0) {
		return a
	}
	if w >= 1 {
		return b
	}
	return Local{lerp(a.Position, b.Position, w), lerp(a.Scale, b.Scale, w), mgl32.QuatSlerp(a.Rotation, b.Rotation, w)}
}

// accumulate adds one term of a weighted mean. Flipping each rotation to the
// side of the running sum keeps the sum away from zero.
func (l *Local) accumulate(b Local, w float32) {
	l.Position = l.Position.Add(b.Position.Mul(w))
	l.Scale = l.Scale.Add(b.Scale.Mul(w))
	q := unit(b.Rotation)
	if l.Rotation.Dot(q) < 0 {
		w = -w
	}
	l.Rotation = l.Rotation.Add(q.Scale(w))
}

func difference(src, ref Local) Local {
	d := Local{Position: src.Position.Sub(ref.Position), Rotation: unit(unit(ref.Rotation).Conjugate().Mul(unit(src.Rotation)))}
	for i, s := range ref.Scale {
		d.Scale[i] = 1
		if mgl32.Abs(s) > 1e-6 {
			d.Scale[i] = src.Scale[i] / s
		}
	}
	return d
}

func add(base, d Local, w float32) Local {
	if !(w > 0) {
		return base
	}
	w = min(w, 1)
	for i, s := range d.Scale {
		base.Scale[i] *= 1 + float32((s-1)*w)
	}
	return Local{
		Position: base.Position.Add(d.Position.Mul(w)),
		Scale:    base.Scale,
		Rotation: unit(base.Rotation.Mul(mgl32.QuatSlerp(mgl32.QuatIdent(), d.Rotation, w))),
	}
}

// unit always divides: mathgl skips lengths it finds close enough to one, and
// that error would grow along joint chains.
func unit(q mgl32.Quat) mgl32.Quat {
	n := math.Sqrt(float64(float64(q.W)*float64(q.W)) + length2(q.V))
	if !(n > 1e-20 && n <= math.MaxFloat64) {
		return mgl32.QuatIdent()
	}
	return mgl32.Quat{W: float32(float64(q.W) / n), V: mgl32.Vec3{float32(float64(q.V[0]) / n), float32(float64(q.V[1]) / n), float32(float64(q.V[2]) / n)}}
}

func length2(v mgl32.Vec3) float64 {
	x, y, z := float64(v[0]), float64(v[1]), float64(v[2])
	return float64(x*x) + float64(y*y) + float64(z*z)
}

func finite(v ...float32) bool {
	for _, f := range v {
		if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
			return false
		}
	}
	return true
}

func finiteVec(v mgl32.Vec3) bool { return finite(v[0], v[1], v[2]) }
