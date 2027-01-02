// Package sculpt produces editable solids and UV masks for Studio.
package sculpt

import (
	"bytes"
	"errors"
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/qmuntal/gltf"
	"github.com/qmuntal/gltf/modeler"
)

type Brush struct {
	Center, Radius mgl32.Vec3
	Cut, Box       bool
}

type Terrain struct {
	Cells  int
	Layers []Brush
}

type Mesh struct {
	Points, Normals []mgl32.Vec3
	UV              [][2]float32
	Indices         []uint32
}

func Default() Terrain {
	return Terrain{Cells: 40, Layers: []Brush{{Center: mgl32.Vec3{0, -2, 0}, Radius: mgl32.Vec3{6, 2, 4}, Box: true}}}
}

// Remesh uses surface nets over a 16 m cube. Each crossed cell contributes
// one vertex at the mean of its edge intersections. Adjacent cells share
// vertices so that caves, ceilings and outer surfaces form one mesh.
func (t Terrain) Remesh() (Mesh, error) {
	var m Mesh
	n := t.Cells
	if n < 8 || n > 96 || len(t.Layers) > 256 || len(t.Layers)*n*n*n > 64000000 {
		return m, errors.New("reduce the resolution or number of layers")
	}
	spacing := float32(16) / float32(n)
	stride := [3]int{1, n + 1, (n + 1) * (n + 1)}
	values := make([]float32, (n+1)*stride[2])
	for i := range values {
		values[i] = 1
	}
	point := func(x, y, z int) mgl32.Vec3 {
		return mgl32.Vec3{float32(x)*spacing - 8, float32(y)*spacing - 8, float32(z)*spacing - 8}
	}
	for _, b := range t.Layers {
		for k, r := range b.Radius {
			if !(r > 0 && r <= 16 && b.Center[k] >= -8 && b.Center[k] <= 8) {
				return m, errors.New("centres must be within ±8 m and radii in (0,16]")
			}
		}
		for z := 1; z < n; z++ {
			for y := 1; y < n; y++ {
				for x := 1; x < n; x++ {
					v := point(x, y, z).Sub(b.Center)
					for k := range v {
						v[k] /= b.Radius[k]
					}
					d := v.Dot(v) - 1
					if b.Box {
						d = max(v[0]*v[0], v[1]*v[1], v[2]*v[2]) - 1
					}
					i := x + stride[1]*y + stride[2]*z
					if b.Cut {
						values[i] = max(values[i], -d)
					} else {
						values[i] = min(values[i], d)
					}
				}
			}
		}
	}
	cells := make([]uint32, len(values))
	for z := 0; z < n; z++ {
		for y := 0; y < n; y++ {
			for x := 0; x < n; x++ {
				i := x + stride[1]*y + stride[2]*z
				var sum mgl32.Vec3
				var hits float32
				for axis, s := range stride {
					u, v := (axis+1)%3, (axis+2)%3
					for k := 0; k < 4; k++ {
						a, b := k&1, k>>1
						j := i + a*stride[u] + b*stride[v]
						d, e := values[j], values[j+s]
						if (d < 0) == (e < 0) {
							continue
						}
						sum[axis] += d / (d - e)
						sum[u] += float32(a)
						sum[v] += float32(b)
						hits++
					}
				}
				if hits == 0 {
					continue
				}
				p := point(x, y, z).Add(sum.Mul(spacing / hits))
				idx := uint32(len(m.Points))
				cells[i] = idx
				m.Points = append(m.Points, p)
				m.Normals = append(m.Normals, mgl32.Vec3{})
				m.UV = append(m.UV, [2]float32{.5 + p[0]/16, .5 + p[2]/16})
				for axis, s := range stride {
					if (values[i] < 0) == (values[i+s] < 0) {
						continue
					}
					u, v := stride[(axis+1)%3], stride[(axis+2)%3]
					if values[i] >= 0 {
						u, v = v, u
					}
					a, b, c := cells[i-u], cells[i-u-v], cells[i-v]
					m.Indices = append(m.Indices, idx, a, b, idx, b, c)
				}
			}
		}
	}
	for i := 0; i < len(m.Indices); i += 3 {
		face := m.Indices[i : i+3]
		a, b, c := m.Points[face[0]], m.Points[face[1]], m.Points[face[2]]
		normal := b.Sub(a).Cross(c.Sub(a))
		for _, j := range face {
			m.Normals[j] = m.Normals[j].Add(normal)
		}
	}
	for i, v := range m.Normals {
		if v.Len() > 0 {
			m.Normals[i] = v.Normalize()
		} else {
			m.Normals[i] = mgl32.Vec3{0, 1, 0}
		}
	}
	return m, nil
}

func (m Mesh) GLB() ([]byte, error) {
	if len(m.Indices) == 0 {
		return nil, errors.New("nothing to export")
	}
	doc := gltf.NewDocument()
	pos, norm := make([][3]float32, len(m.Points)), make([][3]float32, len(m.Points))
	for i, p := range m.Points {
		if math.IsNaN(float64(p[0])) {
			return nil, errors.New("invalid position")
		}
		pos[i], norm[i] = p, m.Normals[i]
	}
	idx := modeler.WriteIndices(doc, m.Indices)
	attrs := gltf.PrimitiveAttributes{gltf.POSITION: modeler.WritePosition(doc, pos), gltf.NORMAL: modeler.WriteNormal(doc, norm), gltf.TEXCOORD_0: modeler.WriteTextureCoord(doc, m.UV)}
	doc.Meshes = []*gltf.Mesh{{Primitives: []*gltf.Primitive{{Indices: &idx, Attributes: attrs}}}}
	doc.Nodes = []*gltf.Node{{Name: "Terrain", Mesh: gltf.Index(0)}}
	doc.Scenes[0].Nodes = []int{0}
	var buf bytes.Buffer
	enc := gltf.NewEncoder(&buf)
	enc.AsBinary = true
	err := enc.Encode(doc)
	return buf.Bytes(), err
}
