package physics_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

type corridor struct {
	name          string
	height, slope float32
}

var corridors = []corridor{
	{"level", 3, 0},
	{"low-ceiling", 1.92, 0},
	{"ramp", 1.92, .12},
}

// Parallel lanes separate the walkers. The floor and ceiling are parallel
// boxes, with height measured along the floor normal even on the ramp.
func (c corridor) lanes(sc *scene, n int) []world.Entity {
	turn := mgl32.QuatRotate(c.slope, vec3{0, 0, 1})
	normal := turn.Rotate(vec3{0, 1, 0})
	slab, wall := box(vec3{2.5, .125, 1}), box(vec3{.125, 1.5, 1})
	walkers := make([]world.Entity, n)
	for i := range walkers {
		base := vec3{0, 0, 3 * float32(i)}
		first := 5*i + 1
		sc.solid(first, base.Sub(normal.Mul(.125)), turn, slab)
		sc.solid(first+1, base.Add(normal.Mul(c.height+.125)), turn, slab)
		sc.solid(first+2, base.Add(vec3{-1.925, 1, 0}), ident(), wall)
		sc.solid(first+3, base.Add(vec3{1.925, 1, 0}), ident(), wall)
		walkers[i] = sc.character(first+4, base.Add(vec3{0, .01, 0}))
	}
	return walkers
}

// Walk 3.2 m per leg in a lane with 3 m of room for the capsule. Stagger
// the input so wall, floor and ceiling contacts occur throughout the run.
func (sc *scene) corridorTick(walkers []world.Entity, tick int) {
	for i, e := range walkers {
		body := sc.char(e)
		phase := tick + 7*i
		body.Velocity[0] = 3
		if phase/64%2 != 0 {
			body.Velocity[0] = -3
		}
		if phase%24 == 0 && body.OnFloor {
			body.Velocity[1] = 3
		}
		body.Velocity[1] -= 9.81 * dt
	}
	sc.tick(1)
}

func BenchmarkCapsuleCorridor(b *testing.B) {
	for _, c := range corridors {
		b.Run(c.name, func(b *testing.B) {
			sc := newScene(b)
			walkers := c.lanes(sc, 64)
			tick := 0
			for ; tick < 96; tick++ {
				sc.corridorTick(walkers, tick)
			}
			b.ReportAllocs()
			for b.Loop() {
				sc.corridorTick(walkers, tick)
				tick++
			}
		})
	}
}

func TestCapsuleCorridorContacts(t *testing.T) {
	for _, c := range corridors {
		t.Run(c.name, func(t *testing.T) {
			sc := newScene(t)
			walkers := c.lanes(sc, 4)
			normal := mgl32.QuatRotate(c.slope, vec3{0, 0, 1}).Rotate(vec3{0, 1, 0})
			contacts := make([]struct{ floor, ceiling, left, right int }, len(walkers))
			for tick := range 512 {
				sc.corridorTick(walkers, tick)
				if tick < 320 {
					continue
				}
				for i, e := range walkers {
					b, p := sc.char(e), sc.pos(e)
					feet := normal.Dot(p) + normal[1]*b.Radius - b.Radius
					head := c.height - normal.Dot(p) - normal[1]*(b.Radius+b.Height) - b.Radius
					if !(feet >= -.001 && head >= -.001 && p[0] >= -1.501 && p[0] <= 1.501) {
						t.Fatalf("tick %d: capsule escaped at %v, gaps below %g above %g", tick, p, feet, head)
					}
					if b.OnFloor && feet < .01 && b.FloorNormal.Dot(normal) > .999 {
						contacts[i].floor++
					}
					if head < .01 && near(b.Velocity.Dot(normal), 0, .001) {
						contacts[i].ceiling++
					}
					if p[0] < -1.49 && b.Velocity[0] == 0 {
						contacts[i].left++
					}
					if p[0] > 1.49 && b.Velocity[0] == 0 {
						contacts[i].right++
					}
				}
			}
			for i, hits := range contacts {
				if hits.floor == 0 || hits.left == 0 || hits.right == 0 || (hits.ceiling > 0) != (c.height < 2) {
					t.Errorf("walker %d late contacts %+v", i, hits)
				}
			}
		})
	}
}
