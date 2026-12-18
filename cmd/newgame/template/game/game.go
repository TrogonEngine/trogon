// Package game holds the rules. It knows nothing of windows or graphics,
// so a test plays it exactly as a player does.
package game

import (
	"errors"
	"fmt"
	"strings"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/physics"
	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/mods/actors"
	"github.com/trogonengine/mods/placements"
	"github.com/trogonengine/mods/quests"
	"github.com/trogonengine/trogon/cmd/newgame/template/scenes"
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
	World *core.World

	Player  world.Entity
	Beacons []world.Entity
	Lit     []bool // by beacon
	rules   modRules
	Journal *quests.Journal
	Patrols *actors.Simulation
	Walkers []Walker
	Places  []Place
	Objects []placements.Object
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
	g.World, g.Lit = w, make([]bool, len(g.Beacons))
	if err := g.initMods(app, store); err != nil {
		return err
	}
	// What the rules remember outside the world belongs in its hash too.
	return w.AddStateHashSource("game.lit", func(h *core.StateHasher) {
		h.Float64(g.rules.values["speed"])
		h.Float64(g.rules.values["reach"])
		if g.Journal != nil {
			g.Journal.HashState(h)
			g.Patrols.HashState(h)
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
	in := ctx.MustResource[*core.InputSnapshot]()
	axis := func(minus, plus platform.Key) float32 {
		v := float32(0)
		if in.Down(core.DeviceKeyboard, minus) {
			v--
		}
		if in.Down(core.DeviceKeyboard, plus) {
			v++
		}
		return v
	}
	g.rules.tick(ctx.Time().Tick, in.Down(core.DeviceKeyboard, platform.KeyLeftShift))
	transforms := world.Write[world.Transform](ctx, store)
	player := transforms.Get(g.Player)
	step := mgl32.Vec3{axis(platform.KeyA, platform.KeyD), 0, axis(platform.KeyW, platform.KeyS)}
	if step.Len() > 0 {
		player.Position = player.Position.Add(step.Normalize().Mul(float32(g.rules.values["speed"]) / float32(ctx.Time().TickRate)))
	}
	at := player.Position
	g.visit(at)
	g.walkNPCs(at, 1/float64(ctx.Time().TickRate), transforms)
	for i, e := range g.Beacons {
		if !g.Lit[i] && at.Sub(transforms.Get(e).Position).Len() < float32(g.rules.values["reach"]) {
			g.Lit[i] = true
			g.rules.values["lit"]++
			g.rules.emit("beacon")
		}
	}
}
