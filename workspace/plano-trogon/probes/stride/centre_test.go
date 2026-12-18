package crowd_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/characters/presence"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/trogon/cmd/internal/crowd"
)

// Independently simulate the same 100 characters in two worlds. Disable
// only the final leg correction on the second cast, retaining all movement.
func TestCentresUnaffected(t *testing.T) {
	a, b := start(t, setup{seed: 42}), start(t, setup{seed: 42})
	b.crowd.ProbeSkipLegs = true
	f, err := os.Create(filepath.Join(os.Getenv("TROGON_STRIDE_OUT"), "centres.txt"))
	if err != nil {
		t.Fatal(err)
	}
	joint := a.joint(t, "foot.l")
	foot := func(g *game) mgl32.Vec3 {
		c, _ := presence.Of(g.w)
		e := c.Joints(crowd.PersonID(0), nil)[joint]
		return g.s.Get(e, world.GlobalTransformComponentID).(*world.GlobalTransform).Position
	}
	changed := 0
	for tick := 1; tick <= 600; tick++ {
		a.tick()
		b.tick()
		if tick > 1 && foot(a) != foot(b) {
			changed++
		}
		hashes := [2]uint64{}
		for which, g := range []*game{a, b} {
			h := core.NewStateHasher(0)
			for i := range crowd.People {
				for _, v := range g.place(i).Position {
					h.Float32(v)
				}
			}
			hashes[which] = h.Sum64()
		}
		if hashes[0] != hashes[1] || a.w.StateHash() != b.w.StateHash() {
			t.Fatalf("centre or state differs on tick %d", tick)
		}
		if _, err := fmt.Fprintf(f, "%d %016x %016x %016x\n", tick, hashes[0], hashes[1], a.w.StateHash()); err != nil {
			t.Fatal(err)
		}
	}
	if changed < 500 {
		t.Fatalf("leg control only changed %d ticks", changed)
	}
	t.Logf("one hundred centres matched over 600 ticks, left foot changed on %d ticks", changed)
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}
