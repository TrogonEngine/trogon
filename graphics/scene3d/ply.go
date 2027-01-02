package scene3d

import (
	"context"
	"errors"
	"fmt"
)

type plyModel struct {
	positions, normals   []Vec3
	uv                   []Vec2
	colors               [][4]float32
	faces, edges, points []uint32
	budget               int
}

// DecodePLY reads ASCII and either byte order of binary PLY. Vertex-only
// files become point clouds. Polygon faces, edge pairs and explicit point
// indices can coexist. Unrecognized properties are consumed in file order.
func DecodePLY(ctx context.Context, data []byte) (*Object, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(data) > maxFile {
		return nil, errors.New("scene3d: PLY exceeds 64 MiB")
	}
	r := plyReader{data: data}
	elements, err := r.header()
	if err != nil {
		return nil, err
	}
	var m plyModel
	for _, e := range elements {
		if e.name == "vertex" && e.rows > 0 {
			m.positions = make([]Vec3, e.rows)
		}
	}
	if len(m.positions) == 0 {
		return nil, errors.New("scene3d: PLY has no vertices")
	}
	for _, e := range elements {
		if err := m.read(ctx, &r, e); err != nil {
			return nil, fmt.Errorf("scene3d: PLY %s: %w", e.name, err)
		}
	}
	return m.build(ctx)
}

func (m *plyModel) read(ctx context.Context, r *plyReader, e plyElement) error {
	columns := map[string]int{}
	list := -1
	for j, p := range e.props {
		if p.count.width == 0 {
			columns[p.name] = j + 1
		} else if e.name == "face" && (p.name == "vertex_indices" || p.name == "vertex_index") {
			if p.data.floating || list >= 0 {
				return errPLYHeader
			}
			list = j
		}
	}
	idx := func(names ...string) int {
		for _, n := range names {
			if columns[n] > 0 {
				return columns[n]
			}
		}
		return 0
	}
	x, y, z := idx("x"), idx("y"), idx("z")
	nx, ny, nz := idx("nx"), idx("ny"), idx("nz")
	u, v := idx("s", "u", "texture_u"), idx("t", "v", "texture_v")
	rgb := [4]int{idx("red", "r", "diffuse_red"), idx("green", "g", "diffuse_green"), idx("blue", "b", "diffuse_blue"), idx("alpha", "a")}
	a, b := idx("vertex1", "vertex_1"), idx("vertex2", "vertex_2")
	point := idx("vertex_index")
	if e.rows == 0 {
		return nil
	}
	switch e.name {
	case "vertex":
		if min(x, y, z) == 0 {
			return errPLYHeader
		}
		if min(nx, ny, nz) > 0 {
			m.normals = make([]Vec3, e.rows)
		}
		if min(u, v) > 0 {
			m.uv = make([]Vec2, e.rows)
		}
		if min(rgb[0], rgb[1], rgb[2]) > 0 {
			m.colors = make([][4]float32, e.rows)
		}
	case "face":
		if list < 0 {
			return errPLYHeader
		}
	case "edge":
		if a == 0 || b == 0 || e.props[a-1].data.floating || e.props[b-1].data.floating {
			return errPLYHeader
		}
	case "point":
		if point == 0 || e.props[point-1].data.floating {
			return errPLYHeader
		}
	}
	valid := func(i float64) bool { return i >= 0 && i < float64(len(m.positions)) }
	values := make([]float64, len(e.props)+1)
	for i := range e.rows {
		if i%1024 == 0 {
			if err := ctx.Err(); err != nil {
				return err
			}
		}
		for j, p := range e.props {
			if p.count.width == 0 {
				n, err := r.number(p.data)
				if err != nil {
					return err
				}
				if !finite(float32(n)) {
					return errPLYData
				}
				values[j+1] = n
				continue
			}
			size, err := r.number(p.count)
			if err != nil || size < 0 || size > 65536 {
				return errPLYData
			}
			if j == list {
				if size < 3 || size > 1024 {
					return errPLYData
				}
				m.budget += 3 * (int(size) - 2)
				if m.budget > 6_000_000 {
					return errPLYData
				}
				m.faces = append(m.faces, uint32(size))
			}
			for range int(size) {
				k, err := r.number(p.data)
				if err != nil {
					return err
				}
				if j == list {
					if !valid(k) {
						return errPLYData
					}
					m.faces = append(m.faces, uint32(k))
				}
			}
		}
		switch e.name {
		case "vertex":
			f := func(j int) float32 { return float32(values[j]) }
			m.positions[i] = Vec3{f(x), f(y), f(z)}
			if m.normals != nil {
				m.normals[i] = Vec3{f(nx), f(ny), f(nz)}
			}
			if m.uv != nil {
				m.uv[i] = Vec2{f(u), f(v)}
			}
			if m.colors != nil {
				c := Color{1, 1, 1, 1}
				for k, j := range rgb {
					if j == 0 {
						continue
					}
					t := e.props[j-1].data
					n := values[j]
					if !t.floating {
						bits := t.width * 8
						if t.signed {
							bits--
						}
						n /= float64((uint64(1) << bits) - 1)
					}
					n = min(1, max(0, n))
					if k != 3 {
						n = linearRGB(n)
					}
					c[k] = float32(n)
				}
				m.colors[i] = c
			}
		case "edge":
			if !valid(values[a]) || !valid(values[b]) {
				return errPLYData
			}
			m.edges = append(m.edges, uint32(values[a]), uint32(values[b]))
			m.budget += 6
		case "point":
			if !valid(values[point]) {
				return errPLYData
			}
			m.points = append(m.points, uint32(values[point]))
			m.budget += 6
		}
		if m.budget > 6_000_000 {
			return errPLYData
		}
	}
	return nil
}

func (m *plyModel) compact(indices []uint32) *plyModel {
	out := new(plyModel)
	ids := make([]uint32, len(m.positions))
	for j, id := range indices {
		if ids[id] == 0 {
			out.positions = append(out.positions, m.positions[id])
			if m.normals != nil {
				out.normals = append(out.normals, m.normals[id])
			}
			if m.uv != nil {
				out.uv = append(out.uv, m.uv[id])
			}
			if m.colors != nil {
				out.colors = append(out.colors, m.colors[id])
			}
			ids[id] = uint32(len(out.positions))
		}
		indices[j] = ids[id] - 1
	}
	return out
}

func (m *plyModel) build(ctx context.Context) (*Object, error) {
	root := Group("PLY")
	if m.budget == 0 {
		if len(m.positions) > 1_000_000 {
			return nil, errPLYData
		}
		m.points = make([]uint32, len(m.positions))
		for i := range m.points {
			m.points[i] = uint32(i)
		}
	}
	p := objPart{positions: m.positions}
	for face := m.faces; len(face) > 0; {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		end := 1 + int(face[0])
		if err := p.triangulate(face[1:end]); err != nil {
			return nil, err
		}
		face = face[end:]
	}
	for mode, indices := range [][]uint32{p.indices, m.points, m.edges} {
		if len(indices) == 0 {
			continue
		}
		// Mixed files share one vertex table. Compact each part so bounds,
		// editing and subsequent exports don't include unrelated vertices.
		src := m
		if (len(m.points) > 0 && len(m.edges)+len(m.faces) > 0) || (len(m.edges) > 0 && len(m.faces) > 0) {
			src = m.compact(indices)
		}
		var err error
		var g *Geometry
		if mode == int(TriangleList) {
			g, err = Triangles(src.positions, src.normals, src.uv, indices)
		} else {
			g, err = primitiveGeometry(Primitive(mode), src.positions, src.normals, src.uv, indices)
		}
		if err != nil {
			return nil, err
		}
		g.colors = src.colors
		mat := Paint(0xffffff)
		for _, i := range indices {
			if g.colors != nil && g.colors[i][3] < 1 {
				mat.Blend = true
				break
			}
		}
		o := Mesh(g, mat)
		o.Name = []string{"Faces", "Points", "Edges"}[mode]
		root.Add(o)
	}
	return root, nil
}
