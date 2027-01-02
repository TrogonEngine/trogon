package colliders_test

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/exact/exacttest"
	nav "github.com/trogonengine/trogon/simulation/navigation"
	"github.com/trogonengine/trogon/simulation/navigation/colliders"
)

func TestSameOnEveryProcessor(t *testing.T) { exacttest.Check(t, []string{"."}) }

// A room of static colliders: a ground, a box wall and a
// sphere rock. The trigger and the kinematic door are left out.
func TestBakeFromColliders(t *testing.T) {
	heights := make([]float32, 9*9)
	ground := physics.Ground{Origin: mgl32.Vec3{0, 0, 0}, Spacing: 1.5, Width: 9, Depth: 9, Heights: heights, Layer: 1}
	solids := []nav.Solid{colliders.Ground(&ground)}
	wall := physics.DefaultCollider()
	wall.HalfExtents = mgl32.Vec3{0.25, 1, 2}
	// Scaled twice along X and moved to (6, 1, 6): 1 m thick.
	at := mgl32.Translate3D(6, 1, 6).Mul4(mgl32.Scale3D(2, 1, 1))
	s, ok := colliders.Solid(wall, at, nil)
	if !ok || s.Shape != nav.SolidBox || s.Transform.Axes[0].X != 2 || s.Transform.Origin != (nav.Vec3{X: 6, Y: 1, Z: 6}) {
		t.Fatalf("wall: %v %+v", ok, s)
	}
	solids = append(solids, s)
	rock := physics.DefaultCollider()
	rock.Shape, rock.Radius, rock.Center = physics.ShapeSphere, 0.5, mgl32.Vec3{0, 0.5, 0}
	s, ok = colliders.Solid(rock, mgl32.Translate3D(3, 0, 9).Mul4(mgl32.Scale3D(1, 3, 1)), nil)
	if !ok || s.Radius != 1.5 || math.Abs(s.Transform.Origin.Y-1.5) > 1e-9 {
		t.Fatalf("rock: %v %+v", ok, s)
	}
	solids = append(solids, s)
	trigger := physics.DefaultCollider()
	trigger.Trigger = true
	door := physics.DefaultCollider()
	door.Motion = physics.MotionKinematic
	for _, c := range []physics.Collider{trigger, door} {
		if _, ok := colliders.Solid(c, mgl32.Ident4(), nil); ok {
			t.Fatalf("%+v is level geometry", c)
		}
	}
	m, err := nav.BakeMesh(nav.MeshConfig{
		Bounds:   nav.Bounds{Min: nav.Vec3{Y: -1}, Max: nav.Vec3{X: 12, Y: 4, Z: 12}},
		CellSize: 0.2, CellHeight: 0.1, AgentRadius: 0.4, AgentHeight: 1.8, MaxClimb: 0.4, MaxSlope: math.Pi / 4,
	}, solids)
	if err != nil {
		t.Fatal(err)
	}
	var q nav.MeshQuery
	p := q.Find(m, nav.Vec3{X: 2, Z: 6}, nav.Vec3{X: 10, Z: 6})
	if p.Partial || len(p.Points) < 3 {
		t.Fatalf("path around the wall: %+v", p)
	}
}

// slab returns the vertices and triangles of a box from lo to hi.
func slab(lo, hi mgl32.Vec3) *colliders.Triangles {
	m := &colliders.Triangles{}
	for i := range 8 {
		v := lo
		for k := range 3 {
			if i>>k&1 == 1 {
				v[k] = hi[k]
			}
		}
		m.Vertices = append(m.Vertices, v)
	}
	for _, f := range [6][4]uint32{{0, 2, 3, 1}, {4, 5, 7, 6}, {0, 1, 5, 4}, {2, 6, 7, 3}, {0, 4, 6, 2}, {1, 3, 7, 5}} {
		m.Indices = append(m.Indices, f[0], f[1], f[2], f[0], f[2], f[3])
	}
	return m
}

func (r *room) find(t *testing.T, from, to nav.Vec3, solids ...nav.Solid) nav.MeshPath {
	t.Helper()
	floor := nav.Solid{HalfExtents: nav.Vec3{X: 10, Y: 0.5, Z: 10}, Transform: nav.Transform{Origin: nav.Vec3{X: 10, Y: -0.5, Z: 10}}}
	m, err := nav.BakeMesh(nav.MeshConfig{
		Bounds:   nav.Bounds{Min: nav.Vec3{Y: -1}, Max: nav.Vec3{X: 20, Y: 5, Z: 20}},
		CellSize: 0.2, CellHeight: 0.1, AgentRadius: 0.4, AgentHeight: 1.8, MaxClimb: 0.4, MaxSlope: math.Pi / 4,
	}, append([]nav.Solid{floor}, solids...))
	if err != nil {
		t.Fatal(err)
	}
	return r.query.Find(m, from, to)
}

type room struct{ query nav.MeshQuery }

// Physics blocks with a hull and a compound as it does with a mesh, so a
// path goes around each. A compound with a doorway keeps it open.
func TestHullAndCompoundBlock(t *testing.T) {
	var r room
	west, east := nav.Vec3{X: 5, Z: 10}, nav.Vec3{X: 15, Z: 10}
	c := physics.DefaultCollider()
	for _, shape := range []uint8{physics.ShapeMesh, physics.ShapeHull, physics.ShapeCompound} {
		c.Shape = shape
		s, ok := colliders.Solid(c, mgl32.Translate3D(10, 1, 10), slab(mgl32.Vec3{-1, -1, -1}, mgl32.Vec3{1, 1, 1}))
		if !ok {
			t.Fatalf("shape %d is left out", shape)
		}
		p := r.find(t, west, east, s)
		if p.Partial || len(p.Points) < 4 {
			t.Fatalf("shape %d: the path is %v", shape, p.Points)
		}
	}
	// Two pillars 4 m apart: one hull fills the space between them, a
	// compound of the two does not.
	pillars := slab(mgl32.Vec3{-0.5, 0, -3}, mgl32.Vec3{0.5, 3, -2})
	other := slab(mgl32.Vec3{-0.5, 0, 2}, mgl32.Vec3{0.5, 3, 3})
	for _, i := range other.Indices {
		pillars.Indices = append(pillars.Indices, i+8)
	}
	pillars.Vertices = append(pillars.Vertices, other.Vertices...)
	for shape, corners := range map[uint8]int{physics.ShapeHull: 4, physics.ShapeCompound: 2} {
		c.Shape = shape
		s, ok := colliders.Solid(c, mgl32.Translate3D(10, 0, 10), pillars)
		if !ok {
			t.Fatalf("shape %d is left out", shape)
		}
		if p := r.find(t, west, east, s); p.Partial || len(p.Points) != corners {
			t.Errorf("shape %d between pillars: %v, want %d corners", shape, p.Points, corners)
		}
	}
	for _, shape := range []uint8{physics.ShapeHull, physics.ShapeCompound} {
		c.Shape = shape
		if _, ok := colliders.Solid(c, mgl32.Ident4(), nil); ok {
			t.Errorf("shape %d without a mesh is a solid", shape)
		}
	}
	c.Shape = physics.ShapeHull
	// The last vertex is on no triangle.
	flat := &colliders.Triangles{Vertices: []mgl32.Vec3{{0, 0, 0}, {1, 0, 0}, {0, 0, 1}, {1, 0, 1}, {3, 5, 2}}, Indices: []uint32{0, 1, 2, 1, 2, 3}}
	if _, ok := colliders.Solid(c, mgl32.Ident4(), flat); ok {
		t.Error("a flat hull is a solid")
	}
}

// The triangles of a hull close, face outwards and leave no vertex outside.
func TestHullHoldsItsVertices(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	c := physics.DefaultCollider()
	c.Shape = physics.ShapeHull
	for n := range 60 {
		m := &colliders.Triangles{}
		for range 4 + r.IntN(200) {
			v := mgl32.Vec3{r.Float32()*2 - 1, r.Float32()*2 - 1, r.Float32()*2 - 1}
			switch n % 4 {
			case 0: // on a sphere: every one is a corner
				v = v.Normalize()
			case 1: // on a coarse lattice: many share a plane or a line
				for k := range v {
					v[k] = float32(math.Round(float64(v[k] * 2)))
				}
			case 2: // each twice
				m.Vertices = append(m.Vertices, v)
			}
			m.Vertices = append(m.Vertices, v)
		}
		for i := range uint32(len(m.Vertices) - 2) {
			m.Indices = append(m.Indices, i, i+1, i+2)
		}
		s, ok := colliders.Solid(c, mgl32.Ident4(), m)
		if !ok {
			t.Fatalf("hull %d is left out", n)
		}
		edges := map[[2]int32]int{}
		for i := 0; i < len(s.Indices); i += 3 {
			var v [3]mgl64.Vec3
			for k := range v {
				edges[[2]int32{s.Indices[i+k], s.Indices[i+(k+1)%3]}]++
				edges[[2]int32{s.Indices[i+(k+1)%3], s.Indices[i+k]}]--
				p := s.Vertices[s.Indices[i+k]]
				v[k] = mgl64.Vec3{p.X, p.Y, p.Z}
			}
			normal := v[1].Sub(v[0]).Cross(v[2].Sub(v[0]))
			if normal.Len() < 1e-6 {
				continue
			}
			normal = normal.Normalize()
			for _, p := range m.Vertices {
				if d := normal.Dot(mgl64.Vec3{float64(p[0]), float64(p[1]), float64(p[2])}.Sub(v[0])); d > 1e-4 {
					t.Fatalf("hull %d: a vertex is %g outside", n, d)
				}
			}
		}
		for e, k := range edges {
			if k != 0 {
				t.Fatalf("hull %d: edge %v is open", n, e)
			}
		}
	}
}
