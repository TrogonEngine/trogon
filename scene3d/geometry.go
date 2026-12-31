package scene3d

import (
	"errors"
	"math"
	"sync"

	"github.com/go-gl/mathgl/mgl32"
)

type Vec2 = mgl32.Vec2

const stride = 12 // position, normal, UV and tangent with bitangent sign

// Geometry is immutable. Multiple meshes can share one GPU upload.
type Geometry struct {
	vertices     []float32
	indices      []uint32
	uv1          []Vec2
	colors       [][4]float32
	boundsOnce   sync.Once
	center, half Vec3
}

func (g *Geometry) Triangles() int { return len(g.indices) / 3 }
func (g *Geometry) point(i uint32) Vec3 {
	v := g.vertices[int(i)*stride:]
	return Vec3{v[0], v[1], v[2]}
}
func unit(v, fallback Vec3) Vec3 {
	if v.LenSqr() < 1e-20 {
		return fallback
	}
	return v.Normalize()
}
func (g *Geometry) vertex(p, n Vec3, uv Vec2, t Vec3, sign float32) {
	g.vertices = append(g.vertices, p[0], p[1], p[2], n[0], n[1], n[2], uv[0], uv[1], t[0], t[1], t[2], sign)
}
func (g *Geometry) quad(a, b, c, d uint32) {
	g.indices = append(g.indices, a, b, c, a, c, d)
}

// Triangles builds indexed geometry. With no normals or UVs, the constructor
// calculates smooth vertex normals or supplies zero texture coordinates.
func Triangles(positions, normals []Vec3, uv []Vec2, indices []uint32) (*Geometry, error) {
	n := len(positions)
	if n == 0 || len(indices) == 0 || len(indices)%3 != 0 || len(normals) != 0 && len(normals) != n || len(uv) != 0 && len(uv) != n {
		return nil, errors.New("scene3d: invalid triangle attribute counts")
	}
	for _, i := range indices {
		if int(i) >= n {
			return nil, errors.New("scene3d: vertex index out of bounds")
		}
	}
	if len(uv) == 0 {
		uv = make([]Vec2, n)
	}
	smooth := len(normals) == 0
	if smooth {
		normals = make([]Vec3, n)
	}
	tangent, bitangent := make([]Vec3, n), make([]Vec3, n)
	for j := 0; j < len(indices); j += 3 {
		a, b, c := indices[j], indices[j+1], indices[j+2]
		e, f := positions[b].Sub(positions[a]), positions[c].Sub(positions[a])
		u, v := uv[b].Sub(uv[a]), uv[c].Sub(uv[a])
		det := u[0]*v[1] - u[1]*v[0]
		for _, i := range indices[j : j+3] {
			if smooth {
				normals[i] = normals[i].Add(e.Cross(f))
			}
			if det != 0 {
				tangent[i] = tangent[i].Add(e.Mul(v[1]).Sub(f.Mul(u[1])).Mul(1 / det))
				bitangent[i] = bitangent[i].Add(f.Mul(u[0]).Sub(e.Mul(v[0])).Mul(1 / det))
			}
		}
	}
	g := &Geometry{vertices: make([]float32, 0, n*stride), indices: append([]uint32(nil), indices...)}
	for i, p := range positions {
		normal := unit(normals[i], Vec3{0, 1, 0})
		t := unit(tangent[i].Sub(normal.Mul(normal.Dot(tangent[i]))), perpendicular(normal))
		sign := float32(1)
		if normal.Cross(t).Dot(bitangent[i]) < 0 {
			sign = -1
		}
		g.vertex(p, normal, uv[i], t, sign)
	}
	for _, v := range g.vertices {
		if !(v >= -math.MaxFloat32 && v <= math.MaxFloat32) {
			return nil, errors.New("scene3d: non-finite vertex")
		}
	}
	return g, nil
}

func perpendicular(n Vec3) Vec3 {
	if n[1] > .9 || n[1] < -.9 {
		return n.Cross(Vec3{0, 0, 1}).Normalize()
	}
	return n.Cross(Vec3{0, 1, 0}).Normalize()
}

func Box(width, height, depth float32) *Geometry {
	g := new(Geometry)
	x, y, z := Vec3{width / 2, 0, 0}, Vec3{0, height / 2, 0}, Vec3{0, 0, depth / 2}
	face := func(o, u, v Vec3) {
		base := uint32(len(g.vertices) / stride)
		for _, uv := range []Vec2{{0, 1}, {1, 1}, {1, 0}, {0, 0}} {
			p := o.Add(u.Mul(2*uv[0] - 1)).Add(v.Mul(1 - 2*uv[1]))
			g.vertex(p, u.Cross(v).Normalize(), uv, u.Normalize(), -1)
		}
		g.quad(base, base+1, base+2, base+3)
	}
	face(z, x, y)
	face(z.Mul(-1), x.Mul(-1), y)
	face(x, z.Mul(-1), y)
	face(x.Mul(-1), z, y)
	face(y, x, z.Mul(-1))
	face(y.Mul(-1), x, z)
	return g
}

func circle(u float32) (float32, float32) {
	s, c := math.Sincos(2 * math.Pi * float64(u))
	return float32(s), float32(c)
}

// Lathe revolves (radius, height) samples around Y, ordered bottom to top.
// Repeat a sample to make a sharp edge.
func Lathe(profile []Vec2, segments int) *Geometry {
	segments = max(3, segments)
	g := new(Geometry)
	for j, p := range profile {
		prev, next := profile[max(0, j-1)], profile[min(len(profile)-1, j+1)]
		delta := next.Sub(prev)
		if delta.LenSqr() == 0 {
			delta = Vec2{0, 1}
		}
		delta = delta.Normalize()
		for i := 0; i <= segments; i++ {
			u := float32(i) / float32(segments)
			s, c := circle(u)
			g.vertex(Vec3{p[0] * s, p[1], p[0] * c}, Vec3{delta[1] * s, -delta[0], delta[1] * c}, Vec2{u, 1 - float32(j)/float32(max(1, len(profile)-1))}, Vec3{c, 0, -s}, -1)
			if j == 0 || i == 0 || prev == p {
				continue
			}
			a := uint32((j-1)*(segments+1) + i - 1)
			b := a + uint32(segments+1)
			if prev[0] != 0 {
				g.indices = append(g.indices, a, a+1, b+1)
			}
			if p[0] != 0 {
				g.indices = append(g.indices, a, b+1, b)
			}
		}
	}
	return g
}

func Cylinder(radius, height float32, segments int) *Geometry {
	h := height / 2
	return Lathe([]Vec2{{0, -h}, {radius, -h}, {radius, -h}, {radius, h}, {radius, h}, {0, h}}, segments)
}
func Cone(radius, height float32, segments int) *Geometry {
	h := height / 2
	return Lathe([]Vec2{{0, -h}, {radius, -h}, {radius, -h}, {0, h}}, segments)
}
func Sphere(radius float32, segments int) *Geometry {
	steps := max(4, segments/2)
	p := make([]Vec2, steps+1)
	for j := range p {
		s, c := math.Sincos(math.Pi * float64(j) / float64(steps))
		p[j] = Vec2{radius * float32(s), -radius * float32(c)}
	}
	p[steps][0] = 0
	g := Lathe(p, segments)
	for i := 0; i < len(g.vertices); i += stride {
		n := unit(g.point(uint32(i/stride)), Vec3{0, 1, 0})
		copy(g.vertices[i+3:], n[:])
	}
	return g
}
func Torus(radius, tube float32, segments, sides int) *Geometry {
	sides = max(3, sides)
	p := make([]Vec2, sides+1)
	for j := range p {
		s, c := circle(float32(j) / float32(sides))
		p[j] = Vec2{radius + tube*c, tube * s}
	}
	g := Lathe(p, segments)
	for i := 0; i < len(g.vertices); i += stride {
		v := g.vertices[i:]
		s, c := circle(v[6])
		n := unit(g.point(uint32(i/stride)).Sub(Vec3{radius * s, 0, radius * c}), Vec3{0, 1, 0})
		copy(v[3:], n[:])
	}
	return g
}

// Transform the local box by the absolute linear part of the world matrix.
// Shared meshes scan their vertices once, even in large instance fields.
func (g *Geometry) box(m Mat4) (lo, hi Vec3) {
	g.boundsOnce.Do(func() {
		if len(g.vertices) == 0 {
			return
		}
		mn, mx := g.point(0), g.point(0)
		for i := stride; i < len(g.vertices); i += stride {
			for j := range 3 {
				mn[j] = min(mn[j], g.vertices[i+j])
				mx[j] = max(mx[j], g.vertices[i+j])
			}
		}
		g.center = mn.Add(mx).Mul(.5)
		g.half = mx.Sub(mn).Mul(.5)
	})
	center := m.Mul4x1(g.center.Vec4(1)).Vec3()
	var extent Vec3
	for j := range 3 {
		for i := range 3 {
			extent[j] += float32(math.Abs(float64(m[i*4+j]))) * g.half[i]
		}
	}
	return center.Sub(extent), center.Add(extent)
}
