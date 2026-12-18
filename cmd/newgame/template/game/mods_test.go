package game

import (
	"io"
	"path/filepath"
	"testing"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/mods/manager"
	modruntime "github.com/trogonengine/mods/runtime"
	"github.com/trogonengine/trogon"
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
