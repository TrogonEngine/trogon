package tour_test

import (
	"fmt"
	"testing"
)

func TestBorderReplay(t *testing.T) {
	for _, seed := range []uint64{1, 42} {
		for _, workers := range []int{1, 4} {
			t.Run(fmt.Sprintf("seed%d/w%d", seed, workers), func(t *testing.T) {
				g := start(t, seed, workers)
				var restored uint64
				if workers == 4 {
					for g.app.Clock().Tick() < 200 || !g.tour.ProbeBoundary() {
						g.tick()
						if g.app.Clock().Tick() > 3000 {
							t.Fatal("no patch boundary")
						}
					}
					restored = g.app.Clock().Tick()
					hash := g.w.StateHash()
					saved, err := g.w.CheckpointResources()
					if err != nil {
						t.Fatal(err)
					}
					rollback := g.tour.ProbeSave()
					for range 120 {
						g.tick()
					}
					if err := g.w.RestoreResources(saved); err != nil {
						t.Fatal(err)
					}
					g.app.Clock().Restore(restored)
					rollback()
					if g.w.StateHash() != hash {
						t.Fatal("restored world differs from checkpoint")
					}
				}
				tick, hash := g.finish()
				fmt.Printf("headless seed %d workers %d restore %d ticks %d hash %016x\n", seed, workers, restored, tick, hash)
				g.tour.PrintProbe()
			})
		}
	}
}
