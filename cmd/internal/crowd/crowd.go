// Package crowd puts people on the roads of a generated world, the
// same that package tour walks alone. They go from landmark to landmark for
// ever. At a fixed tick one of them stops, turns to the camera and says a
// line in a close-up, then walks on. cmd/window runs it with -crowd, and its
// tests run it without a window.
//
// There is no file behind it: package person makes the people and package
// speech the line. What it shows is how the parts of the engine fit together
// for a crowd:
//
//   - nav.Crowd steers everybody around everybody else;
//   - a [Walker] turns the way covered into steps, with feet that stay where
//     they are put;
//   - characters.character entities, from package presence, wear the skins and
//     say the line: lips, gaze and blinks come from a script;
//   - package anim makes poses from that, fitted to the slope.
//
// The first two are the simulation: checkpoints and the state hash cover
// them, and they come out the same on every processor. Poses follow from them
// and are only ever drawn, so nothing has to remember them.
package crowd

import (
	"cmp"
	"encoding/binary"
	"fmt"
	"log/slog"
	"math"
	"math/rand/v2"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/characters"
	"github.com/trogonengine/trogon/actors/characters/presence"
	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
	"github.com/trogonengine/trogon/cmd/internal/crowd/speech"
	"github.com/trogonengine/trogon/cmd/internal/tour"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/graphics/render/testscene"
	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// WorldName is the play world the game creates and runs in.
const WorldName = "play:crowd"

const (
	// People is the default number of walkers.
	People = 100
	// SpeakAt is the tick at which one of them begins to stop.
	SpeakAt = 600

	radius = .3  // m, of a person towards others
	after  = 240 // ticks from the end of the line to the result

	scriptSay = "greeting"
	idlers    = 5 // scripts for those who only walk
)

// State is all that changes: a resource that checkpoints and the state hash
// cover.
type State struct {
	Tick    uint64
	Agents  []nav.Agent // of everybody, and at the end of the camera
	Walkers []Walker
	Trips   []uint32 // ways begun
	Scene   Scene
}

// Config says which world to walk.
type Config struct {
	Seed uint64
	// Count is the number of walkers. Zero selects People.
	Count int
	// Workers limits steering parallelism. Zero uses the engine default.
	Workers int
	// People come from [person.Make].
	People *person.People
	// Done, if not nil, is called once with the [Plugin.Result].
	Done func(core.StateHashRecord)
}

// Plugin is the game.
type Plugin struct {
	core.BasePlugin
	cfg    Config
	line   speech.Line
	places *places
	crowd  *nav.Crowd
	poser  *person.Poser
	toSun  float64                 // the direction to the sun
	pose   []world.GlobalTransform // scratch
	end    core.StateHashRecord
	ended  bool
}

// Allow 15 mm per person for braking between simulation ticks.
func steering() nav.CrowdConfig { return nav.CrowdConfig{Padding: .015} }

// NewPlugin returns the game.
func NewPlugin(cfg Config) *Plugin {
	sun := testscene.Sun().Direction
	return &Plugin{cfg: cfg, line: speech.Greeting(), toSun: atan2(-float64(sun[0]), -float64(sun[2]))}
}

// Terrain returns the configuration of the terrain plugin the game needs.
// Nobody leaves the roads, so its trees need no colliders.
func Terrain() terrain.Config {
	c := tour.Terrain()
	c.World = WorldName
	for k, p := range c.Props {
		p.Collider = nil
		c.Props[k] = p
	}
	return c
}

// Characters returns the configuration of the presence plugin the game needs.
func Characters(people *person.People) presence.Config {
	c := people.Config()
	c.World = WorldName
	// Use the full frame joint budget for the chosen crowd size. Only
	// identical distant poses can share a palette.
	c.Crowd = presence.CrowdLOD{
		ShareBelow:   12,
		MaxPoseTicks: 6,
	}
	c.DrawAfter = append(c.DrawAfter, terrain.SystemDraw)
	c.Scripts = map[string]characters.Script{scriptSay: speech.Greeting().Script(listener())}
	for i := range idlers {
		c.Scripts[idle(i)] = speech.Idle(i)
	}
	return c
}

func idle(i int) string { return fmt.Sprintf("idle.%d", i) }

// ID implements [core.Plugin].
func (*Plugin) ID() string { return "example.crowd" }

// Requires implements [core.Plugin].
func (*Plugin) Requires() []core.Capability {
	return []core.Capability{world.Capability, gfx.CapRenderer}
}

// Result returns the tick some seconds after the speaker walked on and the
// state hash at the end of it. It is what runs compare.
func (p *Plugin) Result() (core.StateHashRecord, bool) { return p.end, p.ended }

func id(n int) uuid.UUID {
	// Walk and draw look these up for every person on every tick.
	id := uuid.UUID{0x01, 0x93, 0xa0, 0x00, 0, 0, 0x70, 0}
	binary.BigEndian.PutUint64(id[8:], 0x8000000000006000+uint64(n))
	return id
}

// PersonID is the stable ID of a person in the crowd. The first is the
// one who speaks.
func PersonID(i int) uuid.UUID { return id(0x100 + i) }

// CameraID is the stable ID of the camera.
func CameraID() uuid.UUID { return id(2) }

// size is how large a person is.
func size(i int) float64 {
	if i == speaker {
		return 1
	}
	return .93 + float64(.12*float64(i*37%People)/People)
}

// Build adds the systems.
func (p *Plugin) Build(app *core.App) error {
	systems, ok := app.Resource[world.Systems]()
	if !ok {
		return fmt.Errorf("crowd: no world.Systems resource")
	}
	if err := systems.AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{
			Name:      "example.crowd.walk",
			Before:    []string{presence.SystemPerform, "world.propagate", "world.flush"},
			Reads:     core.Types(core.T[terrain.Terrain]()),
			Writes:    core.Types(core.T[world.Transform](), core.T[presence.Character](), core.T[gfx.Camera]()),
			WritesRes: core.Types(core.T[*world.CommandBuffer]()),
		},
		Run: p.walk,
	}); err != nil {
		return err
	}
	return systems.AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{
			Name:   "example.crowd.pose",
			After:  []string{"world.propagate", presence.SystemPerform, terrain.SystemGround},
			Before: []string{"world.flush"},
			Reads:  core.Types(core.T[terrain.Terrain](), core.T[world.Transform](), core.T[presence.Character]()),
			Writes: core.Types(core.T[world.GlobalTransform]()),
		},
		Run: p.draw,
	})
}

// Init creates the world and puts everybody on the roads.
func (p *Plugin) Init(app *core.App) error {
	if p.cfg.People == nil {
		return fmt.Errorf("crowd: no people")
	}
	if len(p.cfg.People.Rig.Joints) == 0 {
		return fmt.Errorf("crowd: empty character rig")
	}
	if limit := gfx.MaxFrameJoints / len(p.cfg.People.Rig.Joints); p.cfg.Count < 0 || cmp.Or(p.cfg.Count, People) > limit {
		return fmt.Errorf("crowd: %d walkers requested, the frame joint budget allows 1 to %d", p.cfg.Count, limit)
	}
	var err error
	if p.poser, err = p.cfg.People.Poser(); err != nil {
		return err
	}
	w, err := app.CreateWorld(core.WorldConfig{Name: WorldName, Mode: core.WorldPlay})
	if err != nil {
		return err
	}
	s, ok := world.StoreOf(w)
	if !ok {
		return fmt.Errorf("crowd: world %q has no store", WorldName)
	}
	ground, roads, err := tour.Land(w, s, id(0), p.cfg.Seed)
	if err != nil {
		return err
	}
	if p.places, err = newPlaces(roads); err != nil {
		return fmt.Errorf("crowd: seed %d: %w", p.cfg.Seed, err)
	}
	at, err := p.begin()
	if err != nil {
		return fmt.Errorf("crowd: seed %d: %w", p.cfg.Seed, err)
	}
	cfg := steering()
	// Leave at least 32 walkers per lane and keep small crowds inline.
	workers := p.cfg.Workers
	if workers <= 0 {
		workers = core.DefaultWorkers()
	}
	if workers = min(workers, len(at.Walkers)/32); workers > 1 {
		group, err := app.NewTaskGroup(p.ID(), nil)
		if err != nil {
			return err
		}
		if cfg.Pool, err = core.NewPool(group, workers); err != nil {
			return err
		}
	}
	if p.crowd, err = nav.NewCrowd(cfg); err != nil {
		return err
	}
	at.Scene.aim(p, at, ground, 0)
	if err := p.populate(s, at, ground); err != nil {
		return err
	}
	w.SetDerivedResource[*joints](&joints{})
	w.SetCheckpointResource[*State](at, func() (func() error, error) {
		saved := at.clone()
		return func() error { *at = *saved.clone(); return nil }, nil
	})
	if err := w.AddStateHashSource(p.ID(), at.hash); err != nil {
		return err
	}
	every := w.StateHashInterval()
	w.OnStateHash(func(r core.StateHashRecord) {
		if !p.ended && at.Scene.Act == ActOver && at.Scene.Since == 0 {
			p.end, p.ended = r, true
			w.SetStateHashInterval(cmp.Or(every, -1))
			if p.cfg.Done != nil {
				p.cfg.Done(r)
			}
		}
	})
	return nil
}

// begin is the state at the start: everybody on the roads, on their way.
func (p *Plugin) begin() (*State, error) {
	n := cmp.Or(p.cfg.Count, People)
	dice := rand.New(rand.NewPCG(p.cfg.Seed, 0))
	starts, err := p.places.starts(n, dice)
	if err != nil {
		return nil, err
	}
	at := &State{Agents: make([]nav.Agent, 0, n+1), Walkers: make([]Walker, n), Trips: make([]uint32, n)}
	for i, from := range starts {
		a := nav.Agent{ID: PersonID(i), Position: from, Radius: radius, MaxSpeed: pace(i), Acceleration: 5}
		at.Agents = append(at.Agents, a)
		if err := p.send(at, i); err != nil {
			return nil, err
		}
		g := &at.Walkers[i]
		if way := at.Agents[i].Route.Points; len(way) > 1 {
			g.Yaw = heading(from, way[1])
		}
		g.Part = dice.Float64()
		g.stand(from, size(i))
	}
	at.Agents = append(at.Agents, nav.Agent{ID: CameraID(), Radius: guardRadius, Acceleration: 1})
	at.Scene.Yaw = at.Walkers[speaker].Yaw
	return at, nil
}

// pace is how fast a person walks, in m/s.
func pace(i int) float64 {
	if i == speaker {
		return 1.3
	}
	return 1.05 + float64(.42*float64(i*61%People)/People)
}

// send starts a person on the way to another landmark. Where to follows from
// the seed, the person and how many ways it went.
func (p *Plugin) send(at *State, i int) error {
	trip := at.Trips[i] + 1
	t, err := p.places.trail(at.Agents[i].Position, rand.New(rand.NewPCG(p.cfg.Seed, uint64(i+1)<<32|uint64(trip))))
	if err != nil {
		return err
	}
	at.Trips[i] = trip
	at.Agents[i].Follow(t)
	return nil
}

// populate spawns everything.
func (p *Plugin) populate(s world.Store, at *State, ground *terrain.Map) error {
	if err := tour.Daylight(s, id(1)); err != nil {
		return err
	}
	if sun, ok := s.Lookup(id(1)); ok { // the sky lights faces more than rocks
		s.Get(sun, gfx.SunComponentID).(*gfx.Sun).Ambient *= 1.6
	}
	names := p.cfg.People.Names()
	for i := range at.Walkers {
		e, err := s.Spawn(PersonID(i))
		if err != nil {
			return err
		}
		if _, err := s.Add(e, world.TransformComponentID); err != nil {
			return err
		}
		*s.Get(e, world.TransformComponentID).(*world.Transform) = p.stands(at, ground, i)
		c, err := s.Add(e, presence.CharacterComponentID)
		if err != nil {
			return err
		}
		ch := c.(*presence.Character)
		ch.Preset, ch.Script = core.MustText(names[i%len(names)]), core.MustText(idle(i%idlers))
		ch.Playing, ch.Loop, ch.Cursor = true, true, uint64(i*97%900)
	}
	e, err := s.Spawn(CameraID())
	if err != nil {
		return err
	}
	if _, err := s.Add(e, world.TransformComponentID); err != nil {
		return err
	}
	*s.Get(e, world.TransformComponentID).(*world.Transform) = at.Scene.camera()
	c, err := s.Add(e, gfx.CameraComponentID)
	if err != nil {
		return err
	}
	cam := c.(*gfx.Camera)
	cam.FovY, cam.Near, cam.Clear = at.Scene.fov(), .1, mgl32.Vec4{.45, .62, .8, 1}
	return nil
}

// stands is the transform of a person.
func (p *Plugin) stands(at *State, ground *terrain.Map, i int) world.Transform {
	x, z := p.places.world(at.Agents[i].Position)
	y, _ := ground.Height(x, z)
	s := float32(size(i))
	return world.Transform{Position: mgl32.Vec3{x, y, z}, Rotation: tour.Heading(at.Walkers[i].Yaw), Scale: mgl32.Vec3{s, s, s}}
}

// walk moves everybody on by a tick.
func (p *Plugin) walk(ctx *core.SystemCtx, w *core.World, s world.Store) {
	at, ok := w.Resource[*State]()
	ground, has := terrain.Of(w)
	if !ok || !has {
		return
	}
	dt := 1 / float64(max(ctx.Time().TickRate, 1))
	at.Tick++
	chars := world.Write[presence.Character](ctx, s)
	p.direct(ctx, w, s, at, ground, chars, dt)

	on := at.Agents
	if !at.Scene.Guard {
		on = on[:len(at.Walkers)]
	}
	if err := p.crowd.Step(p.places.grid, dt, on); err != nil {
		slog.Error("the crowd stands still", "err", err)
		return
	}
	local := world.Write[world.Transform](ctx, s)
	for i := range at.Walkers {
		a, g := &at.Agents[i], &at.Walkers[i]
		a.Advance(dt)
		face := math.NaN()
		if i == speaker {
			face = at.Scene.face()
		}
		g.step(dt, a.Position, a.Velocity, face, size(i))
		if err := p.continueTrip(at, i, dt); err != nil {
			p.complain(i, err)
		}
		if e, ok := s.Lookup(PersonID(i)); ok {
			*local.Get(e) = p.stands(at, ground, i)
		}
	}
	at.Scene.aim(p, at, ground, dt)
	if e, ok := s.Lookup(CameraID()); ok {
		*local.Get(e) = at.Scene.camera()
		world.Write[gfx.Camera](ctx, s).Get(e).FovY = at.Scene.fov()
	}
	if at.Scene.Act == ActOver && at.Scene.Since == 0 {
		w.SetStateHashInterval(1) // hash this tick, its state is the result
	}
}

// continueTrip retries a blocked walk every four seconds. A queued person
// keeps its place while the exit remains open.
func (p *Plugin) continueTrip(at *State, i int, dt float64) error {
	a := &at.Agents[i]
	switch {
	case a.State == nav.Arrived:
		return p.send(at, i)
	case a.State == nav.Stuck || a.Waiting > 0:
		held := max(a.Stalled, a.Waiting)
		if int(held/4) > int((held-dt)/4) {
			return p.recoverRoute(at, i)
		}
	}
	return nil
}

// complain says that a person has nowhere to go.
func (*Plugin) complain(i int, err error) { slog.Error("somebody stays", "person", i, "err", err) }

func heading(from, to nav.Point) float64 { return atan2(to.X-from.X, to.Z-from.Z) }

func (at *State) clone() *State {
	c := *at
	c.Agents = append([]nav.Agent(nil), at.Agents...) // routes are shared, nobody writes them
	c.Walkers = append([]Walker(nil), at.Walkers...)
	c.Trips = append([]uint32(nil), at.Trips...)
	return &c
}

func (at *State) hash(h *core.StateHasher) {
	h.Uint64(at.Tick)
	for i := range at.Agents {
		a := &at.Agents[i]
		for _, v := range []float64{a.Position.X, a.Position.Z, a.Velocity.X, a.Velocity.Z, a.MaxSpeed, a.Nearest, a.Stalled, a.Waiting} {
			h.Float64(v)
		}
		// Replanning can change a trail without changing the trip number.
		h.Uint64(uint64(len(a.Route.Points)))
		for _, p := range a.Route.Points {
			h.Float64(p.X)
			h.Float64(p.Z)
		}
		h.Uint64(uint64(len(a.Route.SingleFile)))
		for _, n := range a.Route.SingleFile {
			h.Int64(int64(n))
		}
		h.Int64(int64(a.Next))
		h.Uint64(uint64(a.State))
		h.Uint64(uint64(a.Batch))
	}
	for i := range at.Walkers {
		at.Walkers[i].hash(h)
		h.Uint64(uint64(at.Trips[i]))
	}
	at.Scene.hash(h)
}
