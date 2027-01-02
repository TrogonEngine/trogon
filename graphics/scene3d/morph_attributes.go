package scene3d

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Deltas use the same target indices as geometry and animation weights.
// Preserve RGB versus RGBA for export. Missing alpha displaces by zero.
type attributeMorph struct {
	uv    [2][][2]float32
	color [][4]float32
	rgb   bool
}

func (d *glbReader) readAttributeMorph(p *gltf.Primitive, g *Geometry, k int, name string, a *gltf.Accessor) error {
	if _, ok := p.Attributes[name]; !ok {
		return fmt.Errorf("scene3d: %s morph requires a base attribute", name)
	}
	isColor := name == "COLOR_0"
	if isColor && a.Type != gltf.AccessorVec3 && a.Type != gltf.AccessorVec4 || !isColor && a.Type != gltf.AccessorVec2 {
		return fmt.Errorf("scene3d: invalid %s morph dimensions", name)
	}
	if a.ComponentType == gltf.ComponentFloat {
		if a.Normalized {
			return errors.New("scene3d: normalized float morph accessor")
		}
	} else if !a.Normalized {
		signed := a.ComponentType == gltf.ComponentByte || a.ComponentType == gltf.ComponentShort
		if isColor || !d.quantized || !signed {
			return fmt.Errorf("scene3d: invalid %s morph normalization", name)
		}
	}
	data, err := bake.QuantizedAttribute(&d.Document, a, a.Type.Components(), name)
	if err != nil {
		return err
	}
	if g.attributes == nil {
		g.attributes = make([]attributeMorph, len(p.Targets))
	}
	mt := &g.attributes[k]
	if isColor {
		mt.rgb = a.Type == gltf.AccessorVec3
		mt.color = data
		return nil
	}
	set := 0
	if name == "TEXCOORD_1" {
		set = 1
	}
	mt.uv[set] = make([][2]float32, len(data))
	for i, v := range data {
		mt.uv[set][i] = [2]float32{v[0], v[1]}
	}
	return nil
}

func (mt *attributeMorph) write(doc *gltf.Document, attrs gltf.PrimitiveAttributes) {
	for i, key := range []string{"TEXCOORD_0", "TEXCOORD_1"} {
		if mt.uv[i] != nil {
			attrs[key] = modeler.WriteAccessor(doc, gltf.TargetArrayBuffer, mt.uv[i])
		}
	}
	if mt.color == nil {
		return
	}
	if mt.rgb {
		rgb := make([][3]float32, len(mt.color))
		for i, c := range mt.color {
			copy(rgb[i][:], c[:3])
		}
		attrs["COLOR_0"] = modeler.WriteAccessor(doc, gltf.TargetArrayBuffer, rgb)
	} else {
		attrs["COLOR_0"] = modeler.WriteAccessor(doc, gltf.TargetArrayBuffer, mt.color)
	}
}

// Accumulate before clamping. A later target can undo an earlier overshoot.
func (g *Geometry) poseAttributes(out *Geometry, weights []float32) {
	var changedColor, changedUV bool
	for k, mt := range g.attributes {
		if k >= len(weights) {
			break
		}
		w := weights[k]
		if w == 0 || !finite(w) {
			continue
		}
		for i, delta := range mt.uv[0] {
			out.vertices[i*stride+6] += w * delta[0]
			out.vertices[i*stride+7] += w * delta[1]
		}
		if mt.uv[1] != nil && !changedUV {
			out.uv1 = slices.Clone(g.uv1)
			changedUV = true
		}
		for i, delta := range mt.uv[1] {
			out.uv1[i] = out.uv1[i].Add(Vec2(delta).Mul(w))
		}
		if mt.color != nil && !changedColor {
			out.colors = slices.Clone(g.colors)
			changedColor = true
		}
		for i, c := range mt.color {
			for j, v := range c {
				out.colors[i][j] += w * v
			}
		}
	}
	if changedColor {
		for i, c := range out.colors {
			for j, v := range c {
				out.colors[i][j] = max(0, min(1, v))
			}
		}
	}
}

// Cache only unskinned CPU poses. Joint palettes also depend on other
// nodes' world transforms, so a weights-only key would be incorrect.
type poseKey struct {
	geometry *Geometry
	weights  [gfx.MaxActiveMorphs]float32
	tail     string
}

func (s *Scene) cpuPose(o *Object) *Geometry {
	if o.skin != nil || o.Geometry.program != nil && o.Geometry.program.direct {
		return o.posed()
	}
	if s.poses == nil {
		s.poses = make(cache[poseKey, *Geometry])
	}
	var scratch vertexWeights
	weights := o.poseWeights(&scratch)
	key := poseKey{geometry: o.Geometry}
	for i, w := range weights[:min(len(weights), len(key.weights))] {
		if finite(w) {
			key.weights[i] = w
		}
	}
	if len(weights) > len(key.weights) {
		rest := weights[len(key.weights):]
		data := make([]byte, len(rest)*4)
		for i, w := range rest {
			if finite(w) && w != 0 {
				binary.LittleEndian.PutUint32(data[4*i:], math.Float32bits(w))
			}
		}
		key.tail = string(data)
	}
	result, _ := s.poses.get(key, func(poseKey) (*Geometry, error) { return o.posed(), nil })
	return result
}

// A normal map with generated tangents follows the displaced UV set,
// including the map transform. Authored tangents use their own deltas.
type tangentMapping struct {
	set       int
	transform *TextureTransform
}

// Attribute records use at most 17 floats per vertex and a small
// header. Leave room for alignment in the 128 MiB storage buffer budget.
func (g *Geometry) cpuTriangles() bool {
	return g.attributes != nil && (len(g.morphs)*(len(g.vertices)/stride) > ((128<<20)-4096)/(17*4) || g.rebuildTangents())
}

// A color change or displacement of the other UV set does not
// affect the generated basis.
func (g *Geometry) rebuildTangents() bool {
	if g.morphBasis == nil || g.attributes == nil {
		return false
	}
	for i, a := range g.attributes {
		mt := &g.morphs[i]
		if a.uv[g.morphBasis.set] != nil || mt.Position != nil || mt.Normal != nil {
			return true
		}
	}
	return false
}

func (m *tangentMapping) update(out *Geometry) {
	count := len(out.vertices) / stride
	pos, normals, coords := make([]Vec3, count), make([]Vec3, count), make([]Vec2, count)
	var rows [6]float32
	if m.transform != nil {
		rows = m.transform.rows()
	}
	for i := range count {
		v := out.vertices[i*stride:]
		pos[i], normals[i] = Vec3(v[:3]), Vec3(v[3:6])
		coords[i] = Vec2(v[6:8])
		if m.set == 1 {
			coords[i] = out.uv1[i]
		}
		if m.transform != nil {
			coords[i] = transformUV(rows, coords[i])
		}
	}
	tan, bitan := generateBasis(pos, normals, coords, out.indices, false)
	for i := range count {
		_, t, sign := orthogonalBasis(normals[i], tan[i], bitan[i])
		v := out.vertices[i*stride:]
		copy(v[8:11], t[:])
		v[11] = sign
	}
}
