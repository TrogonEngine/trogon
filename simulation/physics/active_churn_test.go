package physics_test

import (
	"math/rand/v2"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// BenchmarkActiveChurn stirs the mixed heap from BenchmarkBodies. Four walls
// keep the bodies together even when the benchmark runs for many seconds.
func BenchmarkActiveChurn(b *testing.B) {
	sc := newScene(b)
	sc.floor()
	for i, x := range []float32{-6.5, 6.5} {
		sc.solid(9001+i, vec3{x, 5, 0}, ident(), box(vec3{.5, 5, 6}))
		sc.solid(9003+i, vec3{0, 5, x}, ident(), box(vec3{6, 5, .5}))
	}
	shapes := [...]physics.Collider{cube(.4), ball(.4), capsule(.25, .5), box(vec3{.5, .25, .4})}
	var bodies [500]world.Entity
	for i := range bodies {
		pos := vec3{(float32(i%10) - 4.5) * 1.1, .6 + 1.1*float32(i/100), (float32(i/10%10) - 4.5) * 1.1}
		bodies[i] = sc.body(1+i, pos, ident(), shapes[i%len(shapes)], sleepless)
	}

	// Change one fifth of the horizontal velocities each tick, leaving
	// gravity and the solver to handle vertical motion.
	rng := rand.New(rand.NewPCG(1, 2))
	tick := 0
	step := func() {
		for i := tick % 5; i < len(bodies); i += 5 {
			body := sc.rigid(bodies[i])
			body.LinearVelocity[0] = 6*rng.Float32() - 3
			body.LinearVelocity[2] = 6*rng.Float32() - 3
		}
		sc.tick(1)
		tick++
	}
	for range 120 {
		step()
	}
	b.ReportAllocs()
	entered := 0
	for b.Loop() {
		step()
		for _, contact := range sc.sp.Contacts() {
			if contact.Phase == physics.TriggerEnter {
				entered++
			}
		}
	}
	for i, e := range bodies {
		if sc.rigid(e).Sleeping {
			b.Fatalf("body %d fell asleep", i+1)
		}
	}
	if entered == 0 {
		b.Fatal("no new contacts")
	}
	b.ReportMetric(float64(len(bodies)), "awake")
	b.ReportMetric(float64(entered)/float64(b.N), "new-contacts/tick")
}
