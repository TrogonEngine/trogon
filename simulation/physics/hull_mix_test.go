package physics_test

import (
	"fmt"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Collider hulls and registered compounds rest on each other, whichever
// of the two moves.
func TestRegisteredCompoundMeetsColliderHulls(t *testing.T) {
	native := map[string]physics.Collider{"hull": hullOf(cubeMesh), "compound": compoundOf(pairMesh)}
	for name, c := range native {
		for _, moves := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/registered moves=%t", name, moves), func(t *testing.T) {
				sc := hullScene(t)
				reg := sc.compound(2, gate(t))
				below, above := c, reg
				if !moves {
					below, above = reg, c
				}
				// The lower one has its top at 0; the posts of the gate and
				// the cubes of the pair are 1 m from the middle.
				x := float32(0)
				if name == "hull" {
					x = 1
				}
				ids := [2]int{1, 2}
				low, high := float32(-.5), float32(1)
				if !moves {
					ids, low, high = [2]int{2, 1}, -1, .5
				}
				at := vec3{x, low, 0}
				up := vec3{0, high + .3, 0}
				if moves {
					at[0], up[0] = 0, 0
					if name == "hull" {
						sc.solid(3, vec3{-1, low, 0}, ident(), c)
						at[0] = 1
					}
				} else {
					at[0], up[0] = 0, x
				}
				sc.solid(ids[0], at, ident(), below)
				e := sc.body(ids[1], up, ident(), above, nil)
				sc.tick(240)
				sc.noneRefused()
				if p := sc.pos(e); !near(p[1], high, .03) || !near(p[0], up[0], .03) {
					t.Fatalf("at %v, want height %v", p, high)
				}
			})
		}
	}
}

// A fast registered compound stops at a thin collider hull, and two moving
// ones of each kind bounce apart.
func TestRegisteredCompoundSweepsColliderHulls(t *testing.T) {
	for name, c := range map[string]physics.Collider{"hull": hullOf(cubeMesh), "compound": compoundOf(pairMesh)} {
		t.Run(name, func(t *testing.T) {
			sc := hullScene(t)
			_ = sc.sp.SetGravity(vec3{})
			if name == "hull" { // one cube for each post
				sc.solid(1, vec3{-1, 0, 0}, ident(), c)
				sc.solid(5, vec3{1, 0, 0}, ident(), c)
			} else {
				sc.solid(1, vec3{}, ident(), c)
			}
			sc.tick(2) // build the hull
			e := sc.body(2, vec3{0, 0, 5}, ident(), sc.compound(2, gate(t)), func(b *physics.RigidBody) {
				b.LinearVelocity[2] = -300
			})
			for range 30 {
				sc.tick(1)
				if p := sc.pos(e); p[2] < .7 {
					t.Fatalf("went through to %v", p)
				}
			}
			var other world.Entity
			other = sc.body(3, vec3{20, 0, -2}, ident(), c, func(b *physics.RigidBody) { b.LinearVelocity[2] = 2 })
			x := float32(20)
			if name == "hull" {
				x = 21 // a post, not the gap, is in its way
			}
			sc.body(4, vec3{x, 0, 2}, ident(), sc.compound(4, gate(t)), func(b *physics.RigidBody) { b.LinearVelocity[2] = -2 })
			sc.tick(240)
			if v := sc.rigid(other).LinearVelocity; v[2] > 1.9 {
				t.Fatalf("they passed each other: %v", v)
			}
		})
	}
}

// Overlap queries see the parts of collider hulls, and their gaps.
func TestCompoundOverlapsColliderHulls(t *testing.T) {
	sc := hullScene(t)
	sc.solid(1, vec3{}, ident(), hullOf(cubeMesh))
	sc.solid(2, vec3{10, 0, 0}, ident(), compoundOf(pairMesh))
	sc.tick(1)
	probe := gate(t)[:1] // one post, 1 m to the left of its origin
	for _, c := range []struct {
		x    float32
		want int
	}{{1, 1}, {3, 0}, {10, 1}, {11, 0}, {12, 1}} {
		got, err := probe.Overlap(sc.sp, vec3{c.x, 0, 0}, ident(), physics.Filter{Mask: physics.AllLayers}, nil)
		if err != nil || len(got) != c.want {
			t.Errorf("x %v: %d overlaps, want %d (%v)", c.x, len(got), c.want, err)
		}
	}
}
