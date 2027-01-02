package starter

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/simulation/physics"
)

func TestStandaloneCheckpoint(t *testing.T) {
	root := filepath.Join(t.TempDir(), "game")
	if err := project.CreateFrom(root, "Game", "first-person"); err != nil {
		t.Fatal(err)
	}
	src, err := openFiles(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer src.close()
	start := func(paths checkpointPaths) (*core.App, *game) {
		t.Helper()
		s, err := paths.open(true, false)
		if err != nil {
			t.Fatal(err)
		}
		g := &game{root: root, scene: project.FirstScene, checkpoint: s}
		a := core.NewApp(store.NewPlugin(), types{}, cameraType{}, assets.NewPlugin(assets.Config{Source: src}), physics.NewPlugin(), scripting.NewPlugin(), g)
		if err := a.Start(); err != nil {
			t.Fatal(err)
		}
		return a, g
	}
	file := filepath.Join(t.TempDir(), "walk.mark")
	a, g := start(checkpointPaths{output: file})
	if _, err := g.mark(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("internal mark wrote to disk")
	}
	a.Input().Push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: platform.KeyW})
	for range 24 {
		if err := a.Frame(time.Second / 60); err != nil {
			t.Fatal(err)
		}
	}
	st, _ := world.StoreOf(g.world)
	want := world.AppendWorld(nil, st, core.SnapshotPersist)
	tick := a.Clock().Tick()
	if tick == 0 {
		t.Fatal("no progress")
	}
	for _, id := range []string{"m1", "m2"} {
		if err := g.saveCheckpoint(id); err != nil {
			t.Fatal(err)
		}
	}
	if err := a.Shutdown(); err != nil {
		t.Fatal(err)
	}
	// A new App has no world, renderer or in-memory mark in common.
	a, g = start(checkpointPaths{input: file, output: file})
	defer a.Shutdown()
	st, _ = world.StoreOf(g.world)
	if !bytes.Equal(want, world.AppendWorld(nil, st, core.SnapshotPersist)) || a.Clock().Tick() != tick || g.checkpoint.resume != nil {
		t.Fatal("lost the saved components or clock across a restart")
	}
	if err := a.Frame(time.Second / 30); err != nil || a.Clock().Tick() <= tick {
		t.Fatalf("resumed simulation failed: %v", err)
	}
	if err := g.saveCheckpoint("m1"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	scene := filepath.Join(root, g.scene)
	srcScene, err := os.ReadFile(scene)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(scene, append(srcScene, ' '), 0600); err != nil {
		t.Fatal(err)
	}
	if err := g.saveCheckpoint("m2"); err == nil {
		t.Fatal("saved a stale scene")
	}
	if got, err := os.ReadFile(file); err != nil || !bytes.Equal(data, got) {
		t.Fatal("stale mark changed the previous checkpoint")
	}
	if err := os.WriteFile(scene, srcScene, 0600); err != nil {
		t.Fatal(err)
	}
	data[len(data)/2] ^= 1
	if _, err := parseMark(data); err == nil {
		t.Fatal("accepted damaged checkpoint")
	}
	if err := os.WriteFile(file, []byte("manual"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := g.saveCheckpoint("m2"); err == nil {
		t.Fatal("replaced a manual edit")
	}
	if got, err := os.ReadFile(file); err != nil || string(got) != "manual" {
		t.Fatalf("lost manual file %q: %v", got, err)
	}
}

func TestStandaloneCheckpointRequiresExplicitPaths(t *testing.T) {
	if s, err := (checkpointPaths{}).open(false, false); err != nil || s != nil {
		t.Fatal("enabled checkpoints by default")
	}
	output := checkpointPaths{output: filepath.Join(t.TempDir(), "save")}
	if _, err := output.open(false, false); err == nil {
		t.Fatal("accepted output without an agent")
	}
	if _, err := output.open(true, true); err == nil {
		t.Fatal("enabled checkpoints inside Studio")
	}
}
