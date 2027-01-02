// Package tour is a small game on generated terrain: a character walks from
// the hub of the roads to every landmark, by itself, followed by a camera.
// cmd/window runs it with -tour, and its tests run it without a window.
//
// It shows what a game writes to live in a generated world, and no more:
//
//   - one entity with worlds.terrain, whose seed is the whole world;
//   - worlds.terrain_focus on the character, so there is ground under it;
//   - independent cache requests for the path and next landmark;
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

	"github.com/trogonengine/trogon/environment/procedural"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/exact"
)

// WorldName is the play world the game creates and runs in.
const WorldName = "play:tour"

// Tuning.
const (
	speed    = 5    // m/s
	gravity  = 20   // m/s²
	arrive   = 0.25 // m: this close to a waypoint is there
	turnRate = 6    // rad/s
)

// Progress is how far the character got.
type Progress struct {
	Next    int     // the waypoint it walks to
	Visited int     // landmarks reached after the hub
	Yaw     float32 // which way the character and the camera look
}

// Plugin is the game.
type Plugin struct {
	core.BasePlugin
	cfg                 Config
	route               []Waypoint
	patches, goals      []procedural.Cell
	playerID, missionID uuid.UUID
	names               []string
	end                 core.StateHashRecord
	ended               bool
}

// Config says which world to walk.
type Config struct {
	Seed     uint64
	Crossing bool // walk both levels of CrossingTerrain
	// Done, if not nil, is called once with the [Plugin.Result].
	Done func(core.StateHashRecord)
}

// NewPlugin returns the game.
func NewPlugin(cfg Config) *Plugin { return &Plugin{cfg: cfg} }

// Terrain returns the configuration of the terrain plugin the game needs:
// its trees are solid. They are drawn with [Assets].
func Terrain() terrain.Config {
	c := terrain.DefaultConfig()
	c.World = WorldName
	trunk := physics.DefaultCollider()
	trunk.Center, trunk.HalfExtents = mgl32.Vec3{0, 1, 0}, mgl32.Vec3{0.25, 1, 0.25}
	c.Props = map[string]terrain.Prop{"tree": {Mesh: treeAsset(treeMesh).UUID(), Collider: &trunk}}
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

func hero() Person { return Person{Body: id(1), Torso: id(2), Visor: id(3), Camera: id(4)} }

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
			Before: []string{terrain.SystemGround, physics.SystemStep},
			Reads:  core.Types(core.T[world.Transform](), core.T[terrain.Terrain]()),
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
			// The camera casts through the world's physics.Space, which
			// no system declares; its queries share scratch.
			Alone: true,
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
	var m *terrain.Map
	if p.cfg.Crossing {
		m, err = p.crossing(w, s)
		if err != nil {
			return err
		}
	} else {
		land, roads, err := Land(w, s, id(0), p.cfg.Seed)
		if err != nil {
			return err
		}
		m = land
		if p.route, p.names, err = Route(roads); err != nil {
			return fmt.Errorf("tour: seed %d: %w", p.cfg.Seed, err)
		}
	}
	p.playerID, p.missionID = CharacterID(), id(6)
	for _, point := range p.route {
		c, ok := m.PatchCell(point.X, point.Z)
		if !ok {
			return fmt.Errorf("tour: waypoint outside terrain")
		}
		p.patches = append(p.patches, c)
		if point.Landmark {
			p.goals = append(p.goals, c)
		}
	}
	x, z := p.route[0].X, p.route[0].Z
	y, _ := m.Height(x, z)
	hub := mgl32.Vec3{x, y, z}
	if err := hero().Spawn(s, hub, hub.Add(mgl32.Vec3{0, 3, 6}), mgl32.Vec4{1, 0.5, 0.1, 1}); err != nil {
		return err
	}
	return Daylight(s, id(5))
}

// walk heads for the next waypoint, before physics moves the character.
func (p *Plugin) walk(ctx *core.SystemCtx, w *core.World, s world.Store) {
	at, ok := w.Resource[*Progress]()
	body, alive := s.Lookup(p.playerID)
	if !ok {
		return
	}
	if !alive {
		if m, found := terrain.Of(w); found {
			m.ReleasePatches(p.playerID)
			m.ReleasePatches(p.missionID)
		}
		return
	}
	// Submit the next path and destination after advancing Progress.
	// Replaying a checkpoint reissues the same hints from restored state.
	defer p.prefetch(w, at)
	t, b := world.Read[world.Transform](ctx, s).Get(body), world.Write[physics.CharacterBody](ctx, s).Get(body)
	dt := 1 / float32(max(ctx.Time().TickRate, 1))
	b.Velocity = mgl32.Vec3{0, b.Velocity[1] - float32(gravity*dt), 0}
	for ; at.Next < len(p.route); at.Next++ {
		to := p.route[at.Next]
		dx, dz := to.X-t.Position[0], to.Z-t.Position[2]
		d := float32(math.Sqrt(float64(float32(dx*dx) + float32(dz*dz))))
		if d > arrive {
			v := min(speed, d/dt) // the last step stops at the waypoint
			b.Velocity[0], b.Velocity[2] = float32(dx/d)*v, float32(dz/d)*v
			return
		}
		if to.Landmark {
			at.Visited++
		}
	}
}

// Physics uses the character focus regardless of how much space is left
// for lookahead. Cached samples never decide movement or landmark visits.
func (p *Plugin) prefetch(w *core.World, at *Progress) {
	m, ok := terrain.Of(w)
	if !ok {
		return
	}
	path := p.patches[at.Next:min(at.Next+8, len(p.patches))]
	next := p.goals[at.Visited:min(at.Visited+1, len(p.goals))]
	if err := m.RequestPatches(p.playerID, terrain.PlayerPath, path); err != nil {
		m.ReleasePatches(p.playerID)
	}
	if err := m.RequestPatches(p.missionID, terrain.Mission, next); err != nil {
		m.ReleasePatches(p.missionID)
	}
}

// follow turns the character towards where it walks and puts its visuals
// and the camera in place, after physics moved it.
func (p *Plugin) follow(ctx *core.SystemCtx, w *core.World, s world.Store) {
	at, ok := w.Resource[*Progress]()
	body, alive := s.Lookup(p.playerID)
	if !ok || !alive {
		return
	}
	local, global := world.Write[world.Transform](ctx, s), world.Write[world.GlobalTransform](ctx, s)
	feet := local.Get(body).Position
	if at.Next < len(p.route) {
		to := p.route[at.Next]
		want := float32(exact.Atan2(float64(to.X-feet[0]), float64(to.Z-feet[2])))
		turn := float32(math.Remainder(float64(want-at.Yaw), 2*math.Pi))
		step := turnRate / float32(max(ctx.Time().TickRate, 1))
		at.Yaw += min(max(turn, -step), step)
	}
	hero().Pose(w, s, local, global, at.Yaw)
	if p.cfg.Crossing {
		camera, ok := s.Lookup(hero().Camera)
		if sp, yes := physics.SpaceOf(w); ok && yes {
			eye := local.Get(camera)
			eye.Position = clippedEye(sp, feet, eye.Position)
			global.Get(camera).Position = eye.Position
		}
	}
	if at.Next == len(p.route) && !p.ended {
		w.SetStateHashInterval(1) // hash this tick, its state is the result
	}
}
