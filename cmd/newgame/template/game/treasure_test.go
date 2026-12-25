package game

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/mods/manager"
	modruntime "github.com/trogonengine/trogon/mods/runtime"
)

func salvageOptions(t *testing.T) manager.Options {
	t.Helper()
	o := runesOptions(t)
	if err := o.Install(filepath.Join("..", "examples", "salvage")); err != nil {
		t.Fatal(err)
	}
	if err := o.Command(io.Discard, "verify"); err != nil {
		t.Fatal(err)
	}
	return o
}

type voyage struct {
	*Game
	app *core.App
	t   *testing.T
}

func launch(t *testing.T, o manager.Options, path string) *voyage {
	t.Helper()
	g := &Game{SavePath: path, LootSeed: 912}
	app := trogon.NewSimulation(g, modruntime.NewPlugin(o))
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	v := &voyage{g, app, t}
	t.Cleanup(v.stop)
	return v
}

func (v *voyage) stop() {
	v.t.Helper()
	if v.app != nil {
		err := v.app.Shutdown()
		v.app = nil
		if err != nil {
			v.t.Fatal(err)
		}
	}
}

func (v *voyage) advance(n int) {
	v.t.Helper()
	for range n {
		if err := (core.ManualDriver{}).Step(v.app); err != nil {
			v.t.Fatal(err)
		}
	}
}

func (v *voyage) press(key platform.Key, n int) {
	v.t.Helper()
	v.app.Input().Push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: key})
	v.advance(n)
	v.app.Input().Push(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceKeyboard, Code: key})
	v.advance(1)
}

func (v *voyage) snapshot() []byte {
	v.t.Helper()
	b, err := v.SaveMods()
	if err != nil {
		v.t.Fatal(err)
	}
	return b
}

func TestSalvage(t *testing.T) {
	const box, key, ring = "salvage:chest", "salvage:key", "salvage:ring"
	o := salvageOptions(t)
	path := filepath.Join(t.TempDir(), "salvage.json")
	v := launch(t, o, path)
	v.press(platform.KeyD, 15)
	v.press(platform.KeyF, 1)
	if b, ok := v.Containers.Get(box); !ok || b.Opened || v.Journal.Count(key) != 0 {
		t.Fatal("opened without a key", b)
	}
	v.advance(360)
	if v.Journal.Count(key) != 1 {
		t.Fatal("no key from raider", v.Journal.Inventory())
	}
	v.press(platform.KeyF, 1)
	if b, _ := v.Containers.Get(box); b.Opened {
		t.Fatal("opened before completing quest")
	}
	v.press(platform.KeyD, 75)
	v.press(platform.KeyA, 75)
	if p, _ := v.Journal.Status("courier:ring"); !p.Complete {
		t.Fatal("must complete quest first", p)
	}
	v.press(platform.KeyE, 1)
	v.press(platform.KeyF, 1)
	if b, _ := v.Containers.Get(box); b.Opened {
		t.Fatal("opened a chest downstairs")
	}
	v.press(platform.KeyE, 1)
	// Block one destination stack. The bonus and the script must wait too.
	if err := v.Journal.Give(ring, 1000000); err != nil {
		t.Fatal(err)
	}
	v.press(platform.KeyF, 1)
	b, _ := v.Containers.Get(box)
	if !b.Opened || b.Level != 2 || v.Journal.Count("salvage:amber")+v.Journal.Count("salvage:pearl") != 0 || v.Journal.Equipment()["ring"] != "" {
		t.Fatal("partial chest transaction", b, v.Journal.Inventory())
	}
	if err := v.Journal.Take(ring, 1000000); err != nil {
		t.Fatal(err)
	}
	stacks, err := v.Containers.Open(box, 0)
	if err != nil || len(stacks) != 2 {
		t.Fatal("lost rolled contents", err, stacks)
	}
	before := v.snapshot()
	v.stop()
	v = launch(t, o, path)
	if !bytes.Equal(v.snapshot(), before) {
		t.Fatal("contents changed across restart")
	}
	v.press(platform.KeyF, 1)
	for _, stack := range stacks {
		if v.Journal.Count(stack.Item) != stack.Count {
			t.Fatal("wrong award", stack, v.Journal.Inventory())
		}
	}
	if v.rules.warned || v.Journal.Count(key) != 1 || v.Journal.Equipment()["ring"] != ring {
		t.Fatal("missing key or equipped ring", v.Journal.Inventory(), v.Journal.Equipment())
	}
	if pose, ok := v.Poses.Status("salvage:open"); !ok || !pose.Playing {
		t.Fatal("chest lid did not move", pose)
	}
	v.advance(100)
	after := v.snapshot()
	v.stop()
	v = launch(t, o, path)
	if !bytes.Equal(after, v.snapshot()) {
		t.Fatal("open chest changed across restart")
	}
	v.press(platform.KeyF, 1)
	if pose, _ := v.Poses.Status("salvage:open"); pose.Playing || v.Journal.Count(ring) != 1 {
		t.Fatal("opening empty chest repeated rewards")
	}
	// The world seed belongs to the playthrough.
	other := &Game{SavePath: path, LootSeed: 1}
	if err := trogon.NewSimulation(other, modruntime.NewPlugin(o)).Start(); err == nil {
		t.Fatal("resumed with a different seed")
	}
}

func TestSalvagePendingDrop(t *testing.T) {
	const raider, key = "signal:raider", "salvage:key"
	o := salvageOptions(t)
	v := launch(t, o, "")
	v.press(platform.KeyD, 15)
	if err := v.Journal.Give(key, 1000000); err != nil {
		t.Fatal(err)
	}
	alive := v.snapshot()
	v.advance(360)
	if level, ok := v.loot.pending[raider]; !ok || level != 1 {
		t.Fatal("full stack lost the drop", v.loot.pending)
	}
	if err := v.Journal.Take(key, 1000000); err != nil {
		t.Fatal(err)
	}
	saved := v.snapshot()
	if err := v.RestoreMods(alive); err != nil || len(v.loot.pending) != 0 {
		t.Fatal(err, "unexpected drop before combat")
	}
	// Reject drops on living actors and invalid levels without mutating
	// either the previously restored journal or any other simulation.
	for _, bad := range [][]byte{
		bytes.Replace(alive, []byte(`"drops":{}`), []byte(`"drops":{"signal:raider":0}`), 1),
		bytes.Replace(saved, []byte(`"drops":{"signal:raider":1}`), []byte(`"drops":{"signal:raider":null}`), 1),
		bytes.Replace(saved, []byte(`"drops":{"signal:raider":1}`), []byte(`"drops":{"signal:raider":2}`), 1),
	} {
		if v.RestoreMods(bad) == nil || !bytes.Equal(alive, v.snapshot()) {
			t.Fatal("invalid drop accepted or changed live state")
		}
	}
	if err := v.RestoreMods(saved); err != nil || !bytes.Equal(saved, v.snapshot()) {
		t.Fatal("pending drop did not round trip", err)
	}
	npc, _ := v.Patrols.Lookup(raider)
	store, _ := world.StoreOf(v.World)
	tr := store.Get(v.Player, world.TransformComponentID).(*world.Transform)
	tr.Position = mgl32.Vec3{float32(npc.X), 3, float32(npc.Z)}
	v.press(platform.KeyF, 1)
	if v.Journal.Count(key) != 0 {
		t.Fatal("took drop on another floor")
	}
	tr.Position = mgl32.Vec3{float32(npc.X), float32(npc.Y), float32(npc.Z)}
	v.press(platform.KeyF, 1)
	v.press(platform.KeyF, 1)
	if v.Journal.Count(key) != 1 || len(v.loot.pending) != 0 {
		t.Fatal("missed or duplicated key", v.Journal.Inventory())
	}
}

func TestSalvageManualDropPatch(t *testing.T) {
	o := salvageOptions(t)
	dir := filepath.Join(o.Dir, "manual")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"mod.json":     `{"id":"manual","requires":["salvage","signal"]}`,
		"records.json": `{"records":[{"kind":"npc","id":"signal:raider","fields":{"auto_loot":false}}]}`,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := o.Command(io.Discard, "verify"); err != nil {
		t.Fatal(err)
	}
	v := launch(t, o, "")
	v.press(platform.KeyD, 15)
	v.advance(360)
	if v.Journal.Count("salvage:key") != 0 || len(v.loot.pending) != 1 {
		t.Fatal("patch failed to disable automatic pickup")
	}
}
