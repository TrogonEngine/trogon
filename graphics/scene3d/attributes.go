package scene3d

import (
	"errors"
	"fmt"
	"math"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
	"github.com/trogonengine/trogon/content/assets/bake"
)

// TextureTransform applies scale, then rotation in radians, then offset.
// A nil transform is the identity. Set Scale to Vec2{1, 1} for a pure
// rotation or translation. A zero scale deliberately collapses an axis.
type TextureTransform struct {
	Scale    Vec2    `json:"scale"`
	Offset   Vec2    `json:"offset"`
	Rotation float32 `json:"rotation,omitempty"`
}

func (t *TextureTransform) rows() [6]float32 {
	s, c := math.Sincos(float64(t.Rotation))
	return [6]float32{float32(c) * t.Scale[0], -float32(s) * t.Scale[1], t.Offset[0],
		float32(s) * t.Scale[0], float32(c) * t.Scale[1], t.Offset[1]}
}

func transformUV(r [6]float32, p Vec2) Vec2 {
	return Vec2{r[0]*p[0] + r[1]*p[1] + r[2], r[3]*p[0] + r[4]*p[1] + r[5]}
}

// A mirrored normal map changes the tangent basis while leaving the
// original coordinates available to every other texture on the material.
func (t *TextureTransform) tangentUVs(uv []Vec2) ([]Vec2, error) {
	if t == nil {
		return uv, nil
	}
	rows := t.rows()
	out := make([]Vec2, len(uv))
	for i, v := range uv {
		out[i] = transformUV(rows, v)
		if !finite(out[i][0]) || !finite(out[i][1]) {
			return nil, errors.New("invalid transformed tangent UV")
		}
	}
	return out, nil
}

const transformExtension = "KHR_texture_transform"

// SetUVSet selects the mesh coordinate set before the map transform.
func (m *Material) SetUVSet(slot, set int) error {
	if slot < 0 || slot >= MapCount || set < 0 || set > 1 {
		return errors.New("scene3d: expected a texture slot and TEXCOORD_0 or TEXCOORD_1")
	}
	m.secondary = (m.secondary &^ (1 << slot)) | (set << slot)
	return nil
}

// UVSet returns the mesh coordinate set selected for a texture slot.
func (m *Material) UVSet(slot int) int { return (m.secondary >> slot) & 1 }

func (m *Material) bindMapping(slot int, info *gltf.TextureInfo) error {
	set := info.TexCoord
	if ext := info.Extensions[transformExtension]; ext != nil {
		uv := struct {
			TextureTransform
			TexCoord int `json:"texCoord"`
		}{TextureTransform{Scale: Vec2{1, 1}}, set}
		if err := unpack(ext, &uv); err != nil {
			return err
		}
		set = uv.TexCoord
		m.Transforms[slot] = &uv.TextureTransform
	}
	return m.SetUVSet(slot, set)
}

func (d *glbReader) attributes(p *gltf.Primitive, m *Material, n int) (sets [2][]Vec2, colors [][4]float32, err error) {
	var required [2]bool
	for slot, img := range m.mapSlots() {
		if *img != nil {
			required[m.UVSet(slot)] = true
		}
	}
	for i, key := range []string{"TEXCOORD_0", "TEXCOORD_1"} {
		index, ok := p.Attributes[key]
		if !ok {
			if required[i] {
				return sets, nil, fmt.Errorf("missing %s", key)
			}
			continue
		}
		a, err := lookup(d.Accessors, index)
		if err != nil || a.Count != n {
			return sets, nil, fmt.Errorf("invalid %s", key)
		}
		if d.quantized && a.ComponentType != gltf.ComponentFloat {
			coords, e := bake.QuantizedAttribute(&d.Document, a, 2, key)
			if e != nil {
				return sets, nil, e
			}
			sets[i] = make([]Vec2, n)
			for j, v := range coords {
				sets[i][j] = Vec2{v[0], v[1]}
			}
			continue
		}
		src, err := modeler.ReadTextureCoord(&d.Document, a, nil)
		if err != nil {
			return sets, nil, err
		}
		sets[i] = make([]Vec2, n)
		for j, v := range src {
			if !finite(v[0]) || !finite(v[1]) {
				return sets, nil, errors.New("invalid UV")
			}
			sets[i][j] = v
		}
	}
	if index, ok := p.Attributes["COLOR_0"]; ok {
		a, err := lookup(d.Accessors, index)
		if err != nil || a.Count != n {
			return sets, nil, errors.New("invalid COLOR_0")
		}
		// Read float attributes directly. ReadColor64 converts through
		// normalized uint16, losing precision when the model is re-exported.
		if a.ComponentType == gltf.ComponentFloat {
			raw, err := modeler.ReadAccessor(&d.Document, a, nil)
			if err != nil {
				return sets, nil, err
			}
			switch data := raw.(type) {
			case [][4]float32:
				colors = data
			case [][3]float32:
				colors = make([][4]float32, n)
				for i, c := range data {
					colors[i] = [4]float32{c[0], c[1], c[2], 1}
				}
			default:
				return sets, nil, errors.New("invalid float COLOR_0")
			}
			for _, c := range colors {
				for _, v := range c {
					if !finite(v) {
						return sets, nil, errors.New("non-finite vertex color")
					}
				}
			}
			return sets, colors, nil
		}
		raw, err := modeler.ReadColor64(&d.Document, a, nil)
		if err != nil {
			return sets, nil, err
		}
		colors = make([][4]float32, n)
		for i, c := range raw {
			for j, v := range c {
				colors[i][j] = float32(v) / 65535
			}
		}
	}
	return sets, colors, nil
}

func (g *Geometry) interleaved() ([]float32, int) {
	if g.uv1 == nil && g.colors == nil {
		return g.vertices, stride
	}
	const extended = stride + 6
	data := make([]float32, len(g.vertices)/stride*extended)
	for i := range len(g.vertices) / stride {
		dst := data[i*extended:]
		copy(dst[:stride], g.vertices[i*stride:])
		if g.uv1 != nil {
			copy(dst[stride:], g.uv1[i][:])
		}
		if g.colors != nil {
			copy(dst[stride+2:], g.colors[i][:])
		} else {
			for k := range 4 {
				dst[stride+2+k] = 1
			}
		}
	}
	return data, extended
}

// Quantized base positions may be unsigned. Morph deltas are signed, and
// both forms of integer normal and tangent data must be signed normalized.
func (d *glbReader) vertexAttribute(a *gltf.Accessor, semantic string, morph bool) ([][3]float32, error) {
	if a.ComponentType == gltf.ComponentFloat {
		if a.Type != gltf.AccessorVec3 {
			return nil, fmt.Errorf("scene3d: expected VEC3 for %s", semantic)
		}
		// With no scratch buffer ReadAccessor owns the decoded array.
		// Keep it instead of copying each position and normal plane.
		data, err := modeler.ReadAccessor(&d.Document, a, nil)
		if err != nil {
			return nil, err
		}
		return data.([][3]float32), nil
	}
	signed := a.ComponentType == gltf.ComponentByte || a.ComponentType == gltf.ComponentShort
	if !d.quantized || (morph && !signed) || (semantic != "POSITION" && (!signed || !a.Normalized)) {
		return nil, fmt.Errorf("scene3d: invalid %s component type", semantic)
	}
	rows, err := bake.QuantizedAttribute(&d.Document, a, 3, semantic)
	if err != nil {
		return nil, err
	}
	v := make([][3]float32, len(rows))
	for i, r := range rows {
		copy(v[i][:], r[:3])
	}
	return v, nil
}

func (d *glbReader) readTangents(g *Geometry, index, n int) error {
	a, err := lookup(d.Accessors, index)
	if err != nil || a.Count != n {
		return errors.New("invalid TANGENT")
	}
	var tangents [][4]float32
	if a.ComponentType == gltf.ComponentFloat {
		tangents, err = modeler.ReadTangent(&d.Document, a, nil)
	} else if d.quantized && a.Normalized && (a.ComponentType == gltf.ComponentByte || a.ComponentType == gltf.ComponentShort) {
		tangents, err = bake.QuantizedAttribute(&d.Document, a, 4, "TANGENT")
	} else {
		return errors.New("invalid TANGENT component type")
	}
	if err != nil {
		return err
	}
	for i, v := range tangents {
		t := Vec3{v[0], v[1], v[2]}
		if !finite(t.LenSqr()) || t.LenSqr() < 1e-12 || (v[3] != 1 && v[3] != -1) {
			return errors.New("invalid TANGENT data")
		}
		basis := t.Normalize().Vec4(v[3])
		copy(g.vertices[i*stride+8:i*stride+12], basis[:])
	}
	g.authoredTangents = true
	return nil
}
