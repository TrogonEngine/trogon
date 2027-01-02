package physics_test

import (
	"fmt"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// A 32 m square mesh is the only support for the walkers. Stagger their
// starts so they reach the triangle edges at different times.
func newMeshWalk(t testing.TB, cells int) (*scene, []world.Entity) {
	t.Helper()
	g := uuid.UUID{7}
	sc := newScene(t, meshes(g, grid(16, cells)))
	c := physics.DefaultCollider()
	c.Shape, c.Mesh = physics.ShapeMesh, g
	sc.solid(1, vec3{}, ident(), c)
	walkers := make([]world.Entity, 32)
	for i := range walkers {
		x := float32(i%7-3) * .17
		z := (float32(i) - 15.5) * .875
		walkers[i] = sc.character(i+2, vec3{x, .005, z})
	}
	sc.tick(2)
	if h, ok := sc.sp.RayCast(vec3{10, 2, 0}, vec3{0, -1, 0}, 3, 1); sc.sp.Loading() != 0 || !ok || h.Entity != id(1) {
		t.Fatal("mesh floor not ready", sc.sp.Loading(), h)
	}
	return sc, walkers
}

// Walk six metres per leg with a small sideways component to cross both
// grid and diagonal edges. Adjacent lanes travel in opposite directions.
func (sc *scene) meshWalkTick(walkers []world.Entity, tick int) {
	for i, e := range walkers {
		b := sc.char(e)
		b.Velocity[0], b.Velocity[2] = 3, .125
		if (tick/120+i)%2 != 0 {
			b.Velocity[0] = -3
		}
		if tick/120%2 != 0 {
			b.Velocity[2] = -.125
		}
		b.Velocity[1] -= 9.81 * dt
	}
	sc.tick(1)
}

func BenchmarkMeshWalk(b *testing.B) {
	for _, cells := range []int{16, 64} {
		b.Run(fmt.Sprintf("%dx%d", cells, cells), func(b *testing.B) {
			sc, walkers := newMeshWalk(b, cells)
			tick := 0
			for ; tick < 30; tick++ {
				sc.meshWalkTick(walkers, tick)
			}
			b.ReportAllocs()
			for b.Loop() {
				sc.meshWalkTick(walkers, tick)
				tick++
			}
		})
	}
}

func TestMeshWalkContacts(t *testing.T) {
	for _, cells := range []int{16, 64} {
		t.Run(fmt.Sprintf("%dx%d", cells, cells), func(t *testing.T) {
			sc, walkers := newMeshWalk(t, cells)
			start := make([]vec3, len(walkers))
			for i, e := range walkers {
				start[i] = sc.pos(e)
			}
			for tick := range 240 {
				sc.meshWalkTick(walkers, tick)
				for i, e := range walkers {
					b, p := sc.char(e), sc.pos(e)
					if !b.OnFloor || b.FloorNormal[1] < .999 || !near(p[1], .005, .005) {
						t.Fatalf("tick %d walker %d lost floor at %v, normal %v", tick, i, p, b.FloorNormal)
					}
					if tick == 119 && !near(p.Sub(start[i]).Len(), 6, .02) || tick == 239 && p.Sub(start[i]).Len() > .02 {
						t.Fatalf("tick %d walker %d moved from %v to %v", tick, i, start[i], p)
					}
				}
			}
		})
	}
}
