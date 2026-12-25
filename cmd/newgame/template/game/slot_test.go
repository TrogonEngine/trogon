package game

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/core"
	modruntime "github.com/trogonengine/trogon/mods/runtime"
)

// TestSaveFolder checks that a game that could not save its progress on
// exit fails at launch, and that a launch leaves nothing in the folder.
func TestSaveFolder(t *testing.T) {
	o := ModOptions(t.TempDir())
	dir := t.TempDir()
	start := func(path string) error {
		app := trogon.NewSimulation(&Game{SavePath: path}, modruntime.NewPlugin(o))
		err := app.Start()
		return errors.Join(err, app.Shutdown())
	}
	if err := start(filepath.Join(dir, "missing", "ferry.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("started without the save folder: %v", err)
	}
	if err := start(filepath.Join(dir, "ferry.json")); err != nil {
		t.Error(err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Errorf("the launch left %v in the save folder, %v", files, err)
	}
}

// TestFirstSave checks that the first save appears complete and alone in its
// folder, also where one was cut short, and never replaces another file. Run
// it with TMPDIR on a FAT or exFAT disk to check that none needs hard links.
func TestFirstSave(t *testing.T) {
	o := ModOptions(t.TempDir())
	for _, tt := range []struct {
		name         string
		before, late []byte // what is at the path at launch, and put there during play
	}{
		{"new", nil, nil},
		{"cut short", []byte{}, nil},
		{"taken", nil, []byte("another file")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "ferry.json")
			put := func(b []byte) {
				t.Helper()
				if b == nil {
					return
				}
				if err := os.WriteFile(path, b, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			play := func() error {
				t.Helper()
				app := trogon.NewSimulation(&Game{SavePath: path}, modruntime.NewPlugin(o))
				if err := app.Start(); err != nil {
					t.Fatal(err)
				}
				if err := (core.ManualDriver{}).Step(app); err != nil {
					t.Fatal(err)
				}
				put(tt.late)
				return app.Shutdown()
			}
			put(tt.before)
			err := play()
			if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
				t.Errorf("the save folder holds %v, %v", files, err)
			}
			if tt.late != nil {
				if b, _ := os.ReadFile(path); err == nil || string(b) != string(tt.late) {
					t.Errorf("replaced another file: %q, %v", b, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if err := play(); err != nil { // resumes and replaces it
				t.Error(err)
			}
		})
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
	path := filepath.Join(t.TempDir(), "ferry.json")
	play := func(ticks int) (atStart, atEnd bool) {
		t.Helper()
		g := &Game{SavePath: path}
		app := trogon.NewSimulation(g, modruntime.NewPlugin(o))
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
		if err := app.Shutdown(); err != nil {
			t.Fatal(err)
		}
		return atStart, atEnd
	}
	if _, alive := play(5); !alive {
		t.Fatal("the player fell at once")
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, alive := play(600); alive {
		t.Fatal("the player did not fall")
	}
	if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, saved) {
		t.Errorf("a defeat replaced the save, %v", err)
	}
	if alive, _ := play(0); !alive {
		t.Error("the player came back defeated")
	}
}
