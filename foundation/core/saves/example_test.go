package saves_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/saves"
)

// The game's own data, version 1.
type progress struct {
	Level string
	Coins int
}

func Example() {
	dir, err := os.MkdirTemp("", "saves")
	if err != nil {
		panic(err)
	}
	defer os.RemoveAll(dir)
	// A real game sets App instead of Dir.
	plugin := saves.NewPlugin(saves.Config{Dir: dir, Schema: 1})
	app := core.NewApp(plugin)
	if err := app.Start(); err != nil {
		panic(err)
	}
	defer app.Shutdown()

	// Encode between ticks, then leave the disk to the plugin.
	payload, err := json.Marshal(progress{"harbor", 12})
	if err != nil {
		panic(err)
	}
	waiting := true
	err = plugin.Do(func(s *saves.Store) error {
		_, err := s.Save(saves.Autosave, saves.Meta{Name: "Harbor", Played: 40 * time.Minute}, payload)
		return err
	}, func(err error) { // in a later frame
		waiting = false
		if err != nil {
			fmt.Println("not saved:", err)
		}
	})
	if err != nil {
		panic(err)
	}
	for waiting {
		if err := (core.ManualDriver{}).Step(app); err != nil {
			panic(err)
		}
	}

	save, err := plugin.Store().Load(saves.Autosave)
	if d, ok := errors.AsType[*saves.DamagedError](err); ok && d.Backup != nil {
		// Ask the player first.
		save, err = plugin.Store().LoadBackup(saves.Autosave)
	}
	if err != nil {
		panic(err)
	}
	var p progress
	if err := json.Unmarshal(save.Payload, &p); err != nil {
		panic(err)
	}
	fmt.Println(save.Name, save.Played, p.Coins)
	// Output: Harbor 40m0s 12
}
