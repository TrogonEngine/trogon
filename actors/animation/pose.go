package anim

import (
	"fmt"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
)

type Joint struct {
	Parent      int // -1 for roots, parents precede children
	Bind        Local
	InverseBind mgl32.Mat4
}
type Local struct {
	Position, Scale mgl32.Vec3
	Rotation        mgl32.Quat
}

func Identity() Local { return Local{Scale: mgl32.Vec3{1, 1, 1}, Rotation: mgl32.QuatIdent()} }
func (l Local) Matrix() mgl32.Mat4 {
	m := l.Rotation.Mat4()
	for j := range 3 {
		for i := range 3 {
			m[4*j+i] *= l.Scale[j]
		}
		m[12+j] = l.Position[j]
	}
	return m
}

type Key[T any] struct {
	Step  bool
	Tick  float32
	Value T
}
type Track struct {
	Position, Scale []Key[mgl32.Vec3]
	Rotation        []Key[mgl32.Quat]
}
type Rig struct {
	Joints []Joint
	Clips  []Clip
	Tracks [][]Track // clip, then joint
	// Morphs and their tracks are optional. A clip without tracks has an
	// empty list, and one past the end of MorphTracks has none.
	Morphs      []Morph
	MorphTracks [][][]Key[float32] // clip, then morph
}

func validKeys[T any](keys []Key[T], end float32) bool {
	prev := float32(-1)
	for _, k := range keys {
		if !(k.Tick >= 0 && k.Tick <= end && k.Tick > prev) {
			return false
		}
		prev = k.Tick
	}
	return true
}
func (r *Rig) Validate() error {
	if len(r.Clips) == 0 || len(r.Clips) != len(r.Tracks) || len(r.Joints) == 0 {
		return fmt.Errorf("missing rig data")
	}
	for i, j := range r.Joints {
		if j.Parent < -1 || j.Parent >= i {
			return fmt.Errorf("invalid parent for joint %d", i)
		}
	}
	for i, c := range r.Clips {
		if err := c.Validate(); err != nil {
			return err
		}
		if len(r.Tracks[i]) != len(r.Joints) {
			return fmt.Errorf("clip %s has an incomplete pose", c.Name)
		}
		end := float32(c.Duration)
		for j, t := range r.Tracks[i] {
			if !validKeys(t.Position, end) || !validKeys(t.Scale, end) || !validKeys(t.Rotation, end) {
				return fmt.Errorf("invalid times in %s joint %d", c.Name, j)
			}
		}
	}
	return r.validateMorphs()
}

func sample[T any](keys []Key[T], t float64, base T, mix func(T, T, float32) T) T {
	if len(keys) == 0 {
		return base
	}
	if t <= float64(keys[0].Tick) {
		return keys[0].Value
	}
	if t >= float64(keys[len(keys)-1].Tick) {
		return keys[len(keys)-1].Value
	}
	lo, hi := 0, len(keys)-1
	for lo+1 < hi {
		mid := (lo + hi) / 2
		if float64(keys[mid].Tick) <= t {
			lo = mid
		} else {
			hi = mid
		}
	}
	a, b := keys[lo], keys[hi]
	if a.Step {
		return a.Value
	}
	start, end := float64(a.Tick), float64(b.Tick)
	return mix(a.Value, b.Value, float32((t-start)/(end-start)))
}
func lerp(a, b mgl32.Vec3, t float32) mgl32.Vec3 { return a.Add(b.Sub(a).Mul(t)) }
func (t *Track) at(base Local, tick uint64) Local {
	// Keep all 16 fractional bits until we know which keys bracket the time.
	return t.valueAt(base, float64(tick)/float64(One))
}

func (t *Track) valueAt(base Local, f float64) Local {
	return Local{sample(t.Position, f, base.Position, lerp), sample(t.Scale, f, base.Scale, lerp), sample(t.Rotation, f, base.Rotation, mgl32.QuatSlerp)}
}
func (r *Rig) local(c Clock, i int) Local {
	bind := r.Joints[i].Bind
	if !c.Started {
		return bind
	}
	b := r.Tracks[c.Current][i].at(bind, c.Time)
	fade := r.Clips[c.Current].Fade
	if c.Blended >= fade {
		return b
	}
	a := r.Tracks[c.Previous][i].at(bind, c.From)
	f := float32(c.Blended) / float32(fade)
	return Local{lerp(a.Position, b.Position, f), lerp(a.Scale, b.Scale, f), mgl32.QuatSlerp(a.Rotation, b.Rotation, f)}
}

// Socket evaluates just one ancestor chain without sampling siblings.
func (r *Rig) Socket(c Clock, joint int) mgl32.Mat4 {
	m := r.local(c, joint).Matrix()
	for i := r.Joints[joint].Parent; i >= 0; i = r.Joints[i].Parent {
		m = r.local(c, i).Matrix().Mul4(m)
	}
	return m
}

// Pose writes model-space matrices into model and, if requested, each
// matrix times the joint's inverse bind into skin. Provide one entry per
// joint in separate slices, or pass nil for skin.
func (r *Rig) Pose(c Clock, model, skin []mgl32.Mat4) {
	for i, j := range r.Joints {
		m := r.local(c, i).Matrix()
		if j.Parent >= 0 {
			m = model[j.Parent].Mul4(m)
		}
		model[i] = m
		if skin != nil {
			skin[i] = m.Mul4(j.InverseBind)
		}
	}
}

type Instance struct {
	Rig         *Rig
	Clock       Clock
	Model, Skin []mgl32.Mat4
	Morphs      []float32 // optional, see [Rig.NewMorphs]
	Visible     bool
}

// Batch reuses the dispatch closure and scratch space. The caller owns the
// instance slice and each instance has disjoint output buffers.
type Batch struct {
	items []Instance
	run   func(int, int, int)
}

func (b *Batch) Sample(pool *core.Pool, items []Instance) int {
	if b.run == nil {
		b.run = func(_, lo, hi int) {
			for i := lo; i < hi; i++ {
				v := &b.items[i]
				if v.Visible {
					v.Rig.Pose(v.Clock, v.Model, v.Skin)
					v.Rig.SampleMorphs(v.Morphs, v.Clock)
				}
			}
		}
	}
	b.items = items
	pool.For(len(items), 4, b.run)
	b.items = nil
	count := 0
	for i := range items {
		if items[i].Visible {
			count++
		}
	}
	return count
}
