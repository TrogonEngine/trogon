package game

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/authoring/agents/plays"
	"github.com/trogonengine/trogon/cmd/newgame/template/scenes"
	"github.com/trogonengine/trogon/content/mods/manager"
	modruntime "github.com/trogonengine/trogon/content/mods/runtime"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/saves"
)

// simulation returns the game without a window, with its saves in dir.
func simulation(g *Game, o manager.Options, dir string) *core.App {
	plugins := []core.Plugin{g, modruntime.NewPlugin(o)}
	if g.SaveSlot != "" {
		plugins = append(plugins, saves.NewPlugin(SaveConfig(dir)))
	}
	return trogon.NewSimulation(plugins...)
}

// stored returns what a slot holds.
func stored(t *testing.T, dir, slot string) saves.Save {
	t.Helper()
	s, err := saves.Open(SaveConfig(dir))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	save, err := s.Load(slot)
	if err != nil {
		t.Fatal(err)
	}
	return save
}

// TestDamagedSave checks that the game does not start over a damaged save
// and continues from the one before if asked.
func TestDamagedSave(t *testing.T) {
	o, dir := ModOptions(t.TempDir()), t.TempDir()
	play := func(backup bool, ticks int) (uint64, error) {
		t.Helper()
		g := &Game{SaveSlot: "ferry", LoadBackup: backup}
		app := simulation(g, o, dir)
		if err := app.Start(); err != nil {
			return 0, err
		}
		from := g.ticks
		for range ticks {
			if err := (core.ManualDriver{}).Step(app); err != nil {
				t.Fatal(err)
			}
		}
		return from, app.Shutdown()
	}
	for _, ticks := range []int{10, 5} {
		if _, err := play(false, ticks); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "slot-ferry.save")
	if err := os.Truncate(file, 100); err != nil {
		t.Fatal(err)
	}
	if _, err := play(false, 1); !errors.Is(err, saves.ErrDamaged) || !strings.Contains(err.Error(), "-backup") {
		t.Fatal(err)
	}
	if from, err := play(true, 1); from != 10 || err != nil {
		t.Errorf("the backup continued at tick %d, %v", from, err)
	}
	if from, err := play(false, 0); from != 11 || err != nil {
		t.Errorf("continued at tick %d, %v", from, err)
	}
}

// TestSaveAtAnyHeight checks that a save fits a level whose player does not
// stand at height 0.
func TestSaveAtAnyHeight(t *testing.T) {
	level := scenes.Level
	defer func() { scenes.Level = level }()
	for _, y := range []string{"0.5", "-2", "3"} {
		scenes.Level = bytes.Replace(level, []byte("[-4, 0, 0]"), []byte("[-4, "+y+", 0]"), 1)
		if bytes.Equal(scenes.Level, level) {
			t.Fatal("the level has another start")
		}
		o, dir := ModOptions(t.TempDir()), t.TempDir()
		for _, from := range []uint64{0, 10} {
			g := &Game{SaveSlot: "ferry"}
			app := simulation(g, o, dir)
			if err := app.Start(); err != nil {
				t.Fatalf("height %s, from tick %d: %v", y, from, err)
			}
			if g.ticks != from {
				t.Errorf("height %s: continued at tick %d, want %d", y, g.ticks, from)
			}
			for range 10 {
				if err := (core.ManualDriver{}).Step(app); err != nil {
					t.Fatal(err)
				}
			}
			offer, _ := app.Resource[*agent.Playable]()
			back, err := offer.Mark()
			if err == nil {
				err = back()
			}
			if err != nil {
				t.Errorf("height %s: go back to a mark: %v", y, err)
			}
			if err := app.Shutdown(); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// TestStartBetweenFloors checks that a level is refused if barriers keep its
// player from moving.
func TestStartBetweenFloors(t *testing.T) {
	wall := t.TempDir()
	for name, data := range map[string]string{
		"mod.json":     `{"id": "wall", "name": "Wall"}`,
		"records.json": `{"records": [{"kind": "barrier", "id": "wall:one", "fields": {"x": 20, "y": 0, "z": 20, "end_x": 24, "end_z": 20}}]}`,
	} {
		if err := os.WriteFile(filepath.Join(wall, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	o := ModOptions(t.TempDir())
	if err := o.Install(wall); err != nil {
		t.Fatal(err)
	}
	level := scenes.Level
	defer func() { scenes.Level = level }()
	for y, fits := range map[string]bool{"0": true, "3": true, "0.5": false} {
		scenes.Level = bytes.Replace(level, []byte("[-4, 0, 0]"), []byte("[-4, "+y+", 0]"), 1)
		app := simulation(&Game{}, o, "")
		err := app.Start()
		if fits != (err == nil) || err != nil && !strings.Contains(err.Error(), "the level's Player") {
			t.Errorf("height %s: %v", y, err)
		}
		if err == nil {
			err = app.Shutdown()
		}
		if fits && err != nil {
			t.Error(err)
		}
	}
}

// TestAutosave checks that a crash costs at most a minute.
func TestAutosave(t *testing.T) {
	dir := t.TempDir()
	g := &Game{SaveSlot: "ferry"}
	app := simulation(g, ModOptions(t.TempDir()), dir)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	step := func() {
		t.Helper()
		if err := (core.ManualDriver{}).Step(app); err != nil {
			t.Fatal(err)
		}
	}
	for g.Elapsed() < autosaveEvery.Seconds() {
		if g.saving {
			t.Fatal("saved too early")
		}
		step()
	}
	for end := time.Now().Add(10 * time.Second); g.saving && time.Now().Before(end); time.Sleep(time.Millisecond) {
		step()
	}
	if save, err := g.saves.Store().Load(saves.Autosave); err != nil || save.Played != autosaveEvery || save.Name != "0 of 3 beacons" {
		t.Errorf("saved %q after %v, %v", save.Name, save.Played, err)
	}
	if err := app.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if save := stored(t, dir, "ferry"); save.Played < autosaveEvery {
		t.Error("the last save is from", save.Played)
	}
}

// TestDefeatKeepsSave checks that a player who falls and quits comes back
// alive, from the last save before that.
func TestDefeatKeepsSave(t *testing.T) {
	foe := t.TempDir()
	for name, data := range map[string]string{
		"mod.json": `{"id": "foe", "name": "Foe"}`,
		"records.json": `{"records": [
			{"kind": "faction", "id": "foe:crew", "fields": {"name": "Crew"}},
			{"kind": "faction", "id": "foe:raiders", "fields": {"name": "Raiders", "enemies": ["foe:crew"]}},
			{"kind": "player", "id": "@game:player", "fields": {"faction": "foe:crew", "health": 10}},
			{"kind": "location", "id": "foe:start", "fields": {"name": "Start", "x": -3, "y": 0, "z": 0, "radius": 1}},
			{"kind": "npc", "id": "foe:raider", "fields": {"name": "Raider", "home": "foe:start", "greeting": "Halt.", "thanks": "Go.",
				"faction": "foe:raiders", "health": 50, "damage": 4, "attack_range": 2, "cooldown": 0.5}}
		]}`,
	} {
		if err := os.WriteFile(filepath.Join(foe, name), []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	o := ModOptions(t.TempDir())
	if err := o.Install(foe); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	play := func(ticks int) (atStart, atEnd bool) {
		t.Helper()
		g := &Game{SaveSlot: "ferry"}
		app := simulation(g, o, dir)
		if err := app.Start(); err != nil {
			t.Fatal(err)
		}
		if f, ok := g.Combat.Lookup(playerID); !ok || f.MaxHP != 10 {
			t.Fatal("the player does not fight", f)
		}
		atStart = g.alive(playerID)
		for range ticks {
			if err := (core.ManualDriver{}).Step(app); err != nil {
				t.Fatal(err)
			}
		}
		atEnd = g.alive(playerID)
		offer, _ := app.Resource[*agent.Playable]()
		dead, err := plays.Compile(&agent.PlayTest{At: "/player/hp", Op: "eq", Value: []byte("0")})
		if err != nil {
			t.Fatal(err)
		}
		if met, err := dead.Met(offer); err != nil || met == atEnd {
			t.Errorf("alive is %v, but to an agent %s, %v", atEnd, dead.Unmet(), err)
		}
		if err := app.Shutdown(); err != nil {
			t.Fatal(err)
		}
		return atStart, atEnd
	}
	if _, alive := play(5); !alive {
		t.Fatal("the player fell at once")
	}
	saved := stored(t, dir, "ferry")
	if _, alive := play(600); alive {
		t.Fatal("the player did not fall")
	}
	if now := stored(t, dir, "ferry"); now.Revision != saved.Revision {
		t.Error("a defeat replaced the save")
	}
	if alive, _ := play(0); !alive {
		t.Error("the player came back defeated")
	}
}
