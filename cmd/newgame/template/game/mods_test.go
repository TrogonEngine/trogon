package game

import (
	"io"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/content/mods/gameplay/placements"
	"github.com/trogonengine/trogon/content/mods/manager"
	modruntime "github.com/trogonengine/trogon/content/mods/runtime"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Play the same key presses with and without the example. Only the sprint
// reaches the first beacon in 30 ticks.
func TestQuickstep(t *testing.T) {
	o := manager.Options{Dir: t.TempDir(), API: ModAPI()}
	if err := o.Install(filepath.Join("..", "examples", "quickstep")); err != nil {
		t.Fatal(err)
	}
	playSprint := func(disable bool) (uint64, bool) {
		t.Helper()
		g := &Game{}
		plugins := []core.Plugin{g}
		if !disable {
			plugins = append(plugins, modruntime.NewPlugin(o))
		}
		app := trogon.NewSimulation(plugins...)
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := app.Shutdown(); err != nil {
				t.Error(err)
			}
		}()
		for _, key := range []platform.Key{platform.KeyD, platform.KeyW, platform.KeyLeftShift} {
			app.Input().Push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: key})
		}
		for range 30 {
			if err := (core.ManualDriver{}).Step(app); err != nil {
				t.Fatal(err)
			}
		}
		if g.Lit[0] && (g.rules.values["speed"] != 9 || g.rules.values["reach"] != 1.5) {
			t.Fatalf("expected all three hooks to run: %v", g.rules.values)
		}
		return g.World.StateHash(), g.Lit[0]
	}
	vanilla, lit := playSprint(true)
	if lit {
		t.Fatal("safe mode ran gameplay mods")
	}
	first, lit := playSprint(false)
	if !lit || first == vanilla {
		t.Fatal("sprint did not reach beacon")
	}
	if second, _ := playSprint(false); first != second {
		t.Fatal("modded replay diverged")
	}
	if err := o.Command(io.Discard, "disable", "quickstep"); err != nil {
		t.Fatal(err)
	}
	if got, _ := playSprint(false); got != vanilla {
		t.Fatal("disabled mod still affected play")
	}
}

// The authored quest is installed in reverse dependency order. Its patch
// moves the objective, and a fresh simulation can resume the saved journal.
func TestCourier(t *testing.T) {
	o := ModOptions(t.TempDir())
	for _, id := range []string{"longroad", "courier"} {
		if err := o.Install(filepath.Join("..", "examples", id)); err != nil {
			t.Fatal(err)
		}
	}
	if err := o.Command(io.Discard, "verify"); err != nil {
		t.Fatal(err)
	}
	start := func() (*Game, *core.App) {
		game := new(Game)
		app := trogon.NewSimulation(game, modruntime.NewPlugin(o))
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := app.Shutdown(); err != nil {
				t.Error(err)
			}
		})
		return game, app
	}
	move := func(app *core.App, key platform.Key, ticks int) {
		app.Input().Push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: key})
		for range ticks {
			if err := (core.ManualDriver{}).Step(app); err != nil {
				t.Fatal(err)
			}
		}
		app.Input().Push(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceKeyboard, Code: key})
	}
	g, app := start()
	if len(g.Places) != 2 || g.Journal == nil {
		t.Fatal("missing quest places")
	}
	deck := func(game *Game) *world.Transform {
		t.Helper()
		store, _ := world.StoreOf(game.World)
		e, ok := store.Lookup(placements.EntityID("courier:deck"))
		if !ok || len(game.Objects) != 48 {
			t.Fatalf("missing dock or deck, found %d objects", len(game.Objects))
		}
		return store.Get(e, world.TransformComponentID).(*world.Transform)
	}
	if tr := deck(g); tr.Scale[0] != 2.65 || tr.Position[0] != -0.35 {
		t.Fatal("bridge patch missing", tr)
	}
	move(app, platform.KeyD, 45)
	if p, ok := g.Journal.Status("courier:ring"); !ok || !p.Started || p.Next != "courier:bell" {
		t.Fatal("unpatched route", p)
	}
	move(app, platform.KeyD, 45)
	if p, _ := g.Journal.Status("courier:ring"); p.Next != "courier:iara" {
		t.Fatal("wrong turn-in", p)
	}
	data, err := g.Journal.Save()
	if err != nil {
		t.Fatal(err)
	}
	resumed, second := start()
	if err = resumed.Journal.Restore(data); err != nil {
		t.Fatal(err)
	}
	move(second, platform.KeyD, 15)
	move(app, platform.KeyA, 75)
	for _, game := range []*Game{g, resumed} {
		j := game.Journal
		if p, _ := j.Status("courier:ring"); !p.Complete {
			t.Fatal("quest incomplete")
		}
		item, ok := j.Item("courier:token")
		if !ok || item.Value != 25 || j.Count(item.ID) != 1 || j.Count("courier:coin") != 3 || game.rules.values["reach"] != 1.5 {
			t.Fatal(item, j.Inventory(), game.rules.values)
		}
		game.rules.emitAt("quest", "someone:else")
		if j.Session().State()["courier"]["deliveries"] != 1 {
			t.Fatal("script reacted to unrelated quest")
		}
	}
	if err = o.SetEnabled("longroad", false); err != nil {
		t.Fatal(err)
	}
	original, third := start()
	if tr := deck(original); tr.Scale[0] != 1.15 || tr.Position[0] != -1.85 {
		t.Fatal("bridge patch remained", tr)
	}
	if original.Journal.Restore(data) == nil {
		t.Fatal("stale save accepted")
	}
	move(third, platform.KeyD, 45)
	if p, _ := original.Journal.Status("courier:ring"); p.Next != "courier:iara" {
		t.Fatal("base route not restored")
	}
	if err := o.SetEnabled("courier", false); err != nil {
		t.Fatal(err)
	}
	vanilla, _ := start()
	if len(vanilla.Objects) != 0 || len(vanilla.Places) != 0 {
		t.Fatal("disabled mod still spawned objects")
	}
	store, _ := world.StoreOf(original.World)
	before := store.Len()
	collision := placements.Cell{Instances: []placements.Instance{
		{ID: "new:prop", Transform: world.IdentityTransform()},
		{ID: "courier:deck", Transform: world.IdentityTransform()},
	}}
	if _, err := collision.Spawn(store); err == nil || store.Len() != before {
		t.Fatal("cell failure leaked entities")
	}
	if _, ok := store.Lookup(placements.EntityID("new:prop")); ok {
		t.Fatal("rollback left a new object")
	}
	deck(original)
}
