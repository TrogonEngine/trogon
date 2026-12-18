// Test fixture for W24. Replace the central strip of solid terrain
// before stepping. Static colliders form two finite slabs above its floor.
package physics_test

import (
	"math"
	"testing"
	"uuid"
)

func TestStackedPassage(t *testing.T) {
	for _, tc := range []struct {
		name            string
		start, velocity vec3
		slab            int
	}{
		{"roof", vec3{-6, 3, 0}, vec3{3, 0, 0}, 10},
		{"bridge", vec3{-6, 3, 6}, vec3{3, 0, 0}, 11},
		{"interior", vec3{0, 0, -5}, vec3{0, 0, 3}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sc := newScene(t)
			high := func(float64, float64) float64 { return 3 }
			sc.ground(1, ground(-10, -10, 1, 7, 21, high))
			sc.ground(2, ground(4, -10, 1, 7, 21, high))
			sc.ground(3, ground(-4, -10, 1, 9, 21, high))
			load := func() {
				sc.ground(3, ground(-4, -10, 1, 9, 21, flat))
				sc.solid(10, vec3{0, 2.75, 0}, ident(), box(vec3{4, .25, 2}))
				sc.solid(11, vec3{0, 2.75, 6}, ident(), box(vec3{4, .25, 1}))
			}
			load()
			e := sc.character(7, tc.start)
			sc.char(e).Layer = 2
			sc.walk(e, vec3{}, 3)
			cast := func(origin, dir vec3, want uuid.UUID, y float32) {
				t.Helper()
				hit, ok := sc.sp.RayCast(origin, dir, 5, 1)
				if !ok || hit.Entity != want || math.Abs(float64(hit.Point[1]-y)) > .002 {
					t.Fatalf("ray from %v, direction %v: %+v, want %v at y=%v", origin, dir, hit, want, y)
				}
			}
			var maxOffset float64
			check := func() {
				t.Helper()
				p := sc.pos(e)
				maxOffset = max(maxOffset, math.Abs(float64(p[1]-tc.start[1])))
				if maxOffset > .02 || !sc.char(e).OnFloor {
					t.Fatalf("wrong floor %v, on floor %v", p, sc.char(e).OnFloor)
				}
				under := groundID(3)
				if tc.slab != 0 {
					switch {
					case p[0] < -4:
						under = groundID(1)
					case p[0] > 4:
						under = groundID(2)
					default:
						under = id(tc.slab)
					}
				}
				cast(p.Add(vec3{0, .3, 0}), vec3{0, -1, 0}, under, tc.start[1])
				for i, z := range []float32{0, 6} {
					cast(vec3{0, 1, z}, vec3{0, 1, 0}, id(10+i), 2.5)
					cast(vec3{0, 4, z}, vec3{0, -1, 0}, id(10+i), 3)
					cast(vec3{0, 1, z}, vec3{0, -1, 0}, groundID(3), 0)
				}
			}
			advance := func(v vec3, n int) {
				for range n {
					sc.walk(e, v, 1)
					check()
				}
			}
			advance(tc.velocity, 120)
			before := sc.pos(e)
			// Simulate eviction and loading at a tick boundary. Never advance
			// physics or issue queries with only part of the cell installed.
			for _, n := range []int{10, 11} {
				slab, ok := sc.s.Lookup(id(n))
				if !ok {
					t.Fatal("missing slab")
				}
				if err := sc.s.Destroy(slab); err != nil {
					t.Fatal(err)
				}
			}
			if !sc.sp.RemoveGround(groundID(3)) {
				t.Fatal("missing floor")
			}
			load()
			advance(vec3{}, 1)
			if sc.pos(e).Sub(before).Len() > .01 {
				t.Fatal("moved during reload", before, sc.pos(e))
			}
			saved, err := sc.w.CheckpointResources()
			if err != nil {
				t.Fatal(err)
			}
			at := sc.app.Clock().Tick()
			travel := func() uint64 {
				advance(tc.velocity, 120)
				if got := sc.pos(e); got.Sub(tc.start.Add(tc.velocity.Mul(4))).Len() > .02 {
					t.Fatal("outbound", got)
				}
				advance(tc.velocity.Mul(-1), 240)
				if got := sc.pos(e); got.Sub(tc.start).Len() > .02 {
					t.Fatal("return", got)
				}
				return sc.w.StateHash()
			}
			want := travel()
			sc.ground(3, ground(-4, -10, 1, 9, 21, high))
			if err := sc.w.RestoreResources(saved); err != nil {
				t.Fatal(err)
			}
			sc.app.Clock().Restore(at)
			e, _ = sc.s.Lookup(id(7))
			check()
			if got := travel(); got != want {
				t.Fatalf("replay hash %x, want %x", got, want)
			}
			t.Logf("reload at %v, return %v, hash %016x, max feet offset %.6f m", before, sc.pos(e), want, maxOffset)
		})
	}
}
