// Package together is a game for several people: they walk in one generated
// world, each on a machine of their own. It is the exit test of M10.
//
// Every machine simulates the whole world. [Plugin] is that simulation, which
// takes nothing but the commands of a [rollback.Session], and [Plugin.Join]
// connects it to the others.
package together

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/cmd/internal/tour"
	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/exact"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/scenerender"
	"github.com/trogonengine/trogon/network/netcode"
	"github.com/trogonengine/trogon/network/netcode/online"
	"github.com/trogonengine/trogon/network/netcode/rollback"
)

// WorldName is the play world the game creates and runs in.
const WorldName = "play:together"

// MaxPlayers is the most people in one world.
const MaxPlayers = 8

// Tuning.
const (
	speed   = 5  // m/s
	gravity = 20 // m/s²
	apart   = 1  // m between the players at the start

	delay = 2 // ticks before a command takes effect

	// history is how many ticks the host keeps for those who join: 4.8 hours,
	// the most there is. Who comes later than that is refused, because the
	// world cannot be saved for them. It takes the host some tens of MB.
	history = 1 << 20
)

// Command is what one player does in one tick.
type Command struct {
	Forward, Side int8   // how fast, of 127; to the left is negative
	Turn          uint16 // where the player looks, 65536 for a full turn
}

// Append appends the command as it travels.
func (c Command) Append(b []byte) []byte {
	return binary.BigEndian.AppendUint16(append(b, byte(c.Forward), byte(c.Side)), c.Turn)
}

// parse reads a command. A player that gives none, or sends nonsense, stands
// still.
func parse(b []byte) (c Command, ok bool) {
	if len(b) != 4 {
		return Command{}, false
	}
	return Command{Forward: int8(b[0]), Side: int8(b[1]), Turn: binary.BigEndian.Uint16(b[2:])}, true
}

// turn returns yaw, in radians, as a Command has it.
func turn(yaw float64) uint16 { return uint16(int64(math.Round(yaw / (2 * math.Pi) * 65536))) }

// state is what the simulation keeps beside the components.
type state struct {
	yaw [MaxPlayers]float32
}

// Config says who plays where.
type Config struct {
	Seed    uint64
	Players int
}

// Plugin is the simulation.
type Plugin struct {
	core.BasePlugin
	cfg   Config
	app   *core.App
	w     *core.World
	route []tour.Waypoint

	local int
	views [MaxPlayers]presentation // corrections stay local to this machine
}

// Game is the part of this machine in the game, a resource of the world. Its
// fields are nil before [Plugin.Join].
type Game struct {
	Online  *online.Game
	Session *rollback.Session
}

// Game returns the part of this machine in the game, once it has joined.
func (p *Plugin) Game() (*Game, bool) {
	if p.w == nil {
		return nil, false
	}
	g, ok := p.w.Resource[*Game]()
	return g, ok && g.Session != nil
}

// NewPlugin returns the simulation. It waits for [Plugin.Join].
func NewPlugin(cfg Config) *Plugin { return &Plugin{cfg: cfg} }

// Terrain returns the configuration of the terrain plugin the game needs.
func Terrain() terrain.Config {
	c := tour.Terrain()
	c.World = WorldName
	return c
}

// ID implements [core.Plugin].
func (*Plugin) ID() string { return "example.together" }

// Requires implements [core.Plugin].
func (*Plugin) Requires() []core.Capability {
	return []core.Capability{world.Capability, physics.Capability, gfx.CapRenderer}
}

func id(player, n int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("0193a000-0000-7000-8000-%012x", 0x4000+player*16+n))
}

// Person returns the entities of a player.
func Person(player int) tour.Person {
	return tour.Person{Body: id(player, 1), Torso: id(player, 2), Visor: id(player, 3), Camera: id(player, 4)}
}

// Build adds the systems.
func (p *Plugin) Build(app *core.App) error {
	if p.cfg.Players < 1 || p.cfg.Players > MaxPlayers {
		return fmt.Errorf("together: %d players, want 1 to %d", p.cfg.Players, MaxPlayers)
	}
	systems, ok := app.Resource[world.Systems]()
	if !ok {
		return errors.New("together: no world.Systems resource")
	}
	p.app = app
	if err := systems.AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{
			Name:   "example.together.walk",
			After:  []string{"world.propagate"},
			Before: []string{physics.SystemStep},
			Writes: core.Types(core.T[physics.CharacterBody]()),
		},
		Run: p.walk,
	}); err != nil {
		return err
	}
	if err := systems.AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{
			Name:   "example.together.pose",
			After:  []string{physics.SystemStep},
			Before: []string{"world.flush"},
			Writes: core.Types(core.T[world.Transform](), core.T[world.GlobalTransform]()),
		},
		Run: p.pose,
	}); err != nil {
		return err
	}
	return app.AddSystem(core.PostUpdate, core.System{
		Name:      "example.together.smooth",
		After:     []string{scenerender.SystemExtract},
		Before:    []string{terrain.SystemDraw, render.SystemPublish},
		WritesRes: core.Types(core.T[*gfx.Packets]()),
		Run:       p.smooth,
	})
}

// Init creates the world and puts the players at its hub.
func (p *Plugin) Init(app *core.App) error {
	// The session hashes the ticks that are confirmed.
	w, err := app.CreateWorld(core.WorldConfig{Name: WorldName, Mode: core.WorldPlay, StateHashInterval: -1})
	if err != nil {
		return err
	}
	p.w = w
	w.SetDerivedResource[*Game](&Game{}) // it is not what is simulated
	st := &state{}
	w.SetCheckpointResource[*state](st, func() (func() error, error) {
		saved := *st
		return func() error { *st = saved; return nil }, nil
	})
	if err := w.AddStateHashSource(p.ID(), func(h *core.StateHasher) {
		for _, yaw := range st.yaw[:p.cfg.Players] {
			h.Float32(yaw)
		}
	}); err != nil {
		return err
	}
	s, ok := world.StoreOf(w)
	if !ok {
		return fmt.Errorf("together: world %q has no store", WorldName)
	}
	m, roads, err := tour.Land(w, s, id(0, 0), p.cfg.Seed)
	if err != nil {
		return err
	}
	if p.route, _, err = tour.Route(roads); err != nil {
		return fmt.Errorf("together: seed %d: %w", p.cfg.Seed, err)
	}
	for i := range p.cfg.Players {
		x, z := p.route[0].X+float32(i*apart), p.route[0].Z
		y, _ := m.Height(x, z)
		feet, hue := mgl32.Vec3{x, y, z}, float32(i)/float32(p.cfg.Players)
		color := mgl32.Vec4{1 - float32(0.9*hue), 0.5 - float32(0.2*hue), 0.1 + float32(0.9*hue), 1}
		p.views[i].person = Person(i)
		if err := p.views[i].person.Spawn(s, feet, feet.Add(mgl32.Vec3{0, 3, 6}), color); err != nil {
			return err
		}
	}
	app.MustResource[*gfx.Packets]().AddChangeSource(p.smoothing)
	return tour.Daylight(s, id(0, 5))
}

// walk gives the players the speed they ask for, before physics moves them.
func (p *Plugin) walk(ctx *core.SystemCtx, w *core.World, s world.Store) {
	st, ok := w.Resource[*state]()
	game, joined := w.Resource[*Game]()
	if !ok || !joined || game.Session == nil {
		return
	}
	bodies := world.Write[physics.CharacterBody](ctx, s)
	fall := float32(gravity / float32(max(ctx.Time().TickRate, 1)))
	for i := range p.cfg.Players {
		e, ok := s.Lookup(Person(i).Body)
		if !ok {
			continue
		}
		b := bodies.Get(e)
		v := mgl32.Vec3{0, b.Velocity[1] - fall, 0}
		if c, ok := parse(game.Session.Command(i)); ok {
			yaw := float64(c.Turn) * (2 * math.Pi / 65536)
			st.yaw[i] = float32(yaw)
			sin, cos := exact.Sincos(yaw)
			fwd, side := float64(c.Forward)/127, float64(c.Side)/127
			if l := exact.Hypot(fwd, side); l > 1 {
				fwd, side = fwd/l, side/l
			}
			// Who looks along +z has -x to the right.
			v[0] = float32((float64(fwd*sin) - float64(side*cos)) * speed)
			v[2] = float32((float64(fwd*cos) + float64(side*sin)) * speed)
		}
		b.Velocity = v
	}
}

// pose puts in place what the players are drawn as.
func (p *Plugin) pose(ctx *core.SystemCtx, w *core.World, s world.Store) {
	st, ok := w.Resource[*state]()
	if !ok {
		return
	}
	local, global := world.Write[world.Transform](ctx, s), world.Write[world.GlobalTransform](ctx, s)
	game, joined := p.Game()
	for i := range p.cfg.Players {
		v := &p.views[i]
		v.person.Pose(w, s, local, global, st.yaw[i])
		if joined && i != p.local {
			if body, ok := s.Lookup(v.person.Body); ok {
				v.observe(ctx.Time().Tick, local.Get(body).Position, len(game.Session.Command(i)) > 0)
			}
		}
	}
}

// Seat is the place of this machine in a game.
type Seat struct {
	Endpoint *netcode.Endpoint
	Keys     []netcode.PublicKey // of all players, the host first
	Local    int                 // which of them plays here; 0 is the host
	Host     netip.AddrPort      // for a guest

	Now     func() time.Duration // the time, for the network
	Command func() Command       // what the local player does
	OnHash  func(rollback.Hash)  // see [online.Config]
}

// Join starts the game. Call it once, after the App has started and before its
// first frame.
func (p *Plugin) Join(seat Seat) error {
	if len(seat.Keys) != p.cfg.Players {
		return fmt.Errorf("together: %d keys for %d players", len(seat.Keys), p.cfg.Players)
	}
	if _, joined := p.Game(); joined || p.w == nil || p.app.Clock().Tick() != 0 {
		return errors.New("together: a game starts once, before the first tick")
	}
	s, err := rollback.New(rollback.Config{App: p.app, World: p.w, Players: p.cfg.Players, Local: seat.Local, Delay: delay})
	if err != nil {
		return err
	}
	g, err := online.New(online.Config{Session: s, Endpoint: seat.Endpoint, Keys: seat.Keys, Local: seat.Local, Host: seat.Host, HistoryTicks: history, OnHash: seat.OnHash})
	if err != nil {
		return err
	}
	p.local = seat.Local
	*p.w.MustResource[*Game]() = Game{g, s}
	return p.app.SetTickDriver(g.Driver(seat.Now, func() []byte { return seat.Command().Append(nil) }))
}

// Feet returns where a player stands, as far as this machine knows.
func (p *Plugin) Feet(player int) mgl32.Vec3 {
	s, ok := world.StoreOf(p.w)
	if !ok {
		return mgl32.Vec3{}
	}
	e, ok := s.Lookup(Person(player).Body)
	if !ok {
		return mgl32.Vec3{}
	}
	return s.Get(e, world.TransformComponentID).(*world.Transform).Position
}
