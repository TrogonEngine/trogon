// Command host saves and loads a game through the SQLite plugin. It writes
// two slots, restarts the plugin and reads them back from disk.
package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/content/plugin"
	"github.com/trogonengine/trogon/foundation/core"
)

// Checkpoint is what this game saves. The plugin stores opaque bytes.
type Checkpoint struct {
	Room     string     `json:"room"`
	Tick     uint64     `json:"tick"`
	Position [3]float32 `json:"position"`
}

// Saves gives the rest of the game a typed API. Only this file knows the
// operation numbers and the byte layout.
type Saves struct{ process *plugin.Process }

func (s Saves) Put(ctx context.Context, slot string, c Checkpoint) error {
	data, err := json.Marshal(c)
	if err != nil {
		return err
	}
	request := append(binary.LittleEndian.AppendUint32(nil, uint32(len(slot))), slot...)
	_, err = s.process.Call(ctx, 2, append(request, data...))
	return err
}

func (s Saves) Get(ctx context.Context, slot string) (c Checkpoint, err error) {
	data, err := s.process.Call(ctx, 3, []byte(slot))
	if err != nil {
		return c, err
	}
	// A save is input from disk. Reject anything this build cannot read.
	return c, json.Unmarshal(data, &c)
}

func (s Saves) Slots(ctx context.Context) (names []string, err error) {
	reply, err := s.process.Call(ctx, 4, nil)
	for err == nil && len(reply) > 0 {
		if len(reply) < 4 || uint64(len(reply)) < 8+uint64(binary.LittleEndian.Uint32(reply)) {
			return nil, errors.New("invalid slot list")
		}
		n := binary.LittleEndian.Uint32(reply)
		names = append(names, string(reply[4:4+n]))
		reply = reply[8+n:]
	}
	return names, err
}

func main() {
	if len(os.Args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: host PLUGIN_EXECUTABLE DATABASE")
		os.Exit(2)
	}
	if err := run(os.Args[1], os.Args[2]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// session starts the plugin with the simulation and stops both afterwards.
func session(exe, database string, play func(*core.App, Saves) error) error {
	process, err := plugin.New(plugin.Config{ID: "game.saves", Path: exe, Args: []string{database}, Stderr: os.Stderr})
	if err != nil {
		return err
	}
	app := trogon.NewSimulation(process)
	if err := app.Start(); err != nil {
		return err
	}
	return errors.Join(play(app, Saves{process}), app.Shutdown())
}

func run(exe, database string) error {
	exe, err := filepath.Abs(exe)
	if err != nil {
		return err
	}
	auto := Checkpoint{Room: "sluice", Tick: 1200, Position: [3]float32{4, 0, -2.5}}
	if err := session(exe, database, func(app *core.App, saves Saves) error {
		if err := saves.Put(app.Context(), "slot-1", Checkpoint{Room: "entry"}); err != nil {
			return err
		}
		// Writing a slot again replaces it in one transaction.
		if err := saves.Put(app.Context(), "autosave", Checkpoint{Room: "entry", Tick: 600}); err != nil {
			return err
		}
		return saves.Put(app.Context(), "autosave", auto)
	}); err != nil {
		return err
	}
	// A new process sees only what reached the disk.
	return session(exe, database, func(app *core.App, saves Saves) error {
		slots, err := saves.Slots(app.Context())
		if err != nil {
			return err
		}
		loaded, err := saves.Get(app.Context(), "autosave")
		if err != nil {
			return err
		}
		if loaded != auto {
			return fmt.Errorf("autosave changed on disk: %+v", loaded)
		}
		var missing *plugin.RemoteError
		if _, err := saves.Get(app.Context(), "slot-9"); !errors.As(err, &missing) {
			return fmt.Errorf("empty slot: %v", err)
		}
		fmt.Printf("slots=%v autosave: room=%s tick=%d position=%v\n", slots, loaded.Room, loaded.Tick, loaded.Position)
		return nil
	})
}
