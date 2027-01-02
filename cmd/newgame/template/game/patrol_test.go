package game

import (
	"bytes"
	"io"
	"math"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/content/mods/gameplay/placements"
	modruntime "github.com/trogonengine/trogon/content/mods/runtime"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Exercise the generated game with both a content mod and a route patch.
// Every decision here can come from the host's own UI or simulation.
func TestCrew(t *testing.T) {
	o := ModOptions(t.TempDir())
	for _, id := range []string{"watch", "crew", "longroad", "courier"} {
		if err := o.Install(filepath.Join("..", "examples", id)); err != nil {
			t.Fatal(id, err)
		}
	}
	if err := o.Command(io.Discard, "verify"); err != nil {
		t.Fatal(err)
	}
	g := new(Game)
	app := trogon.NewSimulation(g, modruntime.NewPlugin(o))
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	if len(g.Walkers) != 2 || g.Patrols.Len() != 2 || g.Patrols.At(0).ID != "crew:ada" || !g.Patrols.At(1).Held {
		t.Fatal("incorrect initial crew", g.Walkers)
	}
	store, _ := world.StoreOf(g.World)
	for i, w := range g.Walkers {
		e, ok := store.Lookup(placements.EntityID(w.NPC.ID))
		if !ok || w.Entity != e || g.Patrols.At(i).ID != w.NPC.ID {
			t.Fatal("missing walker entity", w)
		}
	}
	if _, err := g.Choose("courier:iara", "crew:leave"); err == nil {
		t.Fatal("remote conversation")
	}
	move := func(key platform.Key, ticks int) {
		t.Helper()
		app.Input().Push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: key})
		for range ticks {
			if err := (core.ManualDriver{}).Step(app); err != nil {
				t.Fatal(err)
			}
		}
		app.Input().Push(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceKeyboard, Code: key})
	}
	move(platform.KeyD, 15)
	menu, ok := g.Journal.Dialogue("courier:iara")
	if !ok || len(menu.Choices) != 1 || menu.Choices[0].ID != "crew:leave" {
		t.Fatal("premature reward", menu)
	}
	if _, err := g.Choose("courier:iara", "crew:trade"); err == nil {
		t.Fatal("no coin charged")
	}
	if a := g.Patrols.At(0); a.X <= -3 || g.Patrols.At(1).X != 2 {
		t.Fatal("one agent should move before the bell", a, g.Patrols.At(1))
	}
	move(platform.KeyD, 75)
	if rui := g.Patrols.At(1); rui.Held || math.Abs(rui.Speed-1.8) > 1e-9 || rui.X >= 2 {
		t.Fatal("bell did not release Rui", rui, g.Journal.Session().State())
	}
	move(platform.KeyA, 75)
	if menu, _ := g.Journal.Dialogue("courier:iara"); len(menu.Choices) != 2 {
		t.Fatal("missing trade", menu)
	}
	next, err := g.Choose("courier:iara", "crew:trade")
	if err != nil || next.ID != "crew:thanks" || g.Journal.Count("crew:lantern") != 1 || g.Journal.Count("courier:coin") != 2 || g.Patrols.At(0).Speed != 2 {
		t.Fatal("trade", next, err, g.Journal.Inventory(), g.Patrols.At(0))
	}
	saved, err := g.SaveMods()
	if err != nil {
		t.Fatal(err)
	}
	ada := g.Patrols.At(0)
	g.Journal.EndDialogue("courier:iara")
	if _, err = g.Choose("courier:iara", "crew:trade"); err == nil {
		t.Fatal("repeated trade")
	}
	visited := false
	for range 600 {
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
		a := g.Patrols.At(0)
		if a.Goal == "watch:post" {
			visited = true
		}
		tr := store.Get(g.Walkers[0].Entity, world.TransformComponentID).(*world.Transform)
		if tr.Position[0] != float32(a.X) || tr.Position[2] != float32(a.Z) {
			t.Fatal("render entity did not follow actor")
		}
	}
	if !visited || g.Journal.Session().State()["crew"]["crossings"] < 1 {
		t.Fatal("missing scripted arrival or patched stop", g.Journal.Session().State(), g.Patrols.At(0))
	}
	later := g.Patrols.At(0)
	invalid := bytes.Replace(saved, []byte(`"crew:lantern":1`), []byte(`"crew:lantern":-1`), 1)
	if g.RestoreMods(invalid) == nil || g.Patrols.At(0) != later {
		t.Fatal("invalid quest state rewound a patrol")
	}
	if err = g.RestoreMods(saved); err != nil {
		t.Fatal(err)
	}
	if d, ok := g.Journal.Dialogue("courier:iara"); !ok || d.ID != "crew:thanks" || g.Patrols.At(0) != ada {
		t.Fatal("conversation or patrol lost", d, g.Patrols.At(0))
	}
	again, err := g.SaveMods()
	if err != nil || !bytes.Equal(saved, again) {
		t.Fatal("save round trip", err)
	}
}
