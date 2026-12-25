package game

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/mods/manager"
	modruntime "github.com/trogonengine/trogon/mods/runtime"
)

func runesOptions(t *testing.T) manager.Options {
	t.Helper()
	o := ModOptions(t.TempDir())
	for _, id := range []string{"runes", "signal", "watch", "crew", "longroad", "courier"} {
		if err := o.Install(filepath.Join("..", "examples", id)); err != nil {
			t.Fatal(id, err)
		}
	}
	m, err := manager.Open(o)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.Verify(); err != nil {
		t.Fatal(err)
	}
	return o
}

func TestRunesRestart(t *testing.T) {
	o := runesOptions(t)
	path := filepath.Join(t.TempDir(), "ferry.json")
	g := new(Game)
	var app *core.App
	start := func() {
		t.Helper()
		g = &Game{SavePath: path}
		app = trogon.NewSimulation(g, modruntime.NewPlugin(o))
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
	}
	stop := func() {
		t.Helper()
		if err := app.Shutdown(); err != nil {
			t.Fatal(err)
		}
	}
	move := func(key platform.Key, n int) {
		t.Helper()
		app.Input().Push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: key})
		for range n {
			if err := (core.ManualDriver{}).Step(app); err != nil {
				t.Fatal(err)
			}
		}
		app.Input().Push(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceKeyboard, Code: key})
	}
	snapshot := func() []byte {
		t.Helper()
		b, err := g.SaveMods()
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	position := func() [3]float32 {
		store, _ := world.StoreOf(g.World)
		return store.Get(g.Player, world.TransformComponentID).(*world.Transform).Position
	}
	start()
	move(platform.KeyD, 15)
	move(platform.KeyQ, 1)
	if g.Skills.Rank("runes:reed") != 1 || g.Combat.Remaining(playerID, "runes:shield") != 4 {
		t.Fatal("missing training or ward")
	}
	pose, err := g.Rigs.Sample(g.Appearance, g.Motion, g.Elapsed())
	if err != nil || len(pose.Attachments) != 1 || len(pose.Skin) != 2 {
		t.Fatal(pose, err)
	}
	g.Lit[0] = true
	at, before := position(), snapshot()
	stop()
	start()
	if position() != at || !g.Lit[0] || !bytes.Equal(before, snapshot()) {
		t.Fatal("lost position, beacons, combat or progress")
	}
	move(platform.KeyD, 75)
	move(platform.KeyA, 75)
	if g.Skills.Rank("runes:tide") != 1 || g.Journal.Count("runes:tea") != 1 || g.Journal.Count("courier:coin") != 1 || g.Market.Stock("runes:stall", "runes:tea") != 3 || g.Market.Funds("runes:stall") != 32 || g.rules.warned {
		t.Fatal(g.Skills.Level("runes:river"), g.Journal.Inventory(), g.Market.Merchants())
	}
	if g.Journal.Session().State()["runes"]["spells"] != 2 {
		t.Fatal("spell chain", g.Journal.Session().State())
	}
	after := snapshot()
	for _, field := range []string{`"runes:tide":1`, `"stock":3`, `"runes:tea":1`} {
		bad := bytes.Replace(after, []byte(field), []byte(field[:len(field)-1]+"-1"), 1)
		if bytes.Equal(bad, after) || g.RestoreMods(bad) == nil || !bytes.Equal(after, snapshot()) {
			t.Fatal("corrupt save accepted or state partially changed", field)
		}
	}
	stop()
	start()
	if !bytes.Equal(after, snapshot()) {
		t.Fatal("changed on second restart")
	}
	move(platform.KeyA, 1)
	if err := os.WriteFile(path, []byte("changed"), 0600); err != nil {
		t.Fatal(err)
	}
	if app.Shutdown() == nil {
		t.Fatal("overwrote externally changed file")
	}
	bad := &Game{SavePath: path}
	if err := trogon.NewSimulation(bad, modruntime.NewPlugin(o)).Start(); err == nil {
		t.Fatal("opened invalid file")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "changed" {
		t.Fatal("clobbered invalid slot")
	}
}

// An alert can queue frost just before the player takes the stairs.
// A failed cast must not spend the once-per-quest use.
func TestFrostOnReacquisition(t *testing.T) {
	o := runesOptions(t)
	g := new(Game)
	app := trogon.NewSimulation(g, modruntime.NewPlugin(o))
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	key := func(code platform.Key, kind core.InputKind) {
		app.Input().Push(core.InputEvent{Device: core.DeviceKeyboard, Code: code, Kind: kind})
	}
	step := func(n int) {
		t.Helper()
		for range n {
			if err := (core.ManualDriver{}).Step(app); err != nil {
				t.Fatal(err)
			}
		}
	}
	key(platform.KeyD, core.InputPress)
	step(15)
	key(platform.KeyD, core.InputRelease)
	step(45)
	if len(g.rules.casts) != 1 {
		t.Fatal("expected queued spell", g.rules.casts)
	}
	key(platform.KeyE, core.InputPress)
	step(1)
	key(platform.KeyE, core.InputRelease)
	step(4)
	if g.Journal.Session().State()["runes"]["frosted"] != 0 {
		t.Fatal("failed cast consumed opportunity")
	}
	key(platform.KeyE, core.InputPress)
	step(2)
	if g.Combat.Remaining("signal:raider", "runes:chill") <= 0 || g.Journal.Session().State()["runes"]["frosted"] != 1 {
		t.Fatal("second alert did not apply frost")
	}
}
