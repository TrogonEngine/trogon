// Package game holds the rules. It knows nothing of windows or graphics,
// so a test plays it exactly as a player does.
package game

import (
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/cmd/newgame/template/scenes"
	"github.com/trogonengine/trogon/content/mods/gameplay/actors"
	"github.com/trogonengine/trogon/content/mods/gameplay/encounters"
	"github.com/trogonengine/trogon/content/mods/gameplay/placements"
	"github.com/trogonengine/trogon/content/mods/gameplay/poses"
	"github.com/trogonengine/trogon/content/mods/gameplay/quests"
	"github.com/trogonengine/trogon/content/mods/gameplay/rigs"
	"github.com/trogonengine/trogon/content/mods/gameplay/skills"
	"github.com/trogonengine/trogon/content/mods/gameplay/timers"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/saves"
)

// WorldName is the play world the level runs in.
const WorldName = "play:level"

const (
	speed = 4 // metres per second
	reach = 1 // metres
)

// Game is the level: walk to every beacon.
type Game struct {
	core.BasePlugin
	checkpointPosition mgl32.Vec3
	World              *core.World
	Controls           *core.ActionMap

	Player                 world.Entity
	Beacons                []world.Entity
	Lit                    []bool // by beacon
	rules                  modRules
	Journal                *quests.Journal
	Skills                 *skills.Tree
	Market                 *quests.Market
	Containers             *quests.Containers
	LootSeed               uint64 // set before Init, shared by chests and enemy drops
	loot                   treasure
	Rigs                   *rigs.Library
	Appearance, Motion     string
	WalkMotion, CastMotion string
	Moving, Focused        bool
	SaveSlot               string // continued on start and saved on exit, "" for neither
	LoadBackup             bool   // start from the backup of SaveSlot
	saves                  *saves.Plugin
	savedAt                uint64 // tick of the last autosave
	saving                 bool
	ticks                  uint64
	rate                   int
	played                 bool
	Patrols                *actors.Simulation
	Combat                 *encounters.Simulation
	Timers                 *timers.Simulation
	Poses                  *poses.Simulation
	animated               []placements.Object
	fighters               map[string]encounters.Position
	doors                  []passage
	terrain                actors.World
	hasBarriers            bool
	Walkers                []Walker
	Places                 []Place
	Objects                []placements.Object
}

func (*Game) ID() string                  { return "game" }
func (*Game) Requires() []core.Capability { return []core.Capability{world.Capability} }

// Won reports whether every beacon is lit.
func (g *Game) Won() bool {
	for _, lit := range g.Lit {
		if !lit {
			return false
		}
	}
	return len(g.Lit) > 0
}

// Build registers the rules. They run once per tick, 60 times a second
// whatever the frame rate, so the same inputs always give the same game.
func (g *Game) Build(app *core.App) error {
	if err := app.AddSystem(core.Update, core.System{Name: "game.autosave", Run: g.autosave}); err != nil {
		return err
	}
	var err error
	if g.Controls, err = core.ParseActionMap([]byte(controls)); err != nil {
		return err
	}
	return app.MustResource[world.Systems]().AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{
			Name:     "game.walk",
			After:    []string{"world.propagate"},
			Before:   []string{physics.SystemStep},
			ReadsRes: core.Types(core.T[*core.InputSnapshot]()),
			Writes:   core.Types(core.T[world.Transform]()),
		},
		Run: g.tick,
	})
}

// Init creates the world and fills it from the level.
func (g *Game) Init(app *core.App) error {
	w, err := app.CreateWorld(core.WorldConfig{Name: WorldName, Mode: core.WorldPlay})
	if err != nil {
		return err
	}
	store, ok := world.StoreOf(w)
	if !ok {
		return fmt.Errorf("world %q has no store", WorldName)
	}
	level, err := world.ParseScene(scenes.Level, store.Types(), nil)
	if err != nil {
		return err
	}
	if _, err := world.Instantiate(store, level, core.ScenePersist); err != nil {
		return err
	}
	found := false
	for i := range store.Len() {
		e := store.At(i)
		name, ok := store.Get(e, world.NameComponentID).(*world.Name)
		switch {
		case !ok:
		case name.Text.String() == "Player":
			g.Player, found = e, true
		case strings.HasPrefix(name.Text.String(), "Beacon"):
			g.Beacons = append(g.Beacons, e)
		}
	}
	if !found || len(g.Beacons) == 0 {
		return errors.New("the level needs an entity named Player and one whose name starts with Beacon")
	}
	g.rate = app.Clock().TickRate()
	g.World, g.Lit = w, make([]bool, len(g.Beacons))
	if err := g.initMods(app, store); err != nil {
		return err
	}
	// Between the floors or inside a barrier the player could not take a step,
	// nor continue from a save.
	at := store.Get(g.Player, world.TransformComponentID).(*world.Transform).Position
	if !g.clear(at, at) {
		return fmt.Errorf("the level's Player is at %v: with barriers it must stand on a floor, at height 0 or 3, clear of them", at)
	}
	if g.SaveSlot != "" {
		if err := g.loadSlot(app); err != nil {
			return err
		}
	}
	g.offer(app)
	// What the rules remember outside the world belongs in its hash too.
	return w.AddStateHashSource("game.lit", func(h *core.StateHasher) {
		h.Float64(g.rules.values["speed"])
		h.Float64(g.rules.values["reach"])
		if g.Journal != nil {
			g.Journal.HashState(h)
			h.Int64(int64(g.ticks))
			h.Int64(int64(g.rate))
			g.Skills.HashState(h)
			g.Market.HashState(h)
			g.Containers.HashState(h)
			g.loot.hash(h)
			h.Int64(int64(len(g.rules.casts)))
			for _, id := range g.rules.casts {
				h.String(id)
			}
			g.Patrols.HashState(h)
			g.Combat.HashState(h)
			g.Timers.HashState(h)
			g.Poses.HashState(h)
			for _, a := range g.Walkers {
				h.Bool(a.inside)
			}
			for _, p := range g.Places {
				h.Bool(p.inside)
			}
		}
		for _, lit := range g.Lit {
			h.Bool(lit)
		}
	})
}

func (g *Game) tick(ctx *core.SystemCtx, w *core.World, store world.Store) {
	if w != g.World {
		return
	}
	g.rules.now = ctx.Time().Tick
	act, pressed, down := g.input(ctx.MustResource[*core.InputSnapshot]())
	tick := ctx.Time().Tick
	if g.Patrols != nil {
		g.played = true
		g.rate = int(ctx.Time().TickRate)
		g.ticks++
		tick = g.ticks
		if tick%uint64(g.rate) == 0 {
			// The demo advances one game minute each second.
			_ = g.Patrols.SetMinute((g.Patrols.Minute() + 1) % 1440)
		}
		g.rules.values["minute"] = float64(g.Patrols.Minute())
	}
	g.rules.tick(tick, down("run"))
	transforms := world.Write[world.Transform](ctx, store)
	player := transforms.Get(g.Player)
	step := mgl32.Vec3{act.MoveX, 0, -act.MoveY} // no longer than 1
	alive := g.alive(playerID)
	g.Moving = false
	g.Focused = alive && pressed("focus")
	if alive && step.Len() > 0 {
		next := player.Position.Add(step.Mul(float32(g.rules.values["speed"]) / float32(ctx.Time().TickRate)))
		if g.clear(player.Position, next) {
			g.Moving = true
			player.Position = next
		}
	}
	if alive && pressed("use") {
		if g.travel(player) {
			_ = store.Teleport(g.Player)
		}
	}
	at := player.Position
	g.checkpointPosition = at
	if alive {
		g.visit(at)
	}
	dt := 1 / float64(ctx.Time().TickRate)
	if g.Market != nil {
		if err := g.Containers.Step(dt); err != nil {
			slog.Warn("containers", "err", err)
		}
		if alive && pressed("search") {
			g.search(at)
		}
		if err := g.Market.Step(dt); err != nil {
			slog.Warn("market", "err", err)
		}
		if g.Focused {
			g.rules.emit("focus")
		}
	}
	if g.Timers != nil {
		due, err := g.Timers.Step(dt)
		if err != nil {
			slog.Warn("timers", "err", err)
		}
		for _, id := range due {
			g.rules.emitAt("timer", id)
		}
	}
	g.engage(at, dt)
	g.walkNPCs(at, dt, store, transforms)
	if g.Poses != nil {
		if err := g.Poses.Step(dt); err != nil {
			slog.Warn("animation", "err", err)
		}
		for _, obj := range g.animated {
			if pose, ok := g.Poses.Sample(obj); ok {
				*transforms.Get(obj.Entity) = pose
			}
		}
	}
	if !g.alive(playerID) {
		return
	}
	for i, e := range g.Beacons {
		if !g.Lit[i] && at.Sub(transforms.Get(e).Position).Len() < float32(g.rules.values["reach"]) {
			g.Lit[i] = true
			g.rules.values["lit"]++
			g.rules.emit("beacon")
		}
	}
}
