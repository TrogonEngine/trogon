// Command host walks a crowd through a level with a flow-field plugin. It
// sends the level once, then one batch per tick, and checks every step
// against Trogon navigation before moving an agent.
package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon"
	"github.com/trogonengine/trogon/content/plugin"
	"github.com/trogonengine/trogon/simulation/navigation"
)

const (
	opLoad = plugin.FirstOperation + iota
	opSteps
	opStats
)

// A is an agent, G the goal and # a wall. The agent on the right is sealed in.
var level = []string{
	"A..#...#A",
	".#.#.#.##",
	".#...#..G",
	"A..#.....",
}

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
	crowd, err := plugin.New(plugin.Config{ID: "game.crowd", Path: abs, Stderr: os.Stderr})
	if err != nil {
		return err
	}
	app := trogon.NewSimulation(crowd)
	if err := app.Start(); err != nil {
		return err
	}
	defer func() { err = errors.Join(err, app.Shutdown()) }()

	le := binary.LittleEndian
	width, height := len(level[0]), len(level)
	index := func(c nav.Cell) uint32 { return uint32(c.Z*width + c.X) }
	request := le.AppendUint32(le.AppendUint32(nil, uint32(width)), uint32(height))
	var walls []nav.Rect
	var agents []nav.Cell
	var goal nav.Cell
	for z, row := range level {
		for x, tile := range row {
			cell, solid := nav.Cell{X: x, Z: z}, byte(0)
			switch tile {
			case '#':
				solid = 1
				walls = append(walls, nav.Rect{Min: cell, Max: cell})
			case 'A':
				agents = append(agents, cell)
			case 'G':
				goal = cell
			}
			request = append(request, solid)
		}
	}
	grid, err := nav.Bake(width, height, 0, walls)
	if err != nil {
		return err
	}
	if _, err := crowd.Call(app.Context(), opLoad, request); err != nil {
		return err
	}

	ticks, stranded := 0, 0
	for ; len(agents) > 0; ticks++ {
		if ticks > width*height {
			return errors.New("crowd never settled")
		}
		request = le.AppendUint32(request[:0], index(goal))
		for _, at := range agents {
			request = le.AppendUint32(request, index(at))
		}
		steps, err := crowd.Call(app.Context(), opSteps, request)
		if err != nil {
			return err
		}
		if len(steps) != len(agents) {
			return errors.New("invalid step count")
		}
		moving := agents[:0]
		for i, at := range agents {
			to := at
			switch steps[i] {
			case 0:
				if at != goal {
					return fmt.Errorf("agent at %v stopped short", at)
				}
				continue
			case 255:
				if route := grid.Find(at, goal); !route.Partial && len(route.Cells) > 0 {
					return fmt.Errorf("agent at %v has a route", at)
				}
				stranded++
				continue
			case 1:
				to.X++
			case 2:
				to.X--
			case 3:
				to.Z++
			case 4:
				to.Z--
			}
			if to == at || !grid.Open(to) {
				return fmt.Errorf("invalid step %d at %v", steps[i], at)
			}
			moving = append(moving, to)
		}
		agents = moving
	}

	stats, err := crowd.Call(app.Context(), opStats, nil)
	if err != nil {
		return err
	}
	if len(stats) != 8 {
		return errors.New("invalid stats")
	}
	fmt.Printf("ticks=%d stranded=%d fields built=%d reused=%d\n", ticks, stranded, le.Uint32(stats), le.Uint32(stats[4:]))
	return nil
}
