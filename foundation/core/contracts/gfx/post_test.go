package gfx

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestPostProcessMix(t *testing.T) {
	a := PostProcess{Flare: Flare{Strength: 2}, Ink: Ink{Strength: 1, Width: 4, Fade: 50}, Tables: TableMixes{{1, 1}}}
	b := PostProcess{Flare: Flare{Strength: 1, Threshold: 10}, Halftone: Halftone{Strength: .5, Size: 12}, Tables: TableMixes{{2, .5}, {1, .5}}}
	if a.Mix(b, 0) != a || a.Mix(b, 1) != b {
		t.Fatal("the ends are not the looks themselves")
	}
	m := a.Mix(b, .5)
	if m.Flare.Strength != 1.5 || m.Flare.Threshold != 8 {
		t.Error("flare", m.Flare) // a's threshold is the natural 6
	}
	// What only one of them has fades by its strength and keeps its shape.
	if m.Ink.Strength != .5 || m.Ink.Width != 4 || m.Halftone.Strength != .25 || m.Halftone.Size != 12 {
		t.Error(m.Ink, m.Halftone)
	}
	if m.Tables != (TableMixes{{1, .75}, {2, .25}}) {
		t.Error("tables", m.Tables)
	}
	if !m.Valid() {
		t.Error("the mix is invalid")
	}
	// Past the limit the least one goes.
	many := PostProcess{Tables: TableMixes{{1, .4}, {2, .3}, {3, .2}, {4, .1}}}
	if m = many.Mix(PostProcess{Tables: TableMixes{{5, 1}}}, .5); m.Tables != (TableMixes{{5, .5}, {1, .2}, {2, .15}, {3, .1}}) {
		t.Error("five tables", m.Tables)
	}
	if n := testing.AllocsPerRun(100, func() { m = a.Mix(b, .3) }); n != 0 {
		t.Error(n, "allocations")
	}
}

func TestPostProcessValid(t *testing.T) {
	nan := float32(math.NaN())
	for _, p := range []PostProcess{{Flare: Flare{Strength: -1}}, {Flare: Flare{Strength: 1, Ghosts: 2}}, {Halation: Halation{Radius: .1}},
		{LocalExposure: LocalExposure{Shadows: 1.1}}, {LocalExposure: LocalExposure{Detail: nan}}, {Tables: TableMixes{{1, .6}, {2, .6}}},
		{Painterly: Painterly{Size: 20}}, {Ink: Ink{Color: mgl32.Vec3{0, nan}}}, {PixelArt: PixelArt{Levels: 65}}, {Halftone: Halftone{Angle: nan}}} {
		if p.Valid() {
			t.Errorf("accepted %+v", p)
		}
	}
	if p := (PostProcess{}); !p.Valid() || p.Settled() != p {
		t.Error("the zero look")
	}
	c := DefaultScenePostVolume()
	if p := c.Look(0); p != (PostProcess{}) {
		t.Error("a new gfx.post_volume changes the picture", p)
	}
	v := PostProcessVolume{Radius: 2, BlendRadius: 2, Weight: 1}
	if !v.Valid() || v.Influence(mgl32.Vec3{1}) != 1 || v.Influence(mgl32.Vec3{3}) != .5 || v.Influence(mgl32.Vec3{4}) != 0 {
		t.Error("influence", v.Influence(mgl32.Vec3{3}))
	}
	h := HeatVolume{Transform: mgl32.Ident4(), Strength: 1}
	if !h.Valid() {
		t.Error("heat")
	}
	if h.Strength = nan; h.Valid() {
		t.Error("heat of NaN")
	}
}
