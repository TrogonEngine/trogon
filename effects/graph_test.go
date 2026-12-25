package effects

import (
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"math"
	"slices"
	"testing"
)

func TestGraphReplay(t *testing.T) {
	g := Showcase()
	c := g.Clips[0]
	c.Delay = 5
	c.Template = 1
	c.Speed = []Key{{0, 0}, {12, 2}}
	g.Clips = append(g.Clips, c)
	events := []Event{{Name: "Explosion", Tick: 10, Seed: 6}, {Name: "Rain", Tick: 60}, {Name: "Rain", Tick: 70}}
	sample := func(tick uint64) []gfx.GPUEmitter {
		p := gfx.FramePacket{Tick: tick, Alpha: .5}
		if err := g.Append(&p, events); err != nil {
			t.Fatal(err)
		}
		if tick == 75 && len(p.Looks) != 1 {
			t.Fatal("look reuse")
		}
		return p.GPUEmitters
	}
	if len(sample(9)) != 0 || len(sample(14)) != 1 || len(sample(75)) != 3 || len(sample(310)) != 0 {
		t.Fatal("event edges")
	}
	a := sample(20)
	if len(a) != 2 || a[1].StartTick != 15 || math.Abs(float64(a[1].Velocity[1]-1.25*11/12)) > 1e-5 {
		t.Fatal(a)
	}
	sample(150)
	if !slices.Equal(a, sample(20)) {
		t.Fatal("different on replay")
	}
	for _, bad := range [][]Key{{{0, 1}, {0, 2}}, {{0, -1}}, {{0, float32(math.NaN())}}, {{241, 1}}} {
		g.Clips[0].Size = bad
		if err := g.Validate(); err == nil {
			t.Fatal("accepted invalid keys", bad)
		}
	}
}
