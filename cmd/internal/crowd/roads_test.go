package crowd

import (
	"testing"

	nav "github.com/trogonengine/trogon/navigation"
)

// Seed 326 sends the first walker to the near landmark eight times in a
// row. It must still take the open road to the other one.
func TestSendAfterRepeatedNearbyChoices(t *testing.T) {
	grid, err := nav.Bake(20, 1, 0, nil)
	if err != nil {
		t.Fatal(err)
	}
	near, far := nav.Cell{X: 1}, nav.Cell{X: 19}
	p := New(Config{Seed: 326})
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
		p := New(Config{Seed: 42})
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
