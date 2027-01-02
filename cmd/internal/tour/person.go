package tour

import (
	"cmp"
	"fmt"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/exact"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/testscene"
	nav "github.com/trogonengine/trogon/simulation/navigation"
)

const (
	maxStep = 40 // cm between neighbouring cells, the limit the roads are made with
	wade    = 40 // cm of water

	charLayer = 1 << 1 // the layer of characters
)

// Waypoint is a place on a route. Landmark marks the end of a leg.
type Waypoint struct {
	X, Z     float32
	Landmark bool
}

// Route finds the way over the roads from the hub to the landmarks, one after
// another, and returns their names in that order.
func Route(roads *worlds.Network) (route []Waypoint, names []string, err error) {
	r := roads.Region
	t := nav.Terrain{Width: int(r.MaxX - r.MinX), Height: int(r.MaxZ - r.MinZ), MaxStep: maxStep, Clearance: 1}
	for z := r.MinZ; z < r.MaxZ; z++ {
		for x := r.MinX; x < r.MaxX; x++ {
			c := procedural.Cell{X: x, Z: z}
			h, b, _ := roads.Ground(c)
			t.Elevation = append(t.Elevation, h)
			t.Solid = append(t.Solid, b == worlds.Water && h < -wade)
			t.Keep = append(t.Keep, roads.Road(c))
		}
	}
	cell := func(x, z int32) nav.Cell { return nav.Cell{X: int(x - r.MinX), Z: int(z - r.MinZ)} }
	for _, tree := range roads.Props {
		c := cell(tree.X, tree.Z)
		t.Solid[c.Z*t.Width+c.X] = true
	}
	grid, err := nav.BakeTerrain(t)
	if err != nil {
		return nil, nil, err
	}
	hub, ok := roads.Landmark(worlds.HubName)
	if !ok {
		return nil, nil, fmt.Errorf("no hub")
	}
	from := cell(hub.Cell.X, hub.Cell.Z)
	for _, l := range roads.Landmarks {
		if l.Name == worlds.HubName {
			continue
		}
		to := cell(l.Cell.X, l.Cell.Z)
		path := grid.Find(from, to)
		if path.Partial {
			return nil, nil, fmt.Errorf("no way to %s: %s", l.Name, path.Failure.Reason)
		}
		trail, err := smoothRoad(grid, t, path.Cells)
		if err != nil {
			return nil, nil, err
		}
		if len(route) > 0 {
			trail.Points = trail.Points[1:] // where the last leg ended
		}
		for _, q := range trail.Points {
			route = append(route, Waypoint{X: float32(q.X) + float32(r.MinX), Z: float32(q.Z) + float32(r.MinZ)})
		}
		route[len(route)-1].Landmark = true
		names = append(names, l.Name)
		from = to
	}
	return route, names, nil
}

// smoothRoad keeps bends around steep banks. A shortcut can stay in
// open grid cells yet cross the sloping mesh of the inside corner.
func smoothRoad(grid nav.Grid, ground nav.Terrain, cells []nav.Cell) (nav.Trail, error) {
	var out nav.Trail
	first := 0
	for i, c := range cells {
		if i != len(cells)-1 && (i == 0 || !steepBend(ground, cells[i-1], c, cells[i+1])) {
			continue
		}
		part, err := grid.Smooth(nav.Path{Cells: cells[first : i+1]}, nav.Profile{}, cells[first].Center(), c.Center())
		if err != nil {
			return nav.Trail{}, err
		}
		if first > 0 {
			part.Points = part.Points[1:]
		}
		out.Points = append(out.Points, part.Points...)
		first = i
	}
	return out, nil
}

func steepBend(t nav.Terrain, a, b, c nav.Cell) bool {
	// Look one metre along both arms of the bend.
	sign := func(x int) int { return cmp.Compare(x, 0) }
	dx, dz := sign(a.X-b.X)+sign(c.X-b.X), sign(a.Z-b.Z)+sign(c.Z-b.Z)
	if dx*dx != 1 || dz*dz != 1 {
		return false
	}
	at := func(x, z int) int64 { return int64(t.Elevation[z*t.Width+x]) }
	inside := at(b.X+dx, b.Z+dz)
	riseX, riseZ := inside-at(b.X, b.Z+dz), inside-at(b.X+dx, b.Z)
	// A 45 degree slope rises one metre per horizontal metre.
	if riseX < -100 || riseX > 100 || riseZ < -100 || riseZ > 100 {
		return true
	}
	return riseX*riseX+riseZ*riseZ > 100*100
}

// Person names the entities of one character: its body, which is at its feet,
// what it is drawn as, and the camera behind it.
type Person struct{ Body, Torso, Visor, Camera uuid.UUID }

// Spawn makes the entities. The ground around the character stays solid.
func (p Person) Spawn(s world.Store, feet, eye mgl32.Vec3, color mgl32.Vec4) error {
	for _, v := range []struct {
		id    uuid.UUID
		shape shapes.Shape
		size  mgl32.Vec3
		color mgl32.Vec4
	}{
		{p.Torso, shapes.Sphere, mgl32.Vec3{0.32, 0.9, 0.32}, color},
		{p.Visor, shapes.Cube, mgl32.Vec3{0.16, 0.06, 0.06}, mgl32.Vec4{0.1, 0.12, 0.2, 1}}, // to see where it looks
	} {
		m, err := spawn[gfx.MeshInstance](s, v.id, gfx.MeshInstanceComponentID)
		if err != nil {
			return err
		}
		m.Mesh, m.Color = shapes.MeshGUID(v.shape).UUID(), v.color
		place(s, v.id, world.Transform{Position: feet, Rotation: mgl32.QuatIdent(), Scale: v.size})
	}
	body, err := spawn[physics.CharacterBody](s, p.Body, physics.CharacterBodyComponentID)
	if err != nil {
		return err
	}
	body.Layer = charLayer
	e, _ := s.Lookup(p.Body)
	if _, err := s.Add(e, terrain.FocusComponentID); err != nil {
		return err
	}
	place(s, p.Body, world.Transform{Position: feet, Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}})

	camera, err := spawn[gfx.Camera](s, p.Camera, gfx.CameraComponentID)
	if err != nil {
		return err
	}
	camera.FovY, camera.Near, camera.Clear = mgl32.DegToRad(60), 0.1, mgl32.Vec4{0.45, 0.62, 0.8, 1}
	place(s, p.Camera, world.Transform{Position: eye, Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}})
	return nil
}

// Pose turns the character to yaw and puts its visuals and its camera in
// place, after physics moved it. It needs write access to both transforms.
func (p Person) Pose(w *core.World, s world.Store, local world.View[world.Transform, *world.Transform], global world.View[world.GlobalTransform, *world.GlobalTransform], yaw float32) {
	body, ok := s.Lookup(p.Body)
	if !ok {
		return
	}
	feet, face := local.Get(body).Position, Heading(float64(yaw))
	from := func(pos mgl32.Vec3) mgl32.Vec3 { // ahead of the feet
		return world.Compose(world.GlobalTransform{Position: feet, Rotation: face, Scale: mgl32.Vec3{1, 1, 1}}, world.Transform{Position: pos}).Position
	}
	set := func(id uuid.UUID, pos mgl32.Vec3, rot mgl32.Quat) {
		if e, ok := s.Lookup(id); ok {
			t := local.Get(e)
			t.Position, t.Rotation = pos, rot
			*global.Get(e) = world.GlobalTransform{Position: pos, Rotation: rot, Scale: t.Scale}
		}
	}
	set(p.Body, feet, face)
	set(p.Torso, feet.Add(mgl32.Vec3{0, 0.9, 0}), face)
	set(p.Visor, from(mgl32.Vec3{0, 1.45, 0.27}), face)

	// The camera stands behind, never under the ground.
	eye := from(mgl32.Vec3{0, 3.2, -7})
	if m, ok := terrain.Of(w); ok {
		if h, ok := m.Height(eye[0], eye[2]); ok {
			eye[1] = max(eye[1], h+1)
		}
	}
	set(p.Camera, eye, look(feet.Add(mgl32.Vec3{0, 1.2, 0}).Sub(eye)))
}

// Daylight spawns the sun.
func Daylight(s world.Store, id uuid.UUID) error {
	sun, err := spawn[gfx.Sun](s, id, gfx.SunComponentID)
	if err != nil {
		return err
	}
	light := testscene.Sun()
	sun.Color, sun.Ambient, sun.Shadows = light.Color, light.Ambient, true
	place(s, id, world.Transform{Rotation: look(light.Direction), Scale: mgl32.Vec3{1, 1, 1}})
	return nil
}

// Land spawns the terrain of a seed and returns it. Its roads are there at
// once.
func Land(w *core.World, s world.Store, id uuid.UUID, seed uint64) (*terrain.Map, *worlds.Network, error) {
	land, err := spawn[terrain.Terrain](s, id, terrain.TerrainComponentID)
	if err != nil {
		return nil, nil, err
	}
	land.Seed = seed
	m, ok := terrain.Of(w)
	if !ok {
		return nil, nil, fmt.Errorf("tour: the terrain plugin does not serve world %q", w.Name())
	}
	roads, ok := m.Network()
	if !ok {
		return nil, nil, fmt.Errorf("tour: no roads: %w", m.Err())
	}
	return m, roads, nil
}

// spawn makes an entity with a transform and one component, and returns the
// component, good until the next one is added to the entity.
func spawn[T any](s world.Store, id uuid.UUID, c core.ComponentID) (*T, error) {
	e, err := s.Spawn(id)
	if err != nil {
		return nil, err
	}
	if _, err := s.Add(e, world.TransformComponentID); err != nil {
		return nil, err
	}
	v, err := s.Add(e, c)
	if err != nil {
		return nil, err
	}
	return v.(*T), nil
}

// place moves an entity that [spawn] made.
func place(s world.Store, id uuid.UUID, t world.Transform) {
	e, _ := s.Lookup(id)
	*s.Get(e, world.TransformComponentID).(*world.Transform) = t
}

// Heading is the turn by yaw radians about the vertical. Like all that the
// state hash sees, it has the same bits on every processor.
func Heading(yaw float64) mgl32.Quat {
	sin, cos := exact.Sincos(yaw / 2)
	return mgl32.Quat{W: float32(cos), V: mgl32.Vec3{0, float32(sin), 0}}
}

// look is the rotation of a camera or a light that faces along d, upright.
func look(d mgl32.Vec3) mgl32.Quat {
	x, y, z := float64(d[0]), float64(d[1]), float64(d[2])
	turn := Heading(exact.Atan2(-x, -z))
	sin, cos := exact.Sincos(exact.Atan2(y, exact.Hypot(x, z)) / 2)
	up := mgl32.Quat{W: float32(cos), V: mgl32.Vec3{float32(sin), 0, 0}}
	return world.Compose(world.GlobalTransform{Rotation: turn}, world.Transform{Rotation: up}).Rotation
}
