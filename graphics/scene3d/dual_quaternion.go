package scene3d

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// USD factors the joint delta in skeleton space. Neither geometry bind
// nor the scene's unit, axis or parent transforms belong in that delta.
type dualBinding struct {
	root    *Object
	bind    Mat4
	layout  *dualLayout
	palette []Mat4 // render thread, refreshed before the first draw of this leaf
}

type dualJoint struct {
	real, dual, direction mgl32.Quat
	stretch, normal       mgl32.Mat3
}

// Polar decomposition by scaled Newton iteration. For a reflection all
// three signs go into the stretch, keeping the rotation proper.
func factorJoint(m Mat4) dualJoint {
	a := m.Mat3()
	det := a.Det()
	if !finite(det) || math.Abs(float64(det)) < 1e-12 {
		return dualJoint{stretch: mgl32.Ident3(), normal: mgl32.Ident3()}
	}
	r := a
	if det < 0 {
		r = r.Mul(-1)
	}
	for range 16 {
		inv := r.Inv().Transpose()
		var x, y float64
		for i, v := range r {
			x += float64(v) * float64(v)
			y += float64(inv[i]) * float64(inv[i])
		}
		k := float32(math.Sqrt(math.Sqrt(y / x)))
		if !(k > 0) || !finite(k) {
			return dualJoint{stretch: mgl32.Ident3(), normal: mgl32.Ident3()}
		}
		next := r.Mul(.5 * k).Add(inv.Mul(.5 / k))
		delta := next.Sub(r)
		r = next
		if delta.Col(0).LenSqr()+delta.Col(1).LenSqr()+delta.Col(2).LenSqr() < 1e-13 {
			break
		}
	}
	q := mgl32.Mat4ToQuat(r.Mat4()).Normalize()
	stretch := r.Transpose().Mul3(a)
	result := dualJoint{
		real: q, dual: mgl32.Quat{V: m.Col(3).Vec3()}.Mul(q).Scale(.5),
		stretch: stretch, direction: q, normal: stretch.Inv().Transpose(),
	}
	// OpenUSD orthogonalizes the inverse-transposed axes separately
	// for normals. With shear this is a different rotation from the
	// polar factor used for positions.
	if math.Abs(float64(stretch[1]))+math.Abs(float64(stretch[2]))+math.Abs(float64(stretch[5])) > 1e-6 {
		normals := a.Inv().Transpose()
		rotation := normalRotation(normals)
		result.direction = mgl32.Mat4ToQuat(rotation.Mat4()).Normalize()
		result.normal = rotation.Transpose().Mul3(normals)
	}
	return result
}

func normalRotation(m mgl32.Mat3) mgl32.Mat3 {
	if m.Det() < 0 {
		m = m.Mul(-1)
	}
	x, y, z := m.Cols()
	axes := [3]Vec3{x.Normalize(), y.Normalize(), z.Normalize()}
	for range 20 {
		var next [3]Vec3
		var change float32
		for i, v := range axes {
			projected := v
			for j, axis := range axes {
				if i != j {
					projected = projected.Sub(axis.Mul(projected.Dot(axis)))
				}
			}
			next[i] = v.Add(projected).Normalize()
			change += next[i].Sub(v).LenSqr()
		}
		axes = next
		if change < 1e-13 {
			break
		}
	}
	return mgl32.Mat3FromCols(axes[0], axes[1], axes[2])
}

type dualPose struct {
	joints                    [gfx.MaxPaletteJoints]dualJoint
	before, after             Mat4
	beforeNormal, afterNormal mgl32.Mat3
}

// Cancel shared ancestors before inversion. A map-scale parent often has
// a large world offset or centimeter units. Neither should affect a pose.
func skeletonToMesh(root, mesh *Object) Mat4 {
	depth := func(o *Object) int {
		n := 0
		for ; o != nil; o = o.parent {
			n++
		}
		return n
	}
	a, b := mgl32.Ident4(), mgl32.Ident4()
	for i, j := depth(root), depth(mesh); root != mesh; {
		takeRoot, takeMesh := i >= j, j >= i
		if takeRoot {
			a = root.local().Mul4(a)
			root = root.parent
			i--
		}
		if takeMesh {
			b = mesh.local().Mul4(b)
			mesh = mesh.parent
			j--
		}
	}
	return b.Inv().Mul4(a)
}

func (s *skin) dualPose(p *dualPose) {
	root := s.dual.root
	p.before = s.dual.bind
	p.after = skeletonToMesh(root, s.mesh)
	p.beforeNormal = p.before.Mat3().Inv().Transpose()
	p.afterNormal = p.after.Mat3().Inv().Transpose()
	for j, node := range s.joints {
		local := node.local()
		for parent := node.parent; parent != nil && parent != root; parent = parent.parent {
			local = parent.local().Mul4(local)
		}
		p.joints[j] = factorJoint(local.Mul4(s.inverse[j]))
	}
}

// Blend stretch linearly and align both quaternion halves to the
// strongest influence before averaging. The component parallel to real
// in dual*conjugate(real) contributes only to its discarded scalar part.
func (p *dualPose) blend(f gfx.Influence) (Mat4, mgl32.Mat3) {
	strongest := 0
	for i, w := range f.Weights {
		if w > f.Weights[strongest] {
			strongest = i
		}
	}
	ref := &p.joints[f.Joints[strongest]]
	var q, d, direction mgl32.Quat
	var scale, normal mgl32.Mat3
	for i, w := range f.Weights {
		if w == 0 {
			continue
		}
		j := &p.joints[f.Joints[i]]
		scale = scale.Add(j.stretch.Mul(w))
		normal = normal.Add(j.normal.Mul(w))
		nw := w
		if ref.direction.Dot(j.direction) < 0 {
			nw = -nw
		}
		direction = direction.Add(j.direction.Scale(nw))
		if ref.real.Dot(j.real) < 0 {
			w = -w
		}
		q = q.Add(j.real.Scale(w))
		d = d.Add(j.dual.Scale(w))
	}
	length := q.Dot(q)
	rigid := mgl32.Ident4()
	if length > 1e-16 {
		t := d.Mul(q.Conjugate()).V.Mul(2 / length)
		rigid = q.Normalize().Mat4()
		rigid[12], rigid[13], rigid[14] = t[0], t[1], t[2]
	}
	m := p.after.Mul4(rigid).Mul4(scale.Mat4()).Mul4(p.before)
	rotation := mgl32.Ident3()
	if direction.Dot(direction) > 1e-16 {
		rotation = direction.Normalize().Mat4().Mat3()
	}
	n := p.afterNormal.Mul3(rotation).Mul3(normal).Mul3(p.beforeNormal)
	return m, n
}

// Vertices with identical weights have exactly the same affine map,
// even with morphs. Give each distinct blend a single palette slot.
// Culling, motion, shadows, paired line ends and both graphics backends
// can then use their normal immutable vertex streams.
type dualLayout struct {
	mesh   *Geometry
	blends []gfx.Influence
}

func dualUpload(g *Geometry) *dualLayout {
	groups := make(map[gfx.Influence]uint16)
	layout := &dualLayout{}
	for _, f := range g.influences {
		if _, ok := groups[f]; ok {
			continue
		}
		if len(groups) == gfx.MaxPaletteJoints {
			return &dualLayout{}
		}
		groups[f] = uint16(len(groups))
		layout.blends = append(layout.blends, f)
	}
	remap := make([]gfx.Influence, len(g.influences))
	for i, f := range g.influences {
		remap[i].Joints[0] = groups[f]
		remap[i].Weights[0] = 1
	}
	layout.mesh = &Geometry{primitive: g.primitive, vertices: g.vertices, indices: g.indices, uv1: g.uv1, colors: g.colors,
		authoredTangents: g.authoredTangents, morphs: g.morphs, attributes: g.attributes, morphBasis: g.morphBasis, influences: remap}
	return layout
}

func (s *skin) size() int {
	if s.dual != nil {
		return len(s.dual.layout.blends)
	}
	return len(s.joints)
}

func (s *skin) prepareDual() *Geometry {
	d := s.dual
	if d.layout.mesh == nil {
		return nil
	}
	if d.palette == nil {
		d.palette = make([]Mat4, len(d.layout.blends))
	}
	var pose dualPose
	s.dualPose(&pose)
	for i, f := range d.layout.blends {
		m, n := pose.blend(f)
		// Our shaders use the same matrix for positions and directions.
		// A distinct normal transform needs the exact CPU path.
		if d.layout.mesh.primitive == TriangleList && !parallelBasis(m.Mat3(), n) {
			return nil
		}
		d.palette[i] = m
	}
	return d.layout.mesh
}

// Picking, software fallback and export evaluate the current joint state
// independently of the last draw. Reuse equal blends across UV seams.
func (s *skin) poseDual(out, src *Geometry) {
	var p dualPose
	s.dualPose(&p)
	layout := s.dual.layout
	var matrices [gfx.MaxPaletteJoints]Mat4
	var normals [gfx.MaxPaletteJoints]mgl32.Mat3
	for i, f := range layout.blends {
		matrices[i], normals[i] = p.blend(f)
	}
	for i, f := range src.influences {
		var m Mat4
		var normal mgl32.Mat3
		if layout.mesh != nil {
			j := layout.mesh.influences[i].Joints[0]
			m, normal = matrices[j], normals[j]
		} else {
			m, normal = p.blend(f)
		}
		v := out.vertices[i*stride:]
		position := m.Mul4x1(Vec3(v[:3]).Vec4(1))
		n := unit(normal.Mul3x1(Vec3(v[3:6])), Vec3{0, 1, 0})
		t := unit(m.Mat3().Mul3x1(Vec3(v[8:11])), Vec3{1, 0, 0})
		copy(v[:3], position[:3])
		copy(v[3:6], n[:])
		copy(v[8:11], t[:])
	}
}

func parallelBasis(a, b mgl32.Mat3) bool {
	aa, ab, bb := float32(0), float32(0), float32(0)
	for i, v := range a {
		aa += v * v
		ab += v * b[i]
		bb += b[i] * b[i]
	}
	if ab <= 0 {
		return false
	}
	delta := a.Sub(b.Mul(ab / bb))
	return delta.Col(0).LenSqr()+delta.Col(1).LenSqr()+delta.Col(2).LenSqr() <= aa*1e-10
}
