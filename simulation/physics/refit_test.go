package physics

import (
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

func TestStaticColliderActions(t *testing.T) {
	for shape := range 256 {
		for _, motion := range []uint8{physics.MotionStatic, physics.MotionKinematic, 2, 255} {
			for _, trigger := range []bool{false, true} {
				c := physics.Collider{Shape: uint8(shape), Motion: motion, Trigger: trigger}
				var want byte
				if c.Motion == physics.MotionStatic && !c.Trigger {
					switch c.Shape {
					case physics.ShapeBox:
						want = 2
					case physics.ShapeSphere, physics.ShapeCapsule:
						want = 1
					}
				}
				if got := colliderAction(&c); got != want {
					t.Fatalf("collider %+v: action %d, want %d", c, got, want)
				}
			}
		}
	}
}

func TestRefitEqualsFreshBuild(t *testing.T) {
	r := rand.New(rand.NewPCG(546, 987))
	for _, n := range []int{5, 7, 9, 31, 128, 517} {
		shapes := boxes(n, func(i int) vec3 { return vec3{float32(i % 16), 0, float32(i / 16)} }, vec3{.25, .5, .25})
		var cached bvh
		cached.build(shapes)
		for step := range 120 {
			if step < 20 {
				// A coherent translation must take the linear path.
				for i := range shapes {
					shapes[i].lo[1] += .5
					shapes[i].hi[1] += .5
				}
				if _, ok := cached.refit(shapes, 0); !ok {
					t.Fatalf("failed to reuse translated tree of %d", n)
				}
			} else {
				// Perturb axes, ties, split positions and leaf order.
				for range 1 + r.IntN(n) {
					i := r.IntN(n)
					c := vec3{float32(r.IntN(6)), float32(r.IntN(10)), float32(r.IntN(6))}
					shapes[i].lo, shapes[i].hi = c, add(c, vec3{1, 2, 1})
				}
				cached.build(shapes)
			}
			var fresh bvh
			fresh.build(shapes)
			if !slices.Equal(cached.idx, fresh.idx) || !slices.Equal(cached.nodes, fresh.nodes) {
				t.Fatalf("different tree for n=%d step=%d", n, step)
			}
		}
	}
}
