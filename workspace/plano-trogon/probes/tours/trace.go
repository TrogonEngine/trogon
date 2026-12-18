// This file is added to the SDK tour only in the W40 overlay.
package tour

import (
	"encoding/json"
	"fmt"
	"slices"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/core"
	"github.com/trogonengine/procedural"
	"github.com/trogonengine/worlds/terrain"
)

type region struct {
	From             uint64
	Visited          int
	Player           procedural.Cell
	Resident, Ground []procedural.Cell
}

type probe struct {
	Workers                       int
	Ticks                         uint64
	MinOffset, MaxOffset, MaxRise float32
	Regions                       []region
	lastY                         float32
}

func (p *Plugin) observe(w *core.World, tick uint64, feet mgl32.Vec3, visited int, step float32) {
	if p.ended {
		return
	}
	m, ok := terrain.Of(w)
	if !ok {
		panic("missing terrain map")
	}
	c, y, resident, ground, workers := m.ProbeCells(feet[0], feet[2])
	d := feet[1] - y
	q := &p.probe
	if step != 0.35 || tick != q.Ticks+1 || !(d >= -0.02 && d <= 0.35) {
		panic(fmt.Sprintf("invalid tour step %d after %d at %v, ground %v", tick, q.Ticks, feet, y))
	}
	if tick == 1 {
		q.MinOffset, q.MaxOffset, q.Workers = d, d, workers
	} else {
		q.MaxRise = max(q.MaxRise, feet[1]-q.lastY)
		if q.MaxRise > step || q.Workers != workers {
			panic("step exceeds agent limit or worker count changed")
		}
	}
	q.Ticks, q.lastY = tick, feet[1]
	q.MinOffset, q.MaxOffset = min(q.MinOffset, d), max(q.MaxOffset, d)
	// Keep a run until the first tick that differs, checking every tick
	// even when the window presents several simulation steps at once.
	if n := len(q.Regions); n > 0 {
		last := q.Regions[n-1]
		if last.Player == c && last.Visited == visited && slices.Equal(last.Resident, resident) && slices.Equal(last.Ground, ground) {
			return
		}
	}
	q.Regions = append(q.Regions, region{tick, visited, c, resident, ground})
}

// ProbeBoundary identifies a genuine transition to a new region.
func (p *Plugin) ProbeBoundary() bool {
	q := p.probe
	n := len(q.Regions)
	return n >= 2 && q.Regions[n-1].From == q.Ticks && q.Regions[n-1].Player != q.Regions[n-2].Player
}

// ProbeSave rolls back only the observer's counters. No world, stream or
// character data is restored through this function.
func (p *Plugin) ProbeSave() func() {
	saved := p.probe
	return func() { p.probe = saved }
}

func (p *Plugin) PrintProbe() {
	if !p.ended || p.probe.Ticks != p.end.Tick {
		panic("missing ticks at tour endpoint")
	}
	data, err := json.Marshal(p.probe)
	if err != nil {
		panic(err)
	}
	fmt.Printf("W40 %s\n", data)
}
