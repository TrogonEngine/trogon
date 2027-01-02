package scene3d

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/graphics/scene3d/internal/usd"
)

type usdPart struct {
	surface     *usdSurface
	normalIDs   []int
	times       []float64
	points      []uint32 // Source point of each vertex, including UV and material splits.
	g           *Geometry
	mat         *Material
	translucent bool
}

type usdAttr struct {
	values, indices []float64
	interp          string
	width           int
}

func usdAttribute(p *usd.Prim, key string, width int) usdAttr {
	v := p.Fields[key]
	return usdAttr{v.Numbers, p.Fields[key+":indices"].Numbers, v.Interpolation, width}
}
func usdIndex(n float64, limit int) (int, error) {
	if n < 0 || n >= float64(limit) || math.Trunc(n) != n {
		return 0, errors.New("invalid USD index or count")
	}
	return int(n), nil
}
func (a usdAttr) at(point, corner, face int) (int, error) {
	if len(a.values) == 0 {
		return 0, nil
	}
	i := point
	switch a.interp {
	case "constant":
		i = 0
	case "uniform":
		i = face
	case "faceVarying":
		i = corner
	case "vertex", "varying":
	case "":
		if len(a.values) == a.width && len(a.indices) == 0 {
			i = 0
		}
	default:
		return 0, fmt.Errorf("unsupported interpolation %.80q", a.interp)
	}
	if len(a.indices) != 0 {
		if i >= len(a.indices) {
			return 0, errors.New("short USD index array")
		}
		return usdIndex(a.indices[i], len(a.values)/a.width)
	}
	if i >= len(a.values)/a.width {
		return 0, errors.New("short USD attribute")
	}
	return i, nil
}

func usdMaterialSubset(parent, subset *usd.Prim) bool {
	if subset.Kind != "GeomSubset" || subset.Material == "" {
		return false
	}
	if family := subset.Text("familyName"); family != "" && family != "materialBind" {
		return false
	}
	if kind := subset.Text("elementType"); kind != "" && kind != "face" {
		return false
	}
	// Subsets with an explicit assignment still participate in overlap
	// validation. Other subsets do not split an identical inherited material.
	return subset.Material != parent.Material || subset.Text("material:binding") != ""
}

type usdBuilder struct {
	objPart
	uv1    []Vec2
	lookup map[[6]int]uint32
	mat    *Material
}

func (d *usdReader) buildParts(l *usdLayer, p *usd.Prim, cache usdPointCache) ([]usdPart, error) {
	switch p.Kind {
	case "Cube", "Sphere", "Cylinder", "Cone":
		radius, height, size := float32(p.Float("radius", 1)), float32(p.Float("height", 2)), float32(p.Float("size", 2))
		if radius <= 0 || height <= 0 || size <= 0 {
			return nil, errors.New("invalid primitive size")
		}
		var g *Geometry
		switch p.Kind {
		case "Cube":
			g = Box(size, size, size)
		case "Sphere":
			g = Sphere(radius, 32)
		case "Cylinder", "Cone":
			if p.Kind == "Cone" {
				g = Cone(radius, height, 32)
			} else {
				g = Cylinder(radius, height, 32)
			}
			rot := mgl32.HomogRotate3DX(math.Pi / 2)
			switch p.Text("axis") {
			case "X":
				rot = mgl32.HomogRotate3DZ(-math.Pi / 2)
			case "Y":
				rot = mgl32.Ident4()
			}
			for i := 0; i < len(g.vertices); i += stride {
				for _, j := range []int{0, 3, 8} {
					v := g.vertices[i+j : i+j+3]
					r := rot.Mul4x1(Vec3(v).Vec4(0))
					copy(v, r[:3])
				}
			}
		}
		d.vertices += len(g.vertices) / stride
		d.indices += len(g.indices)
		if d.vertices > 2000000 || d.indices > 6000000 {
			return nil, errors.New("USD geometry budget exceeded")
		}
		// Analytic shapes have no authored topology. Apply constant display
		// primvars to every vertex created by tessellation.
		color := usdColor(p, "primvars:displayColor", Vec3{1, 1, 1})
		alpha := float32(p.Float("primvars:displayOpacity", 1))
		if color != (Vec3{1, 1, 1}) || alpha != 1 {
			g.colors = make([][4]float32, len(g.vertices)/stride)
			for i := range g.colors {
				g.colors[i] = color.Vec4(alpha)
			}
		}
		return []usdPart{{g: g, translucent: alpha < 1}}, nil
	case "Mesh", "Points", "BasisCurves":
	default:
		return nil, nil
	}
	var surface *usdSurface
	if p.Kind == "Mesh" && d.subdivisionLevel > 0 && p.Text("subdivisionScheme") != "none" {
		var err error
		p, surface, err = d.refineMesh(p, cache)
		if err != nil {
			return nil, err
		}
	}
	points := p.Fields["points"].Numbers
	if len(points) == 0 || len(points)%3 != 0 || len(points) > 6000000 {
		return nil, errors.New("invalid USD points")
	}
	keys := cache.keys
	normals := usdAttribute(p, keys[1], 3)
	if normals.interp == "" {
		normals.interp = "vertex"
	}
	attrs := [5]usdAttr{normals, usdAttribute(p, keys[2], 2), usdAttribute(p, keys[3], 2), usdAttribute(p, keys[4], 3), usdAttribute(p, keys[5], 1)}
	mode := TriangleList
	counts := p.Fields["faceVertexCounts"].Numbers
	ids := p.Fields["faceVertexIndices"].Numbers
	if p.Kind == "Points" {
		mode = PointList
		counts = []float64{float64(len(points) / 3)}
	} else if p.Kind == "BasisCurves" {
		if p.Text("type") != "linear" {
			return nil, errors.New("only linear USD basis curves are supported")
		}
		mode = LineList
		counts = p.Fields["curveVertexCounts"].Numbers
	}
	if len(counts) == 0 || len(counts) > 2000000 {
		return nil, errors.New("missing or excessive USD faces")
	}
	// Split by material while retaining hard edges and face-varying seams.
	parts := []*usdBuilder{{}}
	slots := make(map[int]int)
	for _, subset := range p.Children {
		if !usdMaterialSubset(p, subset) {
			continue
		}
		material, err := d.material(l, subset.Material)
		if err != nil {
			return nil, err
		}
		parts = append(parts, &usdBuilder{mat: material})
		for _, n := range subset.Fields["indices"].Numbers {
			face, err := usdIndex(n, len(counts))
			if err != nil || slots[face] != 0 {
				return nil, errors.New("invalid or overlapping material subsets")
			}
			slots[face] = len(parts) - 1
		}
	}
	for _, n := range p.Fields["holeIndices"].Numbers {
		face, err := usdIndex(n, len(counts))
		if err != nil {
			return nil, err
		}
		slots[face] = -1
	}
	corner := 0
	for face, count := range counts {
		if face%1024 == 0 && d.ctx.Err() != nil {
			return nil, d.ctx.Err()
		}
		n, err := usdIndex(count, 2000001)
		if err != nil || n == 0 || mode == TriangleList && (n < 3 || n > 1024 || n > len(ids)-corner) || mode == LineList && n < 2 {
			return nil, errors.New("invalid face or curve size")
		}
		if slots[face] < 0 {
			corner += n
			continue
		}
		b := parts[slots[face]]
		if b.lookup == nil {
			b.lookup = make(map[[6]int]uint32)
		}
		var polygon []uint32
		for range n {
			point := corner
			if mode == TriangleList {
				point, err = usdIndex(ids[corner], len(points)/3)
				if err != nil {
					return nil, err
				}
			} else if point >= len(points)/3 {
				return nil, errors.New("too few curve points")
			}
			key := [6]int{point}
			for i, a := range attrs {
				key[i+1], err = a.at(point, corner, face)
				if err != nil {
					return nil, err
				}
			}
			index, found := b.lookup[key]
			if !found {
				d.vertices++
				if d.vertices > 2000000 {
					return nil, errors.New("too many USD vertices")
				}
				index = uint32(len(b.positions))
				b.lookup[key] = index
				b.positions = append(b.positions, usdVec(points[point*3:]))
				if len(normals.values) > 0 {
					b.normals = append(b.normals, usdVec(normals.values[key[1]*3:]))
				}
				for i := 1; i <= 2; i++ {
					if len(attrs[i].values) == 0 {
						continue
					}
					uv := attrs[i].values[key[i+1]*2:]
					st := Vec2{float32(uv[0]), 1 - float32(uv[1])}
					if i == 1 {
						b.textures = append(b.textures, st)
					} else {
						b.uv1 = append(b.uv1, st)
					}
				}
				if len(attrs[3].values) > 0 || len(attrs[4].values) > 0 {
					c := [4]float32{1, 1, 1, 1}
					if len(attrs[3].values) > 0 {
						v := usdVec(attrs[3].values[key[4]*3:])
						copy(c[:], v[:])
					}
					if len(attrs[4].values) > 0 {
						c[3] = float32(attrs[4].values[key[5]])
					}
					b.colors = append(b.colors, c)
				}
			}
			polygon = append(polygon, index)
			corner++
		}
		switch mode {
		case TriangleList:
			d.indices += 3 * (n - 2)
			if p.Text("orientation") == "leftHanded" {
				slices.Reverse(polygon)
			}
			if surface != nil && len(polygon) == 4 {
				// The diagonal must be stable as an animated quad bends.
				b.indices = append(b.indices, polygon[0], polygon[1], polygon[2], polygon[0], polygon[2], polygon[3])
			} else if err = b.triangulate(polygon); err != nil {
				return nil, err
			}
		case PointList:
			d.indices += 6 * n
			b.indices = append(b.indices, polygon...)
		case LineList:
			if p.Text("wrap") == "periodic" {
				polygon = append(polygon, polygon[0])
			}
			d.indices += 6 * (len(polygon) - 1)
			for i := 1; i < len(polygon); i++ {
				b.indices = append(b.indices, polygon[i-1], polygon[i])
			}
		}
		if d.indices > 6000000 {
			return nil, errors.New("USD index budget exceeded")
		}
	}
	if mode == TriangleList && corner != len(ids) || mode != TriangleList && corner != len(points)/3 {
		return nil, errors.New("inconsistent USD counts")
	}
	var result []usdPart
	for _, b := range parts {
		if len(b.indices) == 0 {
			continue
		}
		var g *Geometry
		var err error
		if mode == TriangleList {
			g, err = Triangles(b.positions, b.normals, b.textures, b.indices)
		} else {
			g, err = primitiveGeometry(mode, b.positions, b.normals, b.textures, b.indices)
		}
		if err != nil {
			return nil, err
		}
		g.uv1 = b.uv1
		g.colors = b.colors
		translucent := slices.ContainsFunc(g.colors, func(c [4]float32) bool { return c[3] < 1 })
		part := usdPart{g: g, mat: b.mat, translucent: translucent}
		part.points = make([]uint32, len(b.positions))
		if surface != nil {
			part.surface = surface
			part.normalIDs = make([]int, len(b.positions))
		}
		for key, index := range b.lookup {
			if part.surface != nil {
				part.normalIDs[index] = key[1]
			}
			part.points[index] = uint32(key[0])
		}
		if err := d.cacheTargets(&part, b, p, cache); err != nil {
			return nil, err
		}
		result = append(result, part)
	}
	return result, nil
}
