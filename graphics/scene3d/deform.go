package scene3d

import (
	"errors"
	"fmt"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

type skin struct {
	mesh    *Object
	joints  []*Object
	inverse []Mat4
	dual    *dualBinding
}

func (s *skin) fill(dst []Mat4) {
	if s.dual != nil {
		copy(dst, s.dual.palette)
		return
	}
	inv := s.mesh.world().Inv()
	for j, node := range s.joints {
		dst[j] = inv.Mul4(node.world()).Mul4(s.inverse[j])
	}
}

// The shader limit applies to simultaneous weights. A long vertex
// animation normally has only two adjacent samples active at a time.
const maxStoredMorphs = 512

func morphDefaults(n *gltf.Node, mesh *gltf.Mesh, count int) ([]float32, error) {
	if count > maxStoredMorphs || len(mesh.Weights) > 0 && len(mesh.Weights) != count || len(n.Weights) > 0 && len(n.Weights) != count {
		return nil, errors.New("scene3d: invalid or excessive morph target count")
	}
	if count == 0 {
		return nil, nil
	}
	weights := make([]float32, count)
	src := mesh.Weights
	if len(n.Weights) > 0 {
		src = n.Weights
	}
	for j, w := range src {
		weights[j] = float32(w)
		if !finite(weights[j]) {
			return nil, errors.New("scene3d: invalid morph weight")
		}
	}
	return weights, nil
}

func (d *glbReader) deformAttributes(g *Geometry, p *gltf.Primitive, n int) error {
	ji, jok := p.Attributes["JOINTS_0"]
	wi, wok := p.Attributes["WEIGHTS_0"]
	if _, extra := p.Attributes["JOINTS_1"]; extra || jok != wok {
		return errors.New("expected one matching joint and weight set")
	}
	if jok {
		ja, e1 := lookup(d.Accessors, ji)
		wa, e2 := lookup(d.Accessors, wi)
		if e1 != nil || e2 != nil || ja.Count != n || wa.Count != n {
			return errors.New("invalid skin attributes")
		}
		j, err := modeler.ReadJoints(&d.Document, ja, nil)
		if err != nil {
			return err
		}
		w, err := modeler.ReadWeights(&d.Document, wa, nil)
		if err != nil {
			return err
		}
		g.influences = make([]gfx.Influence, n)
		for k, v := range w {
			sum := float32(0)
			for _, x := range v {
				if x < 0 {
					return errors.New("negative skin weight")
				}
				sum += x
			}
			if sum <= 0 || !finite(sum) {
				return errors.New("invalid skin weight")
			}
			for i := range v {
				v[i] /= sum
			}
			g.influences[k] = gfx.Influence{Joints: j[k], Weights: v}
		}
	}
	// The glTF reader expands sparse accessors to dense arrays. Every
	// target of this primitive can share the same immutable vertex IDs.
	var vertices []uint32
	for target, attrs := range p.Targets {
		if len(attrs) == 0 || n > 2_000_000-d.deltas {
			return errors.New("empty or excessive morph data")
		}
		d.deltas += n
		if target == 0 {
			vertices = make([]uint32, n)
			for i := range vertices {
				vertices[i] = uint32(i)
			}
		}
		mt := gfx.MorphTarget{Vertices: vertices}
		for semantic, index := range attrs {
			a, err := lookup(d.Accessors, index)
			if err != nil || a.Count != n {
				return errors.New("invalid morph accessor")
			}
			switch semantic {
			case "COLOR_0", "TEXCOORD_0", "TEXCOORD_1":
				if err := d.readAttributeMorph(p, g, target, semantic, a); err != nil {
					return err
				}
				continue
			}
			v, err := d.vertexAttribute(a, semantic, true)
			if err != nil {
				return err
			}
			for _, x := range v {
				for _, y := range x {
					if !finite(y) {
						return errors.New("invalid morph delta")
					}
				}
			}
			switch semantic {
			case "POSITION":
				mt.Position = v
			case "NORMAL":
				mt.Normal = v
			case "TANGENT":
				mt.Tangent = v
			default:
				return fmt.Errorf("unsupported morph attribute %s", semantic)
			}
		}
		g.morphs = append(g.morphs, mt)
	}
	return nil
}

func (d *glbReader) bindSkins() error {
	for _, i := range d.order {
		n := d.Nodes[i]
		if n.Skin == nil {
			continue
		}
		src, err := lookup(d.Skins, *n.Skin)
		if err != nil || n.Mesh == nil || n.Extensions[instances] != nil || len(src.Joints) == 0 || len(src.Joints) > gfx.MaxPaletteJoints {
			return errors.New("invalid skin or joint count")
		}
		sk := &skin{mesh: d.nodes[i], inverse: make([]Mat4, len(src.Joints))}
		for k, index := range src.Joints {
			j := d.nodes[index]
			if j == nil || slices.Contains(sk.joints, j) {
				return errors.New("missing or duplicate joint")
			}
			sk.joints = append(sk.joints, j)
			sk.inverse[k] = mgl32.Ident4()
		}
		if src.InverseBindMatrices != nil {
			a, e := lookup(d.Accessors, *src.InverseBindMatrices)
			if e != nil || a.Count != len(sk.joints) {
				return errors.New("invalid inverse bind matrix count")
			}
			mats, e := modeler.ReadInverseBindMatrices(&d.Document, a, nil)
			if e != nil {
				return e
			}
			// modeler returns rows. Mat4 stores columns.
			for j, m := range mats {
				for row, v := range m {
					for col, f := range v {
						if !finite(f) {
							return errors.New("invalid inverse bind matrix")
						}
						sk.inverse[j][col*4+row] = f
					}
				}
			}
		}
		for _, part := range sk.mesh.children {
			if part.Geometry == nil {
				continue
			}
			if len(part.Geometry.influences) == 0 {
				return errors.New("missing JOINTS_0 or WEIGHTS_0")
			}
			for _, v := range part.Geometry.influences {
				for _, idx := range v.Joints {
					if int(idx) >= len(sk.joints) {
						return errors.New("joint index out of range")
					}
				}
			}
			part.skin = sk
		}
	}
	return nil
}

func (o *Object) deformable() bool {
	return o.Geometry.program != nil || o.skin != nil || o.Geometry.subdivision != nil || len(o.Geometry.morphs) > 0
}

// posed is the CPU counterpart of the native vertex shader. Picking, export
// and WebGL see the same pose, without modifying the shared rest geometry.
func (o *Object) posed() *Geometry {
	return o.poseInto(nil)
}

// The caller may recycle vertex storage from a discarded pose. Live
// geometries and the source mesh must never alias this scratch slice.
func (o *Object) poseInto(vertices []float32) *Geometry {
	g := o.Geometry
	if !o.deformable() {
		return g
	}
	out := &Geometry{posedMesh: true, primitive: g.primitive, vertices: append(vertices[:0], g.vertices...), indices: g.indices, colors: g.colors, uv1: g.uv1, authoredTangents: g.authoredTangents}
	var scratch vertexWeights
	weights := o.poseWeights(&scratch)
	g.poseAttributes(out, weights)
	if g.subdivision != nil {
		g.subdivision.apply(o, out)
		return out
	}
	for k, mt := range g.morphs {
		if k >= len(weights) {
			break
		}
		w := weights[k]
		if w == 0 || !finite(w) {
			continue
		}
		for c, arr := range [][][3]float32{mt.Position, mt.Normal, mt.Tangent} {
			offset := [3]int{0, 3, 8}[c]
			for i, v := range arr {
				dst := out.vertices[int(mt.Vertices[i])*stride+offset:]
				for j, x := range v {
					dst[j] += w * x
				}
			}
		}
	}
	if g.rebuildTangents() {
		g.morphBasis.update(out)
	}
	if p := g.program; p != nil && p.direct {
		state, _ := o.ShaderState()
		p.displace(out, &state)
	}
	if o.skin != nil && o.skin.dual != nil {
		o.skin.poseDual(out, g)
		return out
	}
	var palette [gfx.MaxPaletteJoints]Mat4
	if o.skin != nil {
		o.skin.fill(palette[:])
	}
	for i := 0; i < len(out.vertices); i += stride {
		v := out.vertices[i:]
		n, t := Vec3(v[3:6]), Vec3(v[8:11])
		if o.skin != nil && i/stride < len(g.influences) {
			f := g.influences[i/stride]
			var m Mat4
			for j, w := range f.Weights {
				if w != 0 {
					m = m.Add(palette[f.Joints[j]].Mul(w))
				}
			}
			pos := m.Mul4x1(Vec3(v[:3]).Vec4(1))
			copy(v[:3], pos[:3])
			n, t = m.Mul4x1(n.Vec4(0)).Vec3(), m.Mul4x1(t.Vec4(0)).Vec3()
		}
		n, t = unit(n, Vec3{0, 1, 0}), unit(t, Vec3{1, 0, 0})
		copy(v[3:6], n[:])
		copy(v[8:11], t[:])
	}
	return out
}
