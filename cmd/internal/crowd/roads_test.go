package crowd

import (
	"math/rand/v2"
	"testing"
	"uuid"

	nav "github.com/trogonengine/trogon/simulation/navigation"
)

// Seed 326 sends the first walker to the near landmark eight times in a
// row. It must still take the open road to the other one.
func TestSendAfterRepeatedNearbyChoices(t *testing.T) {
	grid, err := nav.Bake(20, 1, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	near, far := nav.Cell{X: 1}, nav.Cell{X: 19}
	p := NewPlugin(Config{Seed: 326})
	p.places = &places{grid: grid, spots: [][]nav.Cell{{near}, {far}}}
	at := &State{Agents: []nav.Agent{{Position: near.Center()}}, Trips: []uint32{0}}
	if err := p.send(at, 0); err != nil {
		t.Fatal(err)
	}
	a := at.Agents[0]
	points := a.Route.Points
	if a.State != nav.Moving || len(points) < 2 || points[0] != near.Center() || points[len(points)-1] != far.Center() {
		t.Fatalf("expected a walk to %v, got state %d and route %v", far, a.State, points)
	}
}

func TestSendRequiresAnotherLandmark(t *testing.T) {
	for _, spots := range [][][]nav.Cell{nil, {{{X: 1}}}} {
		p := NewPlugin(Config{Seed: 42})
		p.places = &places{spots: spots}
		at := &State{Agents: []nav.Agent{{State: nav.Arrived}}, Trips: []uint32{1}}
		if err := p.send(at, 0); err == nil {
			t.Errorf("accepted an empty route for %v", spots)
		}
		if at.Agents[0].State != nav.Arrived {
			t.Errorf("a failed trip left the walker in state %d", at.Agents[0].State)
		}
	}
}

func TestWalkerIDs(t *testing.T) {
	if CameraID() != uuid.MustParse("0193a000-0000-7000-8000-000000006002") ||
		PersonID(0) != uuid.MustParse("0193a000-0000-7000-8000-000000006100") ||
		PersonID(511) != uuid.MustParse("0193a000-0000-7000-8000-0000000062ff") {
		t.Fatal("camera or walker ID changed")
	}
}

func TestCrowdedStarts(t *testing.T) {
	var p places
	for i := range 512 {
		p.road = append(p.road, nav.Cell{X: i})
	}
	dice := rand.New(rand.NewPCG(42, 0))
	for _, n := range []int{-1, 0, 513} {
		if _, err := p.starts(n, dice); err == nil {
			t.Errorf("accepted %d walkers", n)
		}
	}
	got, err := p.starts(512, dice)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[nav.Cell]bool{}
	for _, at := range got {
		seen[at.Cell()] = true
	}
	for _, c := range p.road {
		if !seen[c] {
			t.Fatalf("no walker at %v", c)
		}
	}
}
