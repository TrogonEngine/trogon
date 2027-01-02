//god3:sim

// Package colliders turns the static colliders and grounds of the physics
// contract into the solids a navigation mesh is baked from.
package colliders

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// Triangles are the vertices and the triangle indices of a mesh asset, in
// the collider's local space.
type Triangles struct {
	Vertices []mgl32.Vec3
	Indices  []uint32
}

func vec(v mgl32.Vec3) nav.Vec3 {
	return nav.Vec3{X: float64(v[0]), Y: float64(v[1]), Z: float64(v[2])}
}

func length(v nav.Vec3) float64 {
	return math.Sqrt(float64(v.X*v.X) + float64(v.Y*v.Y) + float64(v.Z*v.Z))
}

func vertices(mesh *Triangles) []nav.Vec3 {
	out := make([]nav.Vec3, len(mesh.Vertices))
	for i, v := range mesh.Vertices {
		out[i] = vec(v)
	}
	return out
}

// Solid returns the solid of a collider at global, its entity's
// world.global_transform, scaled as physics scales it. A mesh, hull or
// compound collider needs its mesh asset. A hull becomes the convex solid
// around the corners of the triangles. A compound becomes the triangles of its mesh: physics
// may fill hollows of it that the mesh leaves open. Triggers and kinematic
// colliders, which move, are not level geometry: Solid reports false for
// them, for a collider whose mesh is not given or has no triangles, and for a
// hull whose corners are all on one plane.
func Solid(c physics.Collider, global mgl32.Mat4, mesh *Triangles) (nav.Solid, bool) {
	if c.Trigger || c.Motion != physics.MotionStatic {
		return nav.Solid{}, false
	}
	var axes [3]nav.Vec3
	for i := range axes {
		axes[i] = vec(global.Col(i).Vec3())
	}
	// The centre offsets the shape in the entity's local space.
	o, k := vec(global.Col(3).Vec3()), vec(c.Center)
	origin := nav.Vec3{
		X: o.X + float64(axes[0].X*k.X) + float64(axes[1].X*k.Y) + float64(axes[2].X*k.Z),
		Y: o.Y + float64(axes[0].Y*k.X) + float64(axes[1].Y*k.Y) + float64(axes[2].Y*k.Z),
		Z: o.Z + float64(axes[0].Z*k.X) + float64(axes[1].Z*k.Y) + float64(axes[2].Z*k.Z),
	}
	s := nav.Solid{Transform: nav.Transform{Axes: axes, Origin: origin}}
	switch c.Shape {
	case physics.ShapeBox:
		s.Shape, s.HalfExtents = nav.SolidBox, vec(c.HalfExtents)
	case physics.ShapeSphere, physics.ShapeCapsule:
		// Round shapes scale by their largest axis and keep their form.
		scale := max(length(axes[0]), length(axes[1]), length(axes[2]))
		for i := range axes {
			if l := length(axes[i]); l > 0 {
				s.Transform.Axes[i] = nav.Vec3{X: axes[i].X / l, Y: axes[i].Y / l, Z: axes[i].Z / l}
			}
		}
		s.Shape, s.Radius = nav.SolidSphere, float64(float64(c.Radius)*scale)
		if c.Shape == physics.ShapeCapsule {
			s.Shape, s.Height = nav.SolidCapsule, float64(float64(c.Height)*scale)
		}
	case physics.ShapeHull:
		if mesh == nil {
			return nav.Solid{}, false
		}
		// Physics takes the corners of the triangles, not loose vertices.
		all := vertices(mesh)
		used := make([]nav.Vec3, 0, len(mesh.Indices))
		for t := 0; t+2 < len(mesh.Indices); t += 3 {
			if tri := mesh.Indices[t : t+3]; int(max(tri[0], tri[1], tri[2])) < len(all) {
				used = append(used, all[tri[0]], all[tri[1]], all[tri[2]])
			}
		}
		var ok bool
		if s.Vertices, s.Indices, ok = hull(used); !ok {
			return nav.Solid{}, false
		}
		s.Shape = nav.SolidConvex
	case physics.ShapeMesh, physics.ShapeCompound:
		if mesh == nil || len(mesh.Indices) < 3 {
			return nav.Solid{}, false
		}
		s.Shape, s.Vertices = nav.SolidMesh, vertices(mesh)
		s.Indices = make([]int32, len(mesh.Indices))
		for i, k := range mesh.Indices {
			if k > math.MaxInt32 {
				return nav.Solid{}, false
			}
			s.Indices[i] = int32(k)
		}
	default:
		return nav.Solid{}, false
	}
	return s, true
}

// Ground returns the solid of a piece of terrain's height field. It leaves
// out the ground's decks: add a nav.SolidBox for each.
func Ground(g *physics.Ground) nav.Solid {
	heights := make([]float64, len(g.Heights))
	for i, h := range g.Heights {
		heights[i] = float64(h)
	}
	return nav.Solid{
		Shape: nav.SolidGround, Transform: nav.Transform{Origin: vec(g.Origin)},
		Spacing: float64(g.Spacing), Width: g.Width, Depth: g.Depth, Heights: heights,
	}
}
