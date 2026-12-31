package scene3d

import (
	"errors"
	"fmt"
	"math"

	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

type mapping struct {
	TexCoord      int
	Scale, Offset Vec2
	Rotation      float32
}

const transformExtension = "KHR_texture_transform"

// Select at most two unique mappings. Bake the normal texture into the first
// channel so that generated tangents match its actual UVs.
func (m *Material) bindMapping(slot int, info *gltf.TextureInfo) error {
	uv := mapping{TexCoord: info.TexCoord, Scale: Vec2{1, 1}}
	if ext := info.Extensions[transformExtension]; ext != nil {
		if err := unpack(ext, &uv); err != nil {
			return err
		}
	}
	if uv.TexCoord < 0 || uv.TexCoord > 1 {
		return errors.New("scene3d: expected TEXCOORD_0 or TEXCOORD_1")
	}
	for i, u := range m.mappings {
		if u == uv {
			if i == 1 {
				m.secondary |= 1 << slot
			}
			return nil
		}
	}
	if len(m.mappings) >= 2 {
		return errors.New("scene3d: more than two distinct texture mappings")
	}
	if len(m.mappings) == 1 {
		m.secondary |= 1 << slot
	}
	m.mappings = append(m.mappings, uv)
	return nil
}

func (d *glbReader) attributes(p *gltf.Primitive, m *Material, n int) (sets [2][]Vec2, colors [][4]float32, err error) {
	bindings := m.mappings
	if len(bindings) == 0 {
		for set, key := range []string{"TEXCOORD_0", "TEXCOORD_1"} {
			if _, ok := p.Attributes[key]; ok {
				bindings = append(bindings, mapping{TexCoord: set, Scale: Vec2{1, 1}})
			}
		}
	}
	for i, uv := range bindings {
		key := fmt.Sprintf("TEXCOORD_%d", uv.TexCoord)
		index, ok := p.Attributes[key]
		if !ok {
			return sets, nil, fmt.Errorf("missing %s", key)
		}
		a, err := lookup(d.Accessors, index)
		if err != nil || a.Count != n {
			return sets, nil, fmt.Errorf("invalid %s", key)
		}
		src, err := modeler.ReadTextureCoord(&d.Document, a, nil)
		if err != nil {
			return sets, nil, err
		}
		sets[i] = make([]Vec2, n)
		sn, cs := math.Sincos(float64(uv.Rotation))
		for j, v := range src {
			x, y := v[0]*uv.Scale[0], v[1]*uv.Scale[1]
			xy := uv.Offset.Add(Vec2{x*float32(cs) - y*float32(sn), x*float32(sn) + y*float32(cs)})
			if !finite(xy[0]) || !finite(xy[1]) {
				return sets, nil, errors.New("invalid transformed UV")
			}
			sets[i][j] = xy
		}
	}
	if index, ok := p.Attributes["COLOR_0"]; ok {
		a, err := lookup(d.Accessors, index)
		if err != nil || a.Count != n {
			return sets, nil, errors.New("invalid COLOR_0")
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
