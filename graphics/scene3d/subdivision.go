package scene3d

import (
	"context"
	"errors"

	"github.com/trogonengine/trogon/graphics/scene3d/internal/subdiv"
)

// SubdivisionOptions describes the rules for a polygon control mesh.
// The zero value selects Catmull-Clark with sharp boundary corners.
type SubdivisionOptions struct {
	// Scheme is "catmullClark", "loop" (triangles only), or "bilinear".
	Scheme string
	// Boundary is "edgeAndCorner", "edgeOnly", or "none" (hide boundary faces).
	Boundary string
	// SmoothTriangles changes the weights on Catmull-Clark triangle edges.
	SmoothTriangles bool
	// Undirected edge and vertex sharpnesses. Values below ten decay by
	// one per level. Values of ten and above stay sharp at every level.
	Creases map[[2]uint32]float32
	Corners map[uint32]float32
}

// SubdivisionSurface is an immutable plan. Reuse it for different poses
// of the same control mesh. Its Geometry method is safe for concurrent use.
type SubdivisionSurface struct {
	plan          *subdiv.Plan
	count         int
	indices       []uint32
	point, normal []int
}

// CompileSubdivision refines polygon faces for one to five levels, then
// samples their limit positions. Faces contain cyclic control point indices.
// The returned plan owns the topology and retains no input slices or maps.
func CompileSubdivision(ctx context.Context, pointCount int, faces [][]uint32, levels int, options SubdivisionOptions) (*SubdivisionSurface, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(faces) > 500000 || pointCount < 1 || pointCount > 2000000 {
		return nil, errors.New("scene3d: invalid subdivision mesh size")
	}
	cage := subdiv.Cage{Vertices: pointCount, Corners: map[int]float64{}, Creases: map[subdiv.Edge]float64{}}
	for id, w := range options.Corners {
		if id >= uint32(pointCount) || !finite(w) || w < 0 {
			return nil, errors.New("scene3d: invalid corner sharpness")
		}
		cage.Corners[int(id)] = float64(w)
	}
	for pair, w := range options.Creases {
		key := subdiv.Pair(int(pair[0]), int(pair[1]))
		if _, duplicate := cage.Creases[key]; duplicate || !finite(w) || w < 0 {
			return nil, errors.New("scene3d: invalid or duplicate crease")
		}
		cage.Creases[key] = float64(w)
	}
	total := 0
	for _, face := range faces {
		total += len(face)
		if len(face) < 3 || len(face) > 1024 || total > 1500000 {
			return nil, errors.New("scene3d: invalid or excessive subdivision faces")
		}
		ids := make([]int, len(face))
		for i, v := range face {
			ids[i] = int(v)
		}
		cage.Faces = append(cage.Faces, ids)
	}
	p, err := subdiv.Build(ctx, cage, subdiv.Options{Levels: levels, Scheme: options.Scheme, Boundary: options.Boundary, SmoothTriangles: options.SmoothTriangles, MaxTriangles: 2000000})
	if err != nil {
		return nil, err
	}
	surface := &SubdivisionSurface{plan: p, count: pointCount}
	lookup := make([]uint32, p.NormalCount)
	corner := 0
	for i, face := range p.Faces {
		if p.Hidden[p.Parent[i]] {
			corner += len(face)
			continue
		}
		var ids [4]uint32
		for k, v := range face {
			group := p.Groups[corner]
			corner++
			if lookup[group] == 0 {
				surface.normal = append(surface.normal, group)
				surface.point = append(surface.point, v)
				lookup[group] = uint32(len(surface.point))
			}
			ids[k] = lookup[group] - 1
		}
		surface.indices = append(surface.indices, ids[0], ids[1], ids[2])
		if len(face) == 4 {
			surface.indices = append(surface.indices, ids[0], ids[2], ids[3])
		}
	}
	if len(surface.indices) == 0 {
		return nil, errors.New("scene3d: subdivision has no visible faces")
	}
	return surface, nil
}

// Geometry evaluates a fresh indexed triangle mesh. Optional UVs and
// linear RGBA colors are interpolated from one value per control point.
// Normals split along sharp edges.
func (s *SubdivisionSurface) Geometry(positions []Vec3, uv []Vec2, colors []Color) (*Geometry, error) {
	if s == nil || s.plan == nil || len(positions) != s.count || len(uv) != 0 && len(uv) != s.count || len(colors) != 0 && len(colors) != s.count {
		return nil, errors.New("scene3d: incorrect subdivision vertex count")
	}
	src := make([]float64, s.count*3)
	for i, p := range positions {
		for j, v := range p {
			if !finite(v) {
				return nil, errors.New("scene3d: invalid subdivision point")
			}
			src[i*3+j] = float64(v)
		}
	}
	points := s.plan.Apply(src, 3, false)
	directions := subdivisionNormals(s.plan, points, false)
	n := len(s.point)
	pos, normals := make([]Vec3, n), make([]Vec3, n)
	for i, id := range s.point {
		for j := range 3 {
			pos[i][j] = float32(points[id*3+j])
			normals[i][j] = float32(directions[s.normal[i]*3+j])
		}
	}
	var coords []Vec2
	if len(uv) > 0 {
		data := make([]float64, s.count*2)
		for i, v := range uv {
			if !finite(v[0]) || !finite(v[1]) {
				return nil, errors.New("scene3d: invalid subdivision UV")
			}
			data[i*2], data[i*2+1] = float64(v[0]), float64(v[1])
		}
		values := s.plan.Apply(data, 2, false)
		coords = make([]Vec2, n)
		for i, id := range s.point {
			coords[i] = Vec2{float32(values[id*2]), float32(values[id*2+1])}
		}
	}
	g, err := Triangles(pos, normals, coords, s.indices)
	if err != nil {
		return nil, err
	}
	if len(colors) > 0 {
		data := make([]float64, s.count*4)
		for i, c := range colors {
			for j, v := range c {
				if !finite(v) {
					return nil, errors.New("scene3d: invalid subdivision color")
				}
				data[4*i+j] = float64(v)
			}
		}
		result := s.plan.Apply(data, 4, false)
		g.colors = make([][4]float32, n)
		for i, id := range s.point {
			for j := range 4 {
				g.colors[i][j] = float32(result[id*4+j])
			}
		}
	}
	return g, nil
}

func subdivisionNormals(plan *subdiv.Plan, points []float64, left bool) []float64 {
	get := func(i int) Vec3 { return Vec3{float32(points[3*i]), float32(points[3*i+1]), float32(points[3*i+2])} }
	summed := make([]Vec3, plan.NormalCount)
	first := 0
	for _, face := range plan.Faces {
		a := get(face[0])
		var n Vec3
		for i := 1; i < len(face)-1; i++ {
			b, c := get(face[i]), get(face[i+1])
			n = n.Add(b.Sub(a).Cross(c.Sub(a)))
		}
		if left {
			n = n.Mul(-1)
		}
		for _, id := range plan.Groups[first : first+len(face)] {
			summed[id] = summed[id].Add(n)
		}
		first += len(face)
	}
	data := make([]float64, len(summed)*3)
	for i, v := range summed {
		for j, a := range unit(v, Vec3{0, 1, 0}) {
			data[3*i+j] = float64(a)
		}
	}
	return data
}
