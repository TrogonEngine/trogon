package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestCausticAxes(t *testing.T) {
	p := &gfx.FramePacket{Sun: gfx.DirectionalLight{Direction: mgl32.Vec3{0, -2, 0}}, Lights: []gfx.Light{{Position: mgl32.Vec3{-30, 0, 0}, Range: 50}}}
	near := func(glass bool, at mgl32.Vec3) bool {
		c := causticPipelines{casters: []causticCaster{{sphere: mgl32.Vec4{0, 0, 0, 1}, glass: glass}},
			lamps: []causticLamp{{index: 0}, {index: -1}, {index: causticSky}, {index: causticMesh}}}
		c.causticAxes(p)
		for i := range c.axes {
			if s := at.Vec4(.5); c.axes[i].touches(&s) {
				return true
			}
		}
		return false
	}
	for _, c := range []struct {
		at           mgl32.Vec3
		glass, metal bool
	}{
		{mgl32.Vec3{0, 5000, 1.4}, true, true},   // in the sun's way
		{mgl32.Vec3{0, 5000, 1.6}, false, false}, // beside it
		{mgl32.Vec3{0, -40, 0}, true, false},     // below: a mirror casts a shadow there
		{mgl32.Vec3{-29, 0, 1}, true, true},      // before the lamp
		{mgl32.Vec3{-33, 0, 0}, false, false},    // behind it
		{mgl32.Vec3{19, 0, 0}, true, false},
		{mgl32.Vec3{23, 0, 0}, false, false}, // out of its range
		{mgl32.Vec3{6, 0, 6}, true, true},    // close
	} {
		if g, m := near(true, c.at), near(false, c.at); g != c.glass || m != c.metal {
			t.Errorf("%v: near glass %v and metal %v, want %v and %v", c.at, g, m, c.glass, c.metal)
		}
	}
}

// What changes the light that arrives, without a caster or a light that
// moves, must not leave the old caustic on the floor.
func TestCausticHistory(t *testing.T) {
	plate := gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1, Optics: gfx.MaterialOptics{SolidGlass: true}}
	dark := plate
	dark.BaseColor = mgl32.Vec4{.02, .02, .02, 1}
	skinned := shapes.CubeMesh()
	skinned.Skin = make([]gfx.Influence, len(skinned.Vertices)/6)
	for i := range skinned.Skin {
		skinned.Skin[i].Weights[0] = 1
	}
	for _, what := range []string{"colour", "pose", "material", "blocker"} {
		s := causticStage(t, 128, 128, Config{})
		s.looksDown(6)
		s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{0, -.1, 0}, mgl32.Vec3{6, .1, 6})
		s.p.Environment.Caustics = gfx.Caustics{Photons: 1 << 16}
		s.p.Environment.LightTracing = gfx.LightTracing{Mode: gfx.TracedDirect}
		s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{-.8, -.6, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true, Angle: -1}
		at := s.floorPixel(0, 0)
		mesh := shapes.CubeMesh()
		if what == "pose" {
			mesh = skinned
		}
		s.put(mesh, plate, mgl32.Vec3{1.6, 1.2, 0}, mgl32.Vec3{.5, .06, .6})
		var change func()
		switch what {
		case "colour":
			change = func() { s.p.Instances[1].Color = mgl32.Vec4{.02, .02, .02, 1} }
		case "pose":
			pal, joints := s.p.AddPalette(1)
			joints[0] = mgl32.Ident4()
			s.p.Instances[1].Palette = pal
			change = func() { s.p.Joints[0] = mgl32.Translate3D(0, 0, 3) }
		case "material":
			// Two casters: no single beam to follow.
			s.put(shapes.CubeMesh(), plate, mgl32.Vec3{1.6, 1.2, 2}, mgl32.Vec3{.2, .06, .2})
			id := s.surface(dark)
			change = func() { s.p.Instances[1].Material = id }
		case "blocker":
			// A board outside the picture.
			s.put(shapes.CubeMesh(), matte(.5), mgl32.Vec3{8, 6, 6}, mgl32.Vec3{1, .05, 1.2})
			change = func() { s.p.Instances[2].Transform[14] = 0 }
		}
		before := around(s.focused(150), at, s.w, 2)
		g := &s.r.views[0].caustics
		if g.still < 100 {
			t.Errorf("%s: a still scene counts %d still frames", what, g.still)
		}
		if n := testing.AllocsPerRun(20, func() { g.way.changed(s.r, s.p) }); n != 0 {
			t.Errorf("%s: %v allocations a frame", what, n)
		}
		change()
		after := around(s.settle(3), at, s.w, 2)
		for range 80 {
			s.settle(1)
		}
		settled := around(s.settle(1), at, s.w, 2)
		t.Log(what, "before", before[1], "after 3 frames", after[1], "settled", settled[1], "still", g.still)
		if before[1] < .3 || mgl32.Abs(after[1]-settled[1]) > .05*mgl32.Abs(before[1]) {
			// The pose lets the sun back in at the old place.
			t.Errorf("%s: %v three frames after the change, %v later", what, after, settled)
		}
		if g.still < 60 {
			t.Errorf("%s: history stays short, %d still frames", what, g.still)
		}
	}
}

func BenchmarkCausticWay(b *testing.B) {
	r := &Renderer{}
	p := &gfx.FramePacket{Sun: gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}}}
	for i := range 10000 {
		at := mgl32.Vec3{float32(i % 100), 0, float32(i / 100)}
		p.Instances = append(p.Instances, gfx.Instance{Transform: mgl32.Translate3D(at[0], at[1], at[2])})
		r.spheres = append(r.spheres, at.Vec4(.5))
		r.rt.instOrder = append(r.rt.instOrder, int32(i))
	}
	for i := range causticMaxCasters {
		r.caustics.casters = append(r.caustics.casters, causticCaster{sphere: mgl32.Vec4{float32(i) * 4, 0, 50, .3}, glass: true})
	}
	for i := range causticMaxLamps {
		p.Lights = append(p.Lights, gfx.Light{Position: mgl32.Vec3{float32(i) * 20, 5, 50}, Range: 20})
		r.caustics.lamps = append(r.caustics.lamps, causticLamp{index: i})
	}
	r.caustics.lamps = append(r.caustics.lamps, causticLamp{index: -1})
	var w causticWay
	b.Run("still", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			w.changed(r, p)
		}
	})
	b.Run("moved light", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			p.Lights[0].Position[0] += .001
			w.changed(r, p)
		}
	})
}
