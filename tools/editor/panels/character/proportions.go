package character

import (
	"fmt"
	"math"

	"github.com/go-gl/mathgl/mgl32"
)

// A base-pose correction is shared by all parts. Require one unambiguous
// parent-space axis before interpreting it as a change in bone length.
func (a *Assembly) boneAxis(name string) (mgl32.Vec3, bool) {
	var axis mgl32.Vec3
	if a == nil {
		return axis, false
	}
	for _, s := range a.Skeletons {
		i, ok := s.index[name]
		if !ok {
			continue
		}
		if i < 0 || s.Nodes[i].Parent < 0 {
			return axis, false
		}
		v := s.Nodes[i].Bind.Col(3).Vec3()
		if l2 := v.Dot(v); !(l2 > 1e-12 && l2 <= math.MaxFloat32) {
			return axis, false
		}
		if axis != (mgl32.Vec3{}) && axis != v {
			return axis, false
		}
		axis = v
	}
	return axis, axis != (mgl32.Vec3{})
}

// BoneLength returns the signed length along the joint's rest axis, as
// a percentage of the rest length. Perpendicular offsets do not affect it.
func (a *Assembly) BoneLength(name string) (float64, bool) {
	v, ok := a.boneAxis(name)
	if !ok {
		return 0, false
	}
	return 100 * (1 + axialOffset(v, a.Offsets[name])), true
}

func axialOffset(axis mgl32.Vec3, o JointOffset) float64 {
	var dot, length2 float64
	for i, component := range axis {
		v := float64(component)
		dot += v * float64(o.Translation[i])
		length2 += v * v
	}
	return dot / length2
}

// SetBoneLength adjusts the selected joint and its descendants without
// rotating the joint, scaling its skin or moving it sideways.
func (e *Editor) SetBoneLength(name string, percent float64) error {
	v, ok := e.asm.boneAxis(name)
	if !ok || !(percent > 0) || math.IsInf(percent, 1) {
		return fmt.Errorf("cannot set bone length for %q", name)
	}
	o := e.preset.Offsets[name]
	change := (percent-100)/100 - axialOffset(v, o)
	for i, component := range v {
		// Round before adding so a fused multiply-add cannot leave a
		// residual translation when the length is reset to 100%.
		delta := float64(float64(component) * change)
		o.Translation[i] = float32(float64(o.Translation[i]) + delta)
	}
	return e.SetJointOffset(name, o)
}
