package game

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/plays"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// TestAgentView checks what an agent sees, and that a mark brings back all
// of it, as often as it likes.
func TestAgentView(t *testing.T) {
	g := &Game{}
	app := simulation(g, ModOptions(t.TempDir()), "")
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	p, ok := app.Resource[*agent.Playable]()
	if !ok || p.Mark == nil {
		t.Fatal("the game offers nothing to agents")
	}
	see := func() string {
		data, err := json.Marshal(p.See())
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	start := see()
	restore, err := p.Mark()
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		seen := p.Events.Total()
		for _, k := range []platform.Key{platform.KeyD, platform.KeyW} {
			app.Input().Push(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: uint16(k)})
		}
		for range 90 {
			if err := (core.ManualDriver{}).Step(app); err != nil {
				t.Fatal(err)
			}
		}
		events, _ := p.Events.Since(seen)
		if !g.Lit[0] || len(events) == 0 || events[0].Name != "beacon" || see() == start {
			t.Fatalf("after the walk: %s, %v", see(), events)
		}
		if err := restore(); err != nil {
			t.Fatal(err)
		}
		if got := see(); got != start {
			t.Errorf("came back to %s, want %s", got, start)
		}
	}
}

// TestPlays plays the runs that agents saved. If you changed the game on
// purpose and a run no longer works, let the agent record it again.
func TestPlays(t *testing.T) {
	files, err := filepath.Glob("testdata/plays/*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		t.Run(filepath.Base(file), func(t *testing.T) {
			run, err := plays.Load(file)
			if err != nil {
				t.Fatal(err)
			}
			app := simulation(&Game{}, ModOptions(t.TempDir()), "")
			if err := app.Start(); err != nil {
				t.Fatal(err)
			}
			if err := run.Play(app); err != nil {
				t.Error(err)
			}
			if err := app.Shutdown(); err != nil {
				t.Error(err)
			}
		})
	}
}
