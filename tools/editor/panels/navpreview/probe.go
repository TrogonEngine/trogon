// Package navpreview probes a bounded part of an unsaved scene without
// mutating the world. The viewport and agent bridge use the same baker.
package navpreview

import (
	"errors"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	nav "github.com/trogonengine/trogon/simulation/navigation"
	"github.com/trogonengine/trogon/simulation/navigation/colliders"
)

type Point = nav.Vec3
type Options struct {
	Start, Goal    Point
	Radius, Height float64
	Ignore         uuid.UUID
}

type Result struct {
	Mesh     nav.Mesh
	Path     []Point
	Status   string
	Metres   float64
	Edges    [][2]Point
	Polygons int
}

func Probe(st world.Store, o Options, load func(uuid.UUID) *colliders.Triangles) (Result, error) {
	var solids []nav.Solid
	for i := range st.Len() {
		id := st.At(i)
		c, _ := st.Get(id, physics.ColliderComponentID).(*physics.Collider)
		if c == nil || c.Trigger || c.Motion != physics.MotionStatic || st.ID(id) == o.Ignore || st.Get(id, physics.RigidBodyComponentID) != nil {
			continue
		}
		pose, ok := world.WorldTransform(st, id)
		if !ok {
			return Result{}, errors.New("missing collider transform")
		}
		mat := mgl32.Translate3D(pose.Position.Elem()).Mul4(pose.Rotation.Mat4()).Mul4(mgl32.Scale3D(pose.Scale.Elem()))
		var tris *colliders.Triangles
		if c.Shape == physics.ShapeMesh && load != nil {
			tris = load(c.Mesh)
		}
		solid, ok := colliders.Solid(*c, mat, tris)
		if !ok {
			return Result{}, errors.New("navigation requires static boxes, spheres, capsules or loaded triangle meshes")
		}
		solids = append(solids, solid)
		if len(solids) > 4096 {
			return Result{}, errors.New("preview supports up to 4096 static colliders")
		}
	}
	return Bake(solids, o)
}

func Bake(solids []nav.Solid, o Options) (Result, error) {
	a, b := o.Start, o.Goal
	if len(solids) == 0 {
		return Result{}, errors.New("add a static floor collider first")
	}
	if o.Radius == 0 {
		o.Radius = .4
	}
	if o.Height == 0 {
		o.Height = 1.8
	}
	if !(o.Radius >= .1 && o.Radius <= 3 && o.Height >= .2 && o.Height <= 8) {
		return Result{}, errors.New("invalid agent size")
	}
	if !(math.Abs(a.X-b.X) <= 96 && math.Abs(a.Z-b.Z) <= 96 && math.Abs(a.Y-b.Y) <= 32) {
		return Result{}, errors.New("probe spans at most 96 m horizontally and 32 m vertically")
	}
	cfg := nav.MeshConfig{Bounds: nav.Bounds{Min: Point{X: min(a.X, b.X) - 10, Y: min(a.Y, b.Y) - 5, Z: min(a.Z, b.Z) - 10}, Max: Point{X: max(a.X, b.X) + 10, Y: max(a.Y, b.Y) + 10, Z: max(a.Z, b.Z) + 10}}, CellSize: .2, CellHeight: .1, AgentRadius: o.Radius, AgentHeight: o.Height, MaxClimb: .35, MaxSlope: math.Pi / 4}
	m, err := nav.BakeMesh(cfg, solids)
	if err != nil {
		return Result{}, err
	}
	q := nav.MeshQuery{Bends: true, Extents: Point{X: .4, Y: 2, Z: .4}}
	path := q.Find(m, a, b)
	out := Result{Mesh: m, Status: path.Reason.String(), Path: path.Points, Polygons: m.Polys()}
	for i := 1; i < len(path.Points); i++ {
		x, y := path.Points[i-1], path.Points[i]
		out.Metres += math.Hypot(math.Hypot(x.X-y.X, x.Z-y.Z), x.Y-y.Y)
	}
	var poly []Point
	for _, r := range m.Refs(nil) {
		poly, _ = m.Polygon(r, poly[:0])
		for j, v := range poly {
			if len(out.Edges) == 30000 {
				return out, nil
			}
			out.Edges = append(out.Edges, [2]Point{v, poly[(j+1)%len(poly)]})
		}
	}
	return out, nil
}
