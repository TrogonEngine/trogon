// Package tour is a small game on generated terrain: a character walks from
// the hub of the roads to every landmark, by itself, followed by a camera.
// cmd/window runs it with -tour, and its tests run it without a window.
//
// It shows what a game writes to live in a generated world, and no more:
//
//   - one entity with worlds.terrain, whose seed is the whole world;
//   - worlds.terrain_focus on the character, so there is ground under it;
//   - a nav grid baked from the same heights, for the route.
//
// The route follows from the terrain, so it is made once at the start. What
// changes as the character walks is a [Progress], a resource that
// checkpoints and the state hash cover. A run in a window, one without and
// one restored halfway therefore end with the same hash.
package tour

import (
	"cmp"
	"fmt"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/core/contracts/physics"
	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/core/exact"
	nav "github.com/trogonengine/navigation"
	"github.com/trogonengine/procedural"
	"github.com/trogonengine/render/testscene"
	"github.com/trogonengine/worlds"
	"github.com/trogonengine/worlds/terrain"
)

// WorldName is the play world the game creates and runs in.
const WorldName = "play:tour"

// Tuning.
const (
	speed    = 5    // m/s
	gravity  = 20   // m/s²
	arrive   = 0.25 // m: this close to a waypoint is there
	turnRate = 6    // rad/s
	maxStep  = 40   // cm between neighbouring cells, the limit the roads are made with
	wade     = 40   // cm of water

	charLayer = 1 << 1 // the character's layer
)

// Progress is how far the character got.
type Progress struct {
	Next    int     // the waypoint it walks to
	Visited int     // landmarks reached after the hub
	Yaw     float32 // which way the character and the camera look
}

// waypoint is a place on the route; landmark marks the end of a leg.
type waypoint struct {
	x, z     float32
	landmark bool
}

// Plugin is the game.
type Plugin struct {
	core.BasePlugin
	cfg   Config
	route []waypoint
	names []string
	end   core.StateHashRecord
	ended bool
}

// Config says which world to walk.
type Config struct {
	Seed uint64
	// Done, if not nil, is called once with the [Plugin.Result].
	Done func(core.StateHashRecord)
}

// New returns the game.
func New(cfg Config) *Plugin { return &Plugin{cfg: cfg} }

// Terrain returns the configuration of the terrain plugin the game needs:
// its trees are drawn as posts and are solid.
func Terrain() terrain.Config {
	c := terrain.DefaultConfig()
	c.World = WorldName
	trunk := physics.DefaultCollider()
	trunk.Center, trunk.HalfExtents = mgl32.Vec3{0, 1, 0}, mgl32.Vec3{0.25, 1, 0.25}
	c.Props = map[string]terrain.Prop{"tree": {Mesh: testscene.MeshGUID(testscene.ShapeSphere).UUID(), Collider: &trunk}}
	return c
}

// ID implements [core.Plugin].
func (*Plugin) ID() string { return "example.tour" }

// Requires implements [core.Plugin].
func (*Plugin) Requires() []core.Capability {
	return []core.Capability{world.Capability, physics.Capability, gfx.CapRenderer}
}

// Landmarks names the landmarks in the order they are visited.
func (p *Plugin) Landmarks() []string { return p.names }

// Done reports whether the character reached the last landmark.
func (p *Plugin) Done(w *core.World) bool {
	at, ok := w.Resource[*Progress]()
	return ok && at.Next == len(p.route)
}

// Result returns the tick on which the character reached the last landmark
// and the state hash at the end of it, once it has. It is what runs compare.
func (p *Plugin) Result() (core.StateHashRecord, bool) { return p.end, p.ended }

// CharacterID is the stable ID of the character.
func CharacterID() uuid.UUID { return id(1) }

func id(n int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("0193a000-0000-7000-8000-%012x", 0x3000+n))
}

// Build adds the systems.
func (p *Plugin) Build(app *core.App) error {
	systems, ok := app.Resource[world.Systems]()
	if !ok {
		return fmt.Errorf("tour: no world.Systems resource")
	}
	if err := systems.AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{
			Name:   "example.tour.walk",
			After:  []string{"world.propagate"},
			Before: []string{physics.SystemStep},
			Reads:  core.Types(core.T[world.Transform]()),
			Writes: core.Types(core.T[physics.CharacterBody]()),
		},
		Run: p.walk,
	}); err != nil {
		return err
	}
	return systems.AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{
			Name:   "example.tour.follow",
			After:  []string{physics.SystemStep},
			Before: []string{"world.flush"},
			Writes: core.Types(core.T[world.Transform](), core.T[world.GlobalTransform]()),
		},
		Run: p.follow,
	})
}

// Init creates the world, plans the route and puts the character at the hub.
func (p *Plugin) Init(app *core.App) error {
	w, err := app.CreateWorld(core.WorldConfig{Name: WorldName, Mode: core.WorldPlay})
	if err != nil {
		return err
	}
	at := &Progress{}
	w.SetCheckpointResource[*Progress](at, func() (func() error, error) {
		saved := *at
		return func() error { *at = saved; return nil }, nil
	})
	if err := w.AddStateHashSource(p.ID(), func(h *core.StateHasher) {
		h.Int64(int64(at.Next))
		h.Int64(int64(at.Visited))
		h.Float32(at.Yaw)
	}); err != nil {
		return err
	}

	every := w.StateHashInterval()
	w.OnStateHash(func(r core.StateHashRecord) {
		if !p.ended && p.Done(w) {
			p.end, p.ended = r, true
			w.SetStateHashInterval(cmp.Or(every, -1))
			if p.cfg.Done != nil {
				p.cfg.Done(r)
			}
		}
	})

	s, ok := world.StoreOf(w)
	if !ok {
		return fmt.Errorf("tour: world %q has no store", WorldName)
	}
	land, err := spawn[terrain.Terrain](s, id(0), terrain.TerrainComponentID)
	if err != nil {
		return err
	}
	land.Seed = p.cfg.Seed
	m, _ := terrain.Of(w)
	roads, ok := m.Network()
	if !ok {
		return fmt.Errorf("tour: no roads: %w", m.Err())
	}
	if err := p.plan(roads); err != nil {
		return fmt.Errorf("tour: seed %d: %w", p.cfg.Seed, err)
	}
	x, z := p.route[0].x, p.route[0].z
	y, _ := m.Height(x, z)
	return p.people(s, mgl32.Vec3{x, y, z})
}

// plan makes the route: from the hub to the landmarks, one after another.
func (p *Plugin) plan(roads *worlds.Network) error {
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
		return err
	}
	hub, ok := roads.Landmark(worlds.HubName)
	if !ok {
		return fmt.Errorf("no hub")
	}
	from := cell(hub.Cell.X, hub.Cell.Z)
	for _, l := range roads.Landmarks {
		if l.Name == worlds.HubName {
			continue
		}
		to := cell(l.Cell.X, l.Cell.Z)
		path := grid.Find(from, to)
		if path.Partial {
			return fmt.Errorf("no way to %s: %s", l.Name, path.Failure.Reason)
		}
		trail, err := grid.Smooth(path, nav.Profile{}, from.Center(), to.Center())
		if err != nil {
			return err
		}
		if len(p.route) > 0 {
			trail.Points = trail.Points[1:] // where the last leg ended
		}
		for _, q := range trail.Points {
			p.route = append(p.route, waypoint{x: float32(q.X) + float32(r.MinX), z: float32(q.Z) + float32(r.MinZ)})
		}
		p.route[len(p.route)-1].landmark = true
		p.names = append(p.names, l.Name)
		from = to
	}
	return nil
}

// people spawns the character at the hub, what it is drawn as, the camera
// and the sun.
func (p *Plugin) people(s world.Store, hub mgl32.Vec3) error {
	for _, v := range []struct {
		n     int
		shape testscene.Shape
		size  mgl32.Vec3
		color mgl32.Vec4
	}{
		{2, testscene.ShapeSphere, mgl32.Vec3{0.32, 0.9, 0.32}, mgl32.Vec4{1, 0.5, 0.1, 1}},   // the body
		{3, testscene.ShapeCube, mgl32.Vec3{0.16, 0.06, 0.06}, mgl32.Vec4{0.1, 0.12, 0.2, 1}}, // a visor, to see where it looks
	} {
		m, err := spawn[gfx.MeshInstance](s, id(v.n), gfx.MeshInstanceComponentID)
		if err != nil {
			return err
		}
		m.Mesh, m.Color = testscene.MeshGUID(v.shape).UUID(), v.color
		place(s, id(v.n), world.Transform{Position: hub, Rotation: mgl32.QuatIdent(), Scale: v.size})
	}
	body, err := spawn[physics.CharacterBody](s, CharacterID(), physics.CharacterBodyComponentID)
	if err != nil {
		return err
	}
	body.Layer = charLayer
	hero, _ := s.Lookup(CharacterID())
	if _, err := s.Add(hero, terrain.FocusComponentID); err != nil {
		return err
	}
	place(s, CharacterID(), world.Transform{Position: hub, Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}})

	camera, err := spawn[gfx.Camera](s, id(4), gfx.CameraComponentID)
	if err != nil {
		return err
	}
	camera.FovY, camera.Near, camera.Clear = mgl32.DegToRad(60), 0.1, mgl32.Vec4{0.45, 0.62, 0.8, 1}
	place(s, id(4), world.Transform{Position: hub.Add(mgl32.Vec3{0, 3, 6}), Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}})
	sun, err := spawn[gfx.Sun](s, id(5), gfx.SunComponentID)
	if err != nil {
		return err
	}
	light := testscene.Sun()
	sun.Color, sun.Ambient, sun.Shadows = light.Color, light.Ambient, true
	place(s, id(5), world.Transform{Rotation: look(light.Direction), Scale: mgl32.Vec3{1, 1, 1}})
	return nil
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

// walk heads for the next waypoint, before physics moves the character.
func (p *Plugin) walk(ctx *core.SystemCtx, w *core.World, s world.Store) {
	at, ok := w.Resource[*Progress]()
	hero, alive := s.Lookup(CharacterID())
	if !ok || !alive {
		return
	}
	t, b := world.Read[world.Transform](ctx, s).Get(hero), world.Write[physics.CharacterBody](ctx, s).Get(hero)
	dt := 1 / float32(max(ctx.Time().TickRate, 1))
	b.Velocity = mgl32.Vec3{0, b.Velocity[1] - float32(gravity*dt), 0}
	for ; at.Next < len(p.route); at.Next++ {
		to := p.route[at.Next]
		dx, dz := to.x-t.Position[0], to.z-t.Position[2]
		d := float32(math.Sqrt(float64(float32(dx*dx) + float32(dz*dz))))
		if d > arrive {
			v := min(speed, d/dt) // the last step stops at the waypoint
			b.Velocity[0], b.Velocity[2] = float32(dx/d)*v, float32(dz/d)*v
			return
		}
		if to.landmark {
			at.Visited++
		}
	}
}

// follow turns the character towards where it walks and puts its visuals
// and the camera in place, after physics moved it.
func (p *Plugin) follow(ctx *core.SystemCtx, w *core.World, s world.Store) {
	at, ok := w.Resource[*Progress]()
	hero, alive := s.Lookup(CharacterID())
	if !ok || !alive {
		return
	}
	local, global := world.Write[world.Transform](ctx, s), world.Write[world.GlobalTransform](ctx, s)
	feet := local.Get(hero).Position
	if at.Next < len(p.route) {
		to := p.route[at.Next]
		want := float32(exact.Atan2(float64(to.x-feet[0]), float64(to.z-feet[2])))
		turn := float32(math.Remainder(float64(want-at.Yaw), 2*math.Pi))
		step := turnRate / float32(max(ctx.Time().TickRate, 1))
		at.Yaw += min(max(turn, -step), step)
	}
	face := heading(float64(at.Yaw))
	from := func(pos mgl32.Vec3) mgl32.Vec3 { // ahead of the feet
		return world.Compose(world.GlobalTransform{Position: feet, Rotation: face, Scale: mgl32.Vec3{1, 1, 1}}, world.Transform{Position: pos}).Position
	}
	set := func(n int, pos mgl32.Vec3, rot mgl32.Quat) {
		if e, ok := s.Lookup(id(n)); ok {
			t := local.Get(e)
			t.Position, t.Rotation = pos, rot
			*global.Get(e) = world.GlobalTransform{Position: pos, Rotation: rot, Scale: t.Scale}
		}
	}
	set(1, feet, face)
	set(2, feet.Add(mgl32.Vec3{0, 0.9, 0}), face)
	set(3, from(mgl32.Vec3{0, 1.45, 0.27}), face)

	// The camera stands behind, never under the ground.
	eye := from(mgl32.Vec3{0, 3.2, -7})
	if m, ok := terrain.Of(w); ok {
		if h, ok := m.Height(eye[0], eye[2]); ok {
			eye[1] = max(eye[1], h+1)
		}
	}
	if at.Next == len(p.route) && !p.ended {
		w.SetStateHashInterval(1) // hash this tick, its state is the result
	}
	set(4, eye, look(feet.Add(mgl32.Vec3{0, 1.2, 0}).Sub(eye)))
}

// heading is the turn by yaw radians about the vertical. Like all that the
// state hash sees, it has the same bits on every processor.
func heading(yaw float64) mgl32.Quat {
	sin, cos := exact.Sincos(yaw / 2)
	return mgl32.Quat{W: float32(cos), V: mgl32.Vec3{0, float32(sin), 0}}
}

// look is the rotation of a camera or a light that faces along d, upright.
func look(d mgl32.Vec3) mgl32.Quat {
	x, y, z := float64(d[0]), float64(d[1]), float64(d[2])
	turn := heading(exact.Atan2(-x, -z))
	sin, cos := exact.Sincos(exact.Atan2(y, exact.Hypot(x, z)) / 2)
	up := mgl32.Quat{W: float32(cos), V: mgl32.Vec3{float32(sin), 0, 0}}
	return world.Compose(world.GlobalTransform{Rotation: turn}, world.Transform{Rotation: up}).Rotation
}
