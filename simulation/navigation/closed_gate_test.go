package nav_test

import (
	"testing"

	nav "github.com/trogonengine/trogon/simulation/navigation"
)

func TestClosedPassageStallsQueue(t *testing.T) {
	open := passageGrid(2)
	closed := must(open.WithDoor(1, []cell{{X: 9, Z: 3}}, false))
	agents := []nav.Agent{
		entrant(t, open, 1, cell{X: 1, Z: 4}, cell{X: 16, Z: 4}),
		entrant(t, open, 2, cell{X: 16, Z: 2}, cell{X: 1, Z: 2}),
	}
	for i := range agents {
		a := &agents[i]
		a.Next = a.Route.SingleFile[0]
		a.Position = a.Route.Points[a.Next]
	}
	c := newCrowd(t, nav.CrowdConfig{StuckAfter: .5})
	// The second agent waits for opposing traffic longer than StuckAfter.
	waiter := &agents[1]
	run(t, c, open, agents, 60)
	if waiter.State != nav.Moving || waiter.Waiting < .5 || waiter.Stalled != 0 {
		t.Fatalf("ordinary queue: %+v", waiter)
	}
	run(t, c, closed, agents, 15)
	if waiter.State != nav.Moving || waiter.Stalled == 0 {
		t.Fatalf("before the stall timeout: %+v", waiter)
	}
	run(t, c, closed, agents, 45)
	if waiter.State != nav.Stuck || waiter.Stalled < .5 || waiter.Batch != 0 || waiter.Waiting < 1.5 {
		t.Fatalf("closed passage: %+v", waiter)
	}
	if steps, _ := run(t, c, open, agents, 1800); steps == 1800 {
		t.Fatalf("queue did not resume: %+v", agents)
	}
}

func TestClosedApproachStallsQueue(t *testing.T) {
	open := passageGrid(2)
	a := entrant(t, open, 1, cell{X: 1, Z: 4}, cell{X: 16, Z: 4})
	a.Next = a.Route.SingleFile[0]
	a.Position = a.Route.Points[a.Next]
	// Only a corner of the diagonal from the bay to the mouth closes.
	door := cell{X: a.Position.Cell().X, Z: a.Route.Points[a.Next+1].Cell().Z}
	closed := must(open.WithDoor(1, []cell{door}, false))
	agents := []nav.Agent{a}
	run(t, newCrowd(t, nav.CrowdConfig{StuckAfter: .5}), closed, agents, 60)
	if agents[0].State != nav.Stuck {
		t.Fatalf("blocked approach: %+v", agents[0])
	}
}
