package physics_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Tilt the same 64x64 grid as BenchmarkMeshWalk around an oblique axis.
// Neither the grid edges nor their diagonals are horizontal.
func newMeshIncline(t testing.TB) (*scene, []world.Entity) {
	t.Helper()
	sc, walkers := newMeshWalk(t, 64)
	floor, ok := sc.s.Lookup(id(1))
	if !ok {
		t.Fatal("missing mesh floor")
	}
	turn := mgl32.QuatRotate(.15, vec3{1, 0, 2}.Normalize())
	sc.xf(floor).Rotation = turn
	for _, e := range walkers {
		// Rotate the centre of the lower cap, keeping the character upright.
		foot := vec3{0, sc.char(e).Radius, 0}
		sc.xf(e).Position = turn.Rotate(sc.pos(e).Add(foot)).Sub(foot)
	}
	sc.tick(2)
	return sc, walkers
}

func BenchmarkMeshIncline(b *testing.B) {
	sc, walkers := newMeshIncline(b)
	for tick := range 30 {
		sc.meshWalkTick(walkers, tick)
	}
	b.ReportAllocs()
	for tick := 30; b.Loop(); tick++ {
		sc.meshWalkTick(walkers, tick)
	}
}

func TestMeshInclineContacts(t *testing.T) {
	sc, walkers := newMeshIncline(t)
	floor, _ := sc.s.Lookup(id(1))
	normal := sc.xf(floor).Rotation.Rotate(vec3{0, 1, 0})
	start := make([]vec3, len(walkers))
	for i, e := range walkers {
		start[i] = sc.pos(e)
	}
	for tick := range 480 {
		sc.meshWalkTick(walkers, tick)
		phase := (tick + 1) % 240
		leg := float32(min(phase, 240-phase)) * dt
		for i, e := range walkers {
			b, p := sc.char(e), sc.pos(e)
			gap := normal.Dot(p) + normal[1]*b.Radius - b.Radius
			if !b.OnFloor || b.FloorNormal.Dot(normal) < .999 || !near(gap, .005, .005) {
				t.Fatalf("tick %d walker %d at %v, floor gap %g, normal %v", tick, i, p, gap, b.FloorNormal)
			}
			dx := 3 * leg
			if i%2 != 0 {
				dx = -dx
			}
			d := p.Sub(start[i])
			if !near(d[0], dx, .02) || !near(d[2], .125*leg, .02) {
				t.Fatalf("tick %d walker %d moved %v, want horizontal displacement %g, %g", tick, i, d, dx, .125*leg)
			}
		}
	}
}
