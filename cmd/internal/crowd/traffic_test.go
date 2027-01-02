package crowd

import (
	"fmt"
	"math"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/environment/worlds"
	"github.com/trogonengine/trogon/foundation/core"
	nav "github.com/trogonengine/trogon/simulation/navigation"
)

func TestRetryDestination(t *testing.T) {
	g, err := nav.Bake(32, 3, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	goal, backup := nav.Cell{X: 30, Z: 1}, nav.Cell{X: 14, Z: 1}
	p := NewPlugin(Config{Seed: 42})
	p.places = &places{grid: g, spots: [][]nav.Cell{{backup}}}
	at := &State{Agents: []nav.Agent{{Position: nav.Point{X: 1, Z: 1}, Radius: radius}}, Trips: []uint32{1}}
	a := &at.Agents[0]
	a.Follow(nav.Trail{Points: []nav.Point{goal.Center()}})
	try := func(want nav.Cell, trip uint32) {
		t.Helper()
		a.State, a.Stalled = nav.Stuck, 4.01
		if err := p.continueTrip(at, 0, 1./60); err != nil {
			t.Fatal(err)
		}
		points := a.Route.Points
		if points[len(points)-1] != want.Center() || at.Trips[0] != trip {
			t.Fatalf("trip %d to %v", at.Trips[0], points)
		}
	}
	try(goal, 1)
	// Close a cell. A route around it still exists.
	g, err = g.WithDoor(1, []nav.Cell{{X: 20, Z: 1}}, false)
	if err != nil {
		t.Fatal(err)
	}
	p.places.grid = g
	try(goal, 1)
	for i, q := range a.Route.Points[1:] {
		if !g.ClearLine(a.Route.Points[i], q) {
			t.Fatal("retry crossed closed door")
		}
	}
	// Closing the remaining lanes makes the landmark unreachable.
	g, err = g.WithDoor(2, []nav.Cell{{X: 20, Z: 0}, {X: 20, Z: 2}}, false)
	if err != nil {
		t.Fatal(err)
	}
	p.places.grid = g
	try(backup, 2)
	p.places.spots = nil
	if p.send(at, 0) == nil || at.Trips[0] != 2 {
		t.Fatal("failed route consumed a trip")
	}
}

type trafficRun struct {
	first []int
	ticks []uint64
	hash  uint64
}

// Run the SDK's navigation and destination selection without animation,
// the camera or the speaker interruption. Everyone keeps walking, including
// those already counted, so later trips can still collide with the first.
func traffic(t *testing.T, seed uint64, workers int) trafficRun {
	t.Helper()
	land, err := worlds.New(worlds.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	gen, err := land.Roads(worlds.DefaultRoadConfig())
	if err != nil {
		t.Fatal(err)
	}
	roads, err := gen.Generate(t.Context(), seed, workers)
	if err != nil {
		t.Fatal(err)
	}
	p := NewPlugin(Config{Seed: seed})
	p.places, err = newPlaces(roads)
	if err != nil {
		t.Fatal(err)
	}
	p.crowd, err = nav.NewCrowd(steering())
	if err != nil {
		t.Fatal(err)
	}
	at, err := p.begin()
	if err != nil {
		t.Fatal(err)
	}
	var result trafficRun
	var seen [People]bool
	var digest core.StateHasher
	arrivals, retries := 0, 0
	least, wait, miss := math.Inf(1), 0., 0.
	const dt = 1. / 60
	for at.Tick < 600*60 && len(result.first) < People {
		at.Tick++
		if err := p.crowd.Step(p.places.grid, dt, at.Agents[:People]); err != nil {
			t.Fatal(err)
		}
		for i := range People {
			a := &at.Agents[i]
			before := a.Position
			a.Advance(dt)
			if !p.places.grid.ClearLine(before, a.Position) {
				t.Fatalf("agent %d left road at %d", i, at.Tick)
			}
			for j := range i {
				b := at.Agents[j].Position
				dx, dz := a.Position.X-b.X, a.Position.Z-b.Z
				least = min(least, dx*dx+dz*dz)
			}
			wait = max(wait, a.Waiting)
			trip := at.Trips[i]
			goal := a.Route.Points[len(a.Route.Points)-1]
			arrived := a.State == nav.Arrived
			if arrived {
				arrivals++
				miss = max(miss, away(a.Position, goal))
				digest.Uint64(at.Tick)
				digest.Int64(int64(i))
				digest.Float64(goal.X)
				digest.Float64(goal.Z)
				if !seen[i] {
					result.first = append(result.first, i)
					result.ticks = append(result.ticks, at.Tick)
					seen[i] = true
				}
			}
			if a.State == nav.Stuck && a.Stalled >= 4 {
				retries++
			}
			if err := p.continueTrip(at, i, dt); err != nil {
				t.Fatal(err)
			}
			if !arrived && (at.Trips[i] != trip || a.Route.Points[len(a.Route.Points)-1] != goal) {
				t.Fatalf("agent %d abandoned %v at %d", i, goal, at.Tick)
			}
		}
	}
	result.hash = digest.Sum64()
	t.Logf("seed=%d workers=%d arrived=%d trips=%d ticks=%d retries=%d min=%.5f max_wait_s=%.3f max_goal_m=%.3f hash=%016x", seed, workers, len(result.first), arrivals, at.Tick, retries, math.Sqrt(least), wait, miss, result.hash)
	t.Logf("seed=%d workers=%d first=%v ticks=%v", seed, workers, result.first, result.ticks)
	if len(result.first) != People || least < 4*radius*radius || miss > .05 {
		t.Fatal("incomplete, overlapping or distant arrival")
	}
	return result
}

func TestLandmarkTraffic(t *testing.T) {
	for _, seed := range []uint64{1, 7, 42, 9} {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			a, b := traffic(t, seed, 1), traffic(t, seed, 4)
			if !slices.Equal(a.first, b.first) || !slices.Equal(a.ticks, b.ticks) || a.hash != b.hash {
				t.Fatal("landmark arrivals changed")
			}
		})
	}
}
