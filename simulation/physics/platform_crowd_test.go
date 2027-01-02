package physics_test

import (
	"fmt"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Each lane has a pair of moving walls 0.75 m apart. A 0.6 m character
// fits between them. A 0.25 m stroke exceeds the remaining clearance, so
// the character gets a push in the opposite direction on every tick.
func platformCrowd(sc *scene, n, riders int) (platforms, characters []world.Entity) {
	wall := kinematic(box(vec3{.125, 1, 1}))
	for i := range n / 2 {
		// Scatter the occupied lanes across a larger field of distant walls.
		cell := (37 * i) % (n / 2)
		x, z := float32(cell%32-16)*8, float32(cell/32-16)*8
		platforms = append(platforms,
			sc.solid(2*i+1, vec3{x - .5, 1, z}, ident(), wall),
			sc.solid(2*i+2, vec3{x + .5, 1, z}, ident(), wall))
		if i < riders {
			characters = append(characters, sc.character(n+i+1, vec3{x, 0, z}))
		}
	}
	return platforms, characters
}

func (sc *scene) slidePlatforms(platforms []world.Entity, dx float32) {
	for _, e := range platforms {
		sc.xf(e).Position[0] += dx
	}
	sc.tick(1)
}

func BenchmarkPlatformCrowd(b *testing.B) {
	for _, tc := range []struct{ walls, characters int }{{32, 8}, {256, 32}, {2048, 64}} {
		b.Run(fmt.Sprintf("%dx%d", tc.walls, tc.characters), func(b *testing.B) {
			sc := newScene(b)
			platforms, _ := platformCrowd(sc, tc.walls, tc.characters)
			sc.tick(1)
			sc.slidePlatforms(platforms, .25)
			sc.slidePlatforms(platforms, -.25)
			dx := float32(.25)
			b.ReportAllocs()
			for b.Loop() {
				sc.slidePlatforms(platforms, dx)
				dx = -dx
			}
		})
	}
}

func TestPlatformCrowdPushReplay(t *testing.T) {
	sc := newScene(t)
	platforms, characters := platformCrowd(sc, 256, 32)
	sc.char(characters[1]).Mask = 2 // the walls are on layer 1
	still := sc.pos(characters[1])
	sc.tick(1)
	saved, err := sc.w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	tick := sc.app.Clock().Tick()
	run := func() [3]uint64 {
		var hashes [3]uint64
		for k, dx := range [...]float32{.25, -.25, .25} {
			if k == 2 {
				// Open the first lane and sweep the other wall 1.25 m, past
				// the old capsule. Resolving only final overlaps misses it.
				sc.xf(platforms[1]).Position[1] += 4
				sc.xf(platforms[0]).Position[0] += 1
			}
			sc.slidePlatforms(platforms, dx)
			if got := sc.pos(characters[1]); got != still {
				t.Fatalf("stroke %d pushed masked character from %v to %v", k, still, got)
			}
			for i, e := range characters {
				if i == 1 {
					continue
				}
				wall, sign := platforms[2*i], float32(1)
				if dx < 0 {
					wall, sign = platforms[2*i+1], -1
				}
				p, w := sc.pos(e), sc.pos(wall)
				gap := sign*(p[0]-w[0]) - .125 - sc.char(e).Radius
				if !(gap >= 0 && gap < .01) || p[1] != 0 || p[2] != w[2] {
					t.Fatalf("stroke %d, lane %d: feet %v, wall %v, gap %g", k, i, p, w, gap)
				}
			}
			hashes[k] = sc.w.StateHash()
		}
		return hashes
	}
	want := run()
	if err := sc.w.RestoreResources(saved); err != nil {
		t.Fatal(err)
	}
	sc.app.Clock().Restore(tick)
	// Restoring invalidates entity handles, but preserves their IDs.
	n := 1
	for _, group := range [][]world.Entity{platforms, characters} {
		for i := range group {
			e, ok := sc.s.Lookup(id(n))
			if !ok {
				t.Fatalf("entity %d missing after restore", n)
			}
			group[i] = e
			n++
		}
	}
	if got := run(); got != want {
		t.Fatalf("restored strokes produced %x, want %x", got, want)
	}
}
