// Command host asks a native plugin to choose a goal for Trogon's pathfinder.
package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/trogonengine/navigation"
	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/plugin"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: host PLUGIN_EXECUTABLE")
		os.Exit(2)
	}
	if err := run(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(path string) (err error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	picker, err := plugin.New(plugin.Config{ID: "game.pick-goal", Path: abs, Stderr: os.Stderr})
	if err != nil {
		return err
	}
	app := trogon.NewSimulation(picker)
	if err := app.Start(); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, app.Shutdown()) }()

	scores := []byte{0, 10, 4, 18, 3}
	reply, err := picker.Call(app.Context(), 2, scores)
	if err != nil {
		return err
	}
	if len(reply) != 4 {
		return errors.New("invalid goal reply")
	}
	goal := binary.LittleEndian.Uint32(reply)
	if goal >= uint32(len(scores)) || scores[goal] == 0 {
		return errors.New("invalid goal cell")
	}
	grid, err := nav.Bake(len(scores), 1, 0, nil)
	if err != nil {
		return err
	}
	route := grid.Find(nav.Cell{}, nav.Cell{X: int(goal)})
	if route.Partial || len(route.Cells) == 0 {
		return errors.New("goal unreachable")
	}
	fmt.Printf("goal=%d route=%v\n", goal, route.Cells)
	return nil
}
