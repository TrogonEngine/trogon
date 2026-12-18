// Added to the SDK tour tests by roads.py using a Go overlay. Exercise the
// same character, colliders, renderer stub and navigation as the M8 tour.
package tour_test

import (
	"errors"
	"fmt"
	"testing"

	"github.com/trogonengine/core/contracts/physics"
	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/trogon/cmd/internal/tour"
	"github.com/trogonengine/worlds"
)

func TestRoadSweep(t *testing.T) {
	for seed := range uint64(100) {
		t.Run(fmt.Sprintf("seed_%02d", seed), func(t *testing.T) {
			t.Parallel()
			g := start(t, seed, 1)
			e, ok := g.s.Lookup(tour.CharacterID())
			if !ok {
				t.Fatal("missing tour character")
			}
			body := g.s.Get(e, physics.CharacterBodyComponentID).(*physics.CharacterBody)
			t.Logf("character radius %.2f m, step %.2f m", body.Radius, body.StepHeight)
			n, ok := g.land.Network()
			if !ok || len(n.Landmarks) != 6 {
				t.Fatal("invalid landmark count")
			}
			p, _ := g.w.Resource[*tour.Progress]()
			var prevX, prevZ float32
			arrivals := 0
			for !g.tour.Done(g.w) {
				e, _ = g.s.Lookup(tour.CharacterID())
				pos := g.s.Get(e, world.TransformComponentID).(*world.Transform).Position
				if g.app.Clock().Tick() > 18000 {
					t.Fatalf("stuck heading to %s at (%f,%f) near waypoint %d", n.Landmarks[arrivals+1].Name, pos[0], pos[2], p.Next)
				}
				if g.app.Clock().Tick() > 0 {
					dx, dz := pos[0]-prevX, pos[2]-prevZ
					if dx*dx+dz*dz > .25 {
						t.Fatalf("jumped from %f,%f to %f,%f", prevX, prevZ, pos[0], pos[2])
					}
				}
				prevX, prevZ = pos[0], pos[2]
				g.tick()
				for arrivals < p.Visited {
					arrivals++
					dst := n.Landmarks[arrivals].Cell
					dx, dz := prevX-float32(dst.X), prevZ-float32(dst.Z)
					if dx*dx+dz*dz > .25*.25 {
						t.Fatalf("visit %d at %v missed %v", arrivals, pos, dst)
					}
				}
			}
			ticks, hash := g.finish()
			t.Logf("visits=%d ticks=%d hash=%016x", arrivals, ticks, hash)
		})
	}
}

func TestRoadSlopeControl(t *testing.T) {
	tr, err := worlds.New(worlds.DefaultConfig())
	if err != nil {
		t.Fatal(err)
	}
	c := worlds.DefaultRoadConfig()
	c.RiseCM, c.GradeCM = 10, 10
	r, err := tr.Roads(c)
	if err != nil {
		t.Fatal(err)
	}
	n, err := r.Generate(t.Context(), 3, 1)
	var failure *worlds.Unreachable
	if n != nil || !errors.As(err, &failure) || failure.Seed != 3 || failure.Rule != worlds.RuleSlope || failure.Value <= failure.Limit || failure.Limit != 10 {
		t.Fatal(err)
	}
	t.Log(err)
}
