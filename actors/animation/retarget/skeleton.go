// Package retarget plays the clips of one humanoid rig on another that has
// different proportions, bind pose, joint axes or joint count.
//
// Rotations transfer relative to the bind pose in model space, hips motion is
// scaled by leg length, and every other target joint keeps its bind offset and
// scale, so bone lengths never change. Scale and non-hips translation in the
// source are dropped. The target's model space is the engine's, with +Y up. The
// source may use other axes and units.
package retarget

import (
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Skeleton is a rig's bind pose with joint names. Parents precede children.
type Skeleton struct {
	Names  []string // one per joint, may be empty
	Joints []anim.Joint
}

// SkeletonOf returns the node hierarchy of m in the joint order of
// [anim.FromModel]. Unlike it, m needs no clips. A negative binding leaves
// identity inverse binds. Nodes that carry a mesh and skin nothing lose their
// name, since a mesh called "Head" is not a bone.
func SkeletonOf(m *assets.Model, binding int) (Skeleton, error) {
	if err := m.Validate(); err != nil {
		return Skeleton{}, err
	}
	if binding >= len(m.Bindings) {
		return Skeleton{}, fmt.Errorf("missing skin binding %d", binding)
	}
	var s Skeleton
	for _, n := range m.Nodes {
		name := n.Name
		if !n.Mesh.IsZero() {
			name = ""
		}
		q := n.Rotation
		s.Names = append(s.Names, name)
		s.Joints = append(s.Joints, anim.Joint{Parent: int(n.Parent), InverseBind: mgl32.Ident4(), Bind: anim.Local{
			Position: n.Translation, Scale: n.Scale, Rotation: mgl32.Quat{V: mgl32.Vec3{q[0], q[1], q[2]}, W: q[3]},
		}})
	}
	if binding >= 0 {
		b := m.Bindings[binding]
		for i, node := range b.Joints {
			s.Names[node] = m.Nodes[node].Name
			s.Joints[node].InverseBind = b.InverseBind[i]
		}
	}
	return s, s.Validate()
}

// Validate checks joint order and that every bind transform is finite with a
// unit rotation.
func (s Skeleton) Validate() error {
	if len(s.Joints) == 0 || len(s.Names) != len(s.Joints) {
		return fmt.Errorf("skeleton has %d joints and %d names", len(s.Joints), len(s.Names))
	}
	for i, j := range s.Joints {
		if j.Parent < -1 || j.Parent >= i {
			return fmt.Errorf("joint %s has parent %d", s.label(i), j.Parent)
		}
		b := j.Bind
		if !finite(b.Position[:]...) || !finite(b.Scale[:]...) || !finite(j.InverseBind[:]...) {
			return fmt.Errorf("joint %s has a bind transform that is not finite", s.label(i))
		}
		if l := b.Rotation.Len(); !(math.Abs(float64(l)-1) < 1e-3) {
			return fmt.Errorf("joint %s has a bind rotation of length %g", s.label(i), l)
		}
	}
	return nil
}

// Find returns the only joint called name.
func (s Skeleton) Find(name string) (int, error) {
	i := slices.Index(s.Names, name)
	if i < 0 {
		return -1, fmt.Errorf("no joint %q", name)
	}
	if k := slices.Index(s.Names[i+1:], name); k >= 0 {
		return -1, fmt.Errorf("joints %d and %d are both named %q", i, i+1+k, name)
	}
	return i, nil
}

func (s Skeleton) label(i int) string {
	if i < 0 || i >= len(s.Names) || s.Names[i] == "" {
		return fmt.Sprintf("#%d", i)
	}
	return fmt.Sprintf("%q (#%d)", s.Names[i], i)
}

// above reports whether a is a strict ancestor of b.
func (s Skeleton) above(a, b int) bool {
	for b = s.Joints[b].Parent; b > a; b = s.Joints[b].Parent {
	}
	return a >= 0 && a == b
}

// bind returns the model-space bind matrices.
func (s Skeleton) bind() []mgl32.Mat4 {
	out := make([]mgl32.Mat4, len(s.Joints))
	for i, j := range s.Joints {
		j.Bind.Rotation = j.Bind.Rotation.Normalize()
		out[i] = j.Bind.Matrix()
		if j.Parent >= 0 {
			out[i] = out[j.Parent].Mul4(out[i])
		}
	}
	return out
}
