package game

import (
	"bytes"
	"io"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon"
	modruntime "github.com/trogonengine/trogon/content/mods/runtime"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestSignalTower(t *testing.T) {
	o := ModOptions(t.TempDir())
	for _, id := range []string{"signal", "watch", "crew", "longroad", "courier"} {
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
	store, _ := world.StoreOf(g.World)
	step := func(n int) {
		t.Helper()
		for range n {
			if err := (core.ManualDriver{}).Step(app); err != nil {
				t.Fatal(err)
			}
		}
	}
	press := func(key platform.Key, n int) {
		app.Input().Push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: key})
		step(n)
		app.Input().Push(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceKeyboard, Code: key})
		step(1)
	}
	if s := g.Journal.Stats(); s.Damage != 12 || s.Armor != 2 || g.Journal.Count("signal:iron") != 0 {
		t.Fatal("crafting or equipment", s, g.Journal.Inventory())
	}
	raider := "signal:raider"
	if a, ok := g.Patrols.Lookup(raider); !ok || a.OnDuty {
		t.Fatal("unexpected shift", a)
	}
	press(platform.KeyD, 15)
	press(platform.KeyE, 1)
	y := func() float32 { return store.Get(g.Player, world.TransformComponentID).(*world.Transform).Position[1] }
	if y() != 3 {
		t.Fatal("failed to climb", y())
	}
	press(platform.KeyW, 15)
	z := store.Get(g.Player, world.TransformComponentID).(*world.Transform).Position[2]
	if z < -1.5 || z > -1.3 {
		t.Fatalf("walked through upper rail or failed to move: %v", z)
	}
	step(47)
	if a, _ := g.Patrols.Lookup(raider); !a.OnDuty {
		t.Fatal("shift failed", a)
	}
	if f, _ := g.Combat.Lookup(raider); f.Target != "" {
		t.Fatal("attack crossed floors", f)
	}
	press(platform.KeyE, 1)
	if y() != 0 || g.Journal.Session().State()["signal"]["crossings"] != 2 {
		t.Fatal("did not return to dock")
	}
	if a, _ := g.Patrols.Lookup(raider); !a.Pursuing {
		t.Fatal("enemy did not pursue", a)
	}
	mid, err := g.SaveMods()
	if err != nil {
		t.Fatal(err)
	}
	if len(g.animated) != 1 {
		t.Fatal("missing signal flag")
	}
	flagY := func() float32 {
		return store.Get(g.animated[0].Entity, world.TransformComponentID).(*world.Transform).Position[1]
	}
	down := flagY()
	step(360)
	if pose, ok := g.Poses.Status("signal:raise"); !ok || pose.Playing || pose.Time != pose.Duration || flagY() < down+.9 {
		t.Fatal("delayed signal did not rise", pose, flagY(), down)
	}
	if f, _ := g.Combat.Lookup(raider); f.HP != 0 || g.Journal.Count("signal:crest") != 1 {
		t.Fatalf("combat did not finish: %+v %v", f, g.Journal.Inventory())
	}
	if f, _ := g.Combat.Lookup(playerID); f.HP != f.MaxHP || g.Journal.Count("signal:water") != 0 {
		t.Fatalf("healing failed: %+v %v", f, g.Journal.Inventory())
	}
	if err = g.RestoreMods(mid); err != nil {
		t.Fatal(err)
	}
	restored, err := g.SaveMods()
	if err != nil || !bytes.Equal(mid, restored) {
		t.Fatal("mid-battle save did not round-trip", err)
	}
	if flagY() != down {
		t.Fatal("animation was not rewound")
	}
	if g.Journal.Count("signal:crest") != 0 {
		t.Fatal("stale rewards")
	}
	step(360)
	if g.Journal.Count("signal:crest") != 1 || g.rules.warned {
		t.Fatal("battle after restore", g.Journal.Inventory())
	}
}
