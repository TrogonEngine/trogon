package effects

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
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

// A premultiplied colour is not scaled by its alpha when it is drawn, so an
// opacity curve scales it.
func TestGraphPremultipliedOpacity(t *testing.T) {
	for blend, want := range map[gfx.ParticleBlend]mgl32.Vec4{gfx.ParticleAlpha: {.5, .25, 0, .25}, gfx.ParticlePremultiplied: {.125, .0625, 0, .25}} {
		g := Graph{Emitters: []Template{{Name: "a", Source: gfx.GPUEmitter{Count: 1, Lifetime: 60, Color: mgl32.Vec4{.5, .25, 0, 1}}, Look: gfx.ParticleLook{Blend: blend}}}}
		g.Clips = []Clip{{Event: "a", Duration: 60, Opacity: []Key{{0, .25}}}}
		p := gfx.FramePacket{}
		if err := g.Append(&p, []Event{{Name: "a"}}); err != nil {
			t.Fatal(err)
		}
		if got := p.GPUEmitters[0].Color; got != want {
			t.Errorf("blend %d: %v, want %v", blend, got, want)
		}
	}
}
