package physics

import (
	"math"
	"math/rand/v2"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Deriving the new bounds by adding a position delta to the last tick's
// bounds loses bits, especially after a return from a distant position.
func TestSeenTranslatedBox(t *testing.T) {
	e, id := world.MakeEntity(1, 1), uuid.UUID{5}
	rng := rand.New(rand.NewPCG(42, 9))
	vector := func() vec3 { return vec3{rng.Float32() - .5, rng.Float32() - .5, rng.Float32() - .5} }
	nz := math.Float32frombits(1 << 31)
	var sp space
	c, g := physics.DefaultCollider(), world.IdentityGlobal()
	for i := range 256 {
		c.Motion = uint8(i % 2)
		c.Trigger = i%3 == 0
		c.Center = vector()
		g.Scale = scale(vector(), 8)
		g.Rotation = quat{W: rng.Float32(), V: vector()}
		if i%4 == 0 {
			g.Rotation = quat{W: 1}
		}
		for _, pos := range [...]vec3{{1 << 26, 0, -1 << 26}, vector(), {nz, 0, nz}, {0, nz, 0}} {
			g.Position = pos
			sp.visitedWas, sp.visited = sp.visited, 0
			in, reused := sp.seen(e, id, &c, &g)
			m := &sp.colliders[0]
			var want shape
			fromCollider(&want, &c, g.Position, g.Rotation, g.Scale)
			want.id = id
			got := &m.sh
			if reused || in.scanAt != -1 || in.scanRev != 0 || m.massOK || !same3(in.g.Position, pos) {
				t.Fatalf("stale input after translation %d to %v", i, pos)
			}
			if *got != want || !same3(got.center, want.center) || !same3(got.lo, want.lo) || !same3(got.hi, want.hi) {
				t.Fatalf("case %d: moved box %+v, rebuilt %+v", i, got, want)
			}
			if c.Motion == physics.MotionKinematic && m.turn != normQuat(g.Rotation) {
				t.Fatalf("case %d: stale platform rotation", i)
			}
			in.scanAt, in.scanRev, m.massOK = 8, 10, true
			sp.visitedWas, sp.visited = sp.visited, 0
			if _, ok := sp.seen(e, id, &c, &g); !ok {
				t.Fatal("stationary box not reused")
			}
		}
	}
}
