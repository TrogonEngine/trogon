package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// One station of the horizontal tube is behind the strip. Turn the tube
// ninety degrees and both stations see the floor sample. A centre shadow
// alone would see it at both orientations.
func TestTubeShadowSpan(t *testing.T) {
	sideBySide(t)
	for _, paged := range []bool{false, true} {
		s := newLightStage(t, paged)
		key := s.r.sceneKey(s.r.defMat.lit, true)
		key.Lighting = 1
		if err := s.r.Pipelines().Prewarm(key); err != nil {
			t.Fatal(err)
		}
		s.add(0, 0, 0, 8, 8)
		l := gfx.Light{Type: gfx.LightTube, Position: mgl32.Vec3{2, 3, 0}, Up: mgl32.Vec3{0, 0, 1}, Width: 3, Height: .12, Color: mgl32.Vec3{1, 1, 1}, Intensity: 7, Range: 25, Shadows: true}
		s.p.Lights = []gfx.Light{l}
		read := func() int { return int(s.draw(t)(32, 32)[0]) }
		open := read()
		s.add(1.42, 1.5, 0, .43, 3)
		along := read()
		s.p.Lights[0].Up = mgl32.Vec3{1, 0, 0}
		across := read()
		t.Logf("paged %v open %d along %d across %d", paged, open, along, across)
		if open < 40 || along < open/4 || along+8 >= open || along+8 >= across {
			t.Error("tube shadow failed to follow axis")
		}
		if splitTube(&l, 11) || !splitTube(&l, 12) {
			t.Error("incomplete cube allocation")
		}
	}
}

func TestReferenceTubeShadow(t *testing.T) {
	if testing.Short() {
		t.Skip("desktop GPU")
	}
	s := causticStage(t, 41, 41, Config{HardwareRayQueries: true})
	s.looksDown(6)
	s.p.Sun = gfx.DirectionalLight{}
	s.put(shapes.QuadMesh(), matte(1), mgl32.Vec3{}, mgl32.Vec3{5, 1, 5})
	s.p.Lights = []gfx.Light{{Type: gfx.LightTube, Position: mgl32.Vec3{2, 3, 0}, Up: mgl32.Vec3{0, 0, 1}, Width: 3, Height: .12, Color: mgl32.Vec3{1, 1, 1}, Intensity: 7, Range: 25, Shadows: true}}
	read := func() float32 {
		s.p.Frame++
		f, err := s.r.TraceReference(t.Context(), s.p, ReferenceSettings{Samples: 256, Bounces: 1})
		if err != nil {
			t.Fatal(err)
		}
		return f.Pixels[20*41+20].Direct[0]
	}
	open := read()
	// The strip blocks 0.45 m of the projected 1.5 m span.
	s.put(plate(), matte(0), mgl32.Vec3{1.42, 1.5, 0}, mgl32.Vec3{.45, 1, 3})
	along := read()
	s.p.Lights[0].Up = mgl32.Vec3{1, 0, 0}
	across := read()
	s.p.Lights[0].Shadows = false
	clear := read()
	t.Logf("transmission along %.4f across %.4f", along/open, across/clear)
	if !(open > .01 && along/open > .58 && along/open < .82 && across/clear > .97) {
		t.Fatal("wrong fractional tube coverage")
	}
}

func TestPanelFog(t *testing.T) {
	if testing.Short() {
		t.Skip("desktop GPU")
	}
	s := newIndirectStage(t, 64, 64, Config{DisableRayTracing: true, AntiAliasing: AAOff, NoBackgroundPrewarm: true})
	p := s.p
	p.Environment = gfx.Environment{NoBloom: true, Fog: weather.VolumetricFog{Density: .14, Steps: 48, Distance: 8}}
	p.Sun = gfx.DirectionalLight{}
	p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Color: mgl32.Vec4{1, 1, 1, 1}, Material: s.unlit(mgl32.Vec4{0, 0, 0, 1}), Transform: mgl32.Translate3D(0, 0, -8).Mul4(mgl32.Scale3D(6, 6, .1))}}
	for _, kind := range []gfx.LightType{gfx.LightRect, gfx.LightDisc} {
		p.Lights = []gfx.Light{{Type: kind, Position: mgl32.Vec3{2, 0, -4}, Direction: mgl32.Vec3{-1, 0, 0}, Color: mgl32.Vec3{1, 0, 0}, Intensity: 8, Range: 6, Width: 1.3, Height: .7, Volumetric: .6, Shadows: true}}
		read := func() int { p.Frame++; return int(s.draw().NRGBAAt(32, 32).R) }
		front := read()
		p.Lights[0].Direction[0] = 1
		back := read()
		p.Lights[0].TwoSided = true
		both := read()
		t.Logf("shape %d front %d back %d two-sided %d", kind, front, back, both)
		if min(front, both) < back+35 || s.r.frame.FogSlots[0][0] == 0 {
			t.Error("panel sidedness or shadow slot")
		}
	}
}

// Put a channel-excluded slab between a light and the floor. Check
// rejection through both faces, then add a real blocker behind it.
func TestTracedBlockerChannels(t *testing.T) {
	if testing.Short() {
		t.Skip("desktop GPU")
	}
	for _, native := range []bool{false, true} {
		s := causticStage(t, 33, 33, Config{HardwareRayQueries: native})
		s.looksDown(4)
		s.put(shapes.QuadMesh(), matte(.9), mgl32.Vec3{}, mgl32.Vec3{4, 1, 4})
		s.put(shapes.CubeMesh(), matte(0), mgl32.Vec3{1, 1, 0}, mgl32.Vec3{.4, .05, .5})
		s.put(shapes.CubeMesh(), matte(0), mgl32.Vec3{2, 2, 0}, mgl32.Vec3{.4, .05, .5})
		p := s.p
		p.Instances[0].Channels = 1
		read := func(a, b uint8) float32 {
			p.Instances[1].Channels = a
			p.Instances[2].Channels = b
			p.Frame++
			f, err := s.r.TraceReference(t.Context(), p, ReferenceSettings{Samples: 4, Bounces: 1})
			if err != nil {
				t.Fatal(err)
			}
			return f.Pixels[16*33+16].Direct[0]
		}
		directional := gfx.DirectionalLight{Direction: mgl32.Vec3{-1, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true, Channels: 1}
		for _, source := range []string{"sun", "moon", "lamp"} {
			p.Sun, p.Moon = gfx.DirectionalLight{}, gfx.DirectionalLight{}
			switch source {
			case "sun":
				p.Sun = directional
			case "moon":
				p.Moon = directional
			case "lamp":
				p.Lights = []gfx.Light{{Position: mgl32.Vec3{3, 3, 0}, Color: directional.Color, Intensity: 18, Range: 15, Channels: 1, Shadows: true}}
			}
			open, near, far, all := read(2, 4), read(1, 4), read(2, 1), read(0, 4)
			t.Logf("native requested %t %s excluded %.4f near %.4f far %.4f default %.4f", native, source, open, near, far, all)
			if !(open > .1 && max(near, far, all) < .001) {
				t.Fatal("blocker mask mismatch")
			}
		}
	}
}

// Move the shadow range across a fixed receiver. A traced moon stays
// occluded even when its last map ends well before the floor.
func TestTracedMoon(t *testing.T) {
	if testing.Short() {
		t.Skip("desktop GPU")
	}
	s := causticStage(t, 96, 96, Config{HardwareRayQueries: true, ShadowSize: 128})
	s.looksDown(4)
	s.put(shapes.QuadMesh(), matte(.9), mgl32.Vec3{}, mgl32.Vec3{4, 1, 4})
	s.put(shapes.CubeMesh(), matte(0), mgl32.Vec3{1, 1, 0}, mgl32.Vec3{.28, .05, 1})
	p := s.p
	p.Sun = gfx.DirectionalLight{Color: mgl32.Vec3{1, 0, 0}, Direction: mgl32.Vec3{1, -1, 0}, Shadows: true, Angle: -1}
	p.Moon = gfx.DirectionalLight{Color: mgl32.Vec3{0, 0, 1}, Direction: mgl32.Vec3{-1, -1, 0}, Shadows: true, Angle: -1, ShadowDistance: 8, Channels: 1}
	read := func() mgl32.Vec3 {
		pixels := s.settle(3)
		if !s.r.views[0].rtOn || s.r.frame.Soft[3] == 0 {
			t.Fatal("missing traced lighting")
		}
		return around(pixels, 48*96+48, 96, 2)
	}
	inside := read()
	p.Moon.ShadowDistance = 1
	past := read()
	p.Instances[1].Transform[14] = 2.5
	open := read()
	p.Instances[1].Transform[14] = 0
	p.Instances[1].Channels = 2
	other := read()
	p.Instances[1].Channels = 1
	p.Moon.Shadows = false
	off := read()
	t.Logf("moon inside %.4f beyond %.4f moved %.4f excluded %.4f disabled %.4f sun %.4f", inside[2], past[2], open[2], other[2], off[2], past[0])
	if !(min(open[2], other[2], off[2], past[0]) > .1 && max(inside[2], past[2]) < .03) {
		t.Fatal("moon visibility or sun isolation")
	}
}

func TestTracedProjectors(t *testing.T) {
	if testing.Short() {
		t.Skip("desktop GPU")
	}
	ies, _, err := ParseIES([]byte("TILT=NONE\n1 1000 1 3 5 1 2 0 0 0 1 1 50\n0 90 180\n0 90 180 270 360\n100 100 100 50 50 50 0 0 0 50 50 50 100 100 100"))
	if err != nil {
		t.Fatal(err)
	}
	halves := func(swap bool) []float32 {
		pix := make([]float32, 32*32*3)
		for j := range 32 * 32 {
			if (j%32 < 16) == swap {
				pix[3*j+2] = 1
			} else {
				pix[3*j] = 1
			}
		}
		return pix
	}
	image := &LightImage{Size: 32, Frames: [][]float32{halves(false), halves(true)}}
	s := causticStage(t, 97, 97, Config{LightImages: []*LightImage{image}, Projectors: []*Projector{ies}, GroundGrid: 8})
	p := s.p
	p.Environment.NoBloom = true
	mirror := matte(1)
	mirror.Roughness, mirror.Metallic = .045, 1
	s.put(shapes.CubeMesh(), mirror, mgl32.Vec3{0, 0, -3}, mgl32.Vec3{3, 3, .1})
	s.put(shapes.CubeMesh(), matte(1), mgl32.Vec3{0, 0, 7}, mgl32.Vec3{4, 4, .1})
	p.Lights = []gfx.Light{{Type: gfx.LightSpot, Position: mgl32.Vec3{0, 0, 4}, Direction: mgl32.Vec3{0, 0, 1}, Intensity: 12, Range: 12, Inner: .8, Outer: .9, Color: mgl32.Vec3{1, 1, 1}, Projector: 1, Channels: 0x80}}
	read := func() (mgl32.Vec3, mgl32.Vec3) {
		s.settle(1)
		waitRayLights(s.r)
		pixels := s.settle(3)
		if !s.r.views[0].rtOn || s.r.rt.coverage.lightAt == 0 {
			t.Fatal("projected ray tables inactive")
		}
		a, b := around(pixels, 48*97+38, 97, 1), around(pixels, 48*97+58, 97, 1)
		t.Logf("mirror left %v right %v", a, b)
		return a, b
	}
	a, b := read()
	if !(a[0] > .1 && a[0] > 4*b[0]) {
		t.Fatal("asymmetric IES distribution missing")
	}
	p.Lights[0].Projector, p.Lights[0].Image = 0, 1
	check := func(swap bool) {
		left, right := read()
		if swap {
			left, right = right, left
		}
		if !(left[2] > .1 && right[0] > .1 && left[2] > 4*left[0] && right[0] > 4*right[2]) {
			t.Fatal("missing or stale picture")
		}
	}
	check(false)
	if err := s.r.ShowLightImage(1, 1); err != nil {
		t.Fatal(err)
	}
	check(true)
	if err := s.r.UpdateLightImage(1, 1, halves(false)); err != nil {
		t.Fatal(err)
	}
	check(false)
	// A second view looks directly at the same wall, at the same
	// distance as the virtual camera. The camera's local X is reversed.
	p.Instances = p.Instances[1:]
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 0, -5.8}, mgl32.Vec3{0, 0, 7}, mgl32.Vec3{0, 1, 0})
	for _, scene := range []bool{false, true} {
		p.Frame++
		f, err := s.r.TraceReference(t.Context(), p, ReferenceSettings{Scene: scene, Samples: 8, Bounces: 1})
		if err != nil {
			t.Fatal(err)
		}
		a, b := f.Pixels[48*97+38].Direct, f.Pixels[48*97+58].Direct
		t.Logf("reference scene=%t left %v right %v", scene, a, b)
		if !(a[0] > .08 && a[2] < .01 && b[2] > .08 && b[0] < .01) {
			t.Fatal("reference lost picture")
		}
	}
}

func TestTracedThinFilm(t *testing.T) {
	if testing.Short() {
		t.Skip("desktop GPU")
	}
	s := causticStage(t, 41, 41, Config{HardwareRayQueries: true})
	p := s.p
	metal := matte(.3)
	metal.Metallic, metal.Roughness = 1, .045
	s.put(shapes.CubeMesh(), metal, mgl32.Vec3{0, 0, -3}, mgl32.Vec3{3, 3, .02})
	white := matte(0)
	white.Emissive = mgl32.Vec3{1, 1, 1}
	s.put(shapes.CubeMesh(), white, mgl32.Vec3{0, 0, 4}, mgl32.Vec3{8, 8, .1})
	read := func(nm float32, angle float32, scene, spectral bool) mgl32.Vec3 {
		metal.Optics = gfx.MaterialOptics{Film: 1, FilmIOR: 1.5, FilmThickness: nm}
		p.Instances[0].Transform = mgl32.Translate3D(0, 0, -3).Mul4(mgl32.HomogRotate3DY(angle)).Mul4(mgl32.Scale3D(3, 3, .02))
		p.Instances[0].Material = s.surface(metal)
		p.Frame++
		f, err := s.r.TraceReference(t.Context(), p, ReferenceSettings{Samples: 128, Bounces: 2, Scene: scene, Spectral: spectral})
		if err != nil {
			t.Fatal(err)
		}
		return f.Pixels[20*41+20].Beauty()
	}
	for _, mode := range [][2]bool{{}, {true, false}, {true, true}} {
		bare := read(0, 0, mode[0], mode[1])
		a := read(280, 0, mode[0], mode[1])
		b := read(420, 0, mode[0], mode[1])
		c := read(420, .35, mode[0], mode[1])
		t.Logf("scene/spectral %v bare %v 280 %v 420 %v tilted %v", mode, bare, a, b, c)
		if !(bare.Sub(mgl32.Vec3{.3, .3, .3}).Len() < .035 && a.Sub(b).Len() > .08 && b.Sub(c).Len() > .02 && min(a[0], b[0], c[0]) > .01) {
			t.Fatal("coated reflectance lost thickness or angle")
		}
	}
	// A bare mirror shows a tilted metal card behind the eye. The card
	// reflects a white side light on its next specular segment.
	mirror := matte(1)
	mirror.Roughness, mirror.Metallic = .045, 1
	p.Instances[0].Transform = mgl32.Translate3D(0, 0, -3).Mul4(mgl32.Scale3D(3, 3, .02))
	p.Instances[0].Material = s.surface(mirror)
	p.Instances[1].Transform = mgl32.Translate3D(0, 0, 3).Mul4(mgl32.HomogRotate3DY(.785398)).Mul4(mgl32.Scale3D(3, 3, .03))
	s.put(shapes.CubeMesh(), white, mgl32.Vec3{-4, 0, 3}, mgl32.Vec3{.1, 3, 3})
	reflected := func(nm float32) mgl32.Vec3 {
		metal.Optics.FilmThickness = nm
		p.Instances[1].Material = s.surface(metal)
		return around(s.settle(3), 20*41+20, 41, 1)
	}
	a, b := reflected(280), reflected(420)
	t.Logf("coated card in mirror 280 %v 420 %v", a, b)
	if !(a.Sub(b).Len() > .08) {
		t.Fatal("reflection lost film")
	}
}

func TestPanelStrand(t *testing.T) {
	s := pictured(t)
	desc := gfx.MaterialDesc{DoubleSided: true, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{.13, .08, .03, 1}, Roughness: .32, Optics: gfx.MaterialOptics{Strand: true}}}
	id, err := s.r.CreateMaterial(&desc)
	if err != nil {
		t.Fatal(err)
	}
	s.add(0, 0, 0, 6, 6).Material = id
	if err := s.r.PrewarmMaterials(); err != nil {
		t.Fatal(err)
	}
	s.p.Environment.Intensity = 0
	for _, kind := range []gfx.LightType{gfx.LightRect, gfx.LightDisc, gfx.LightTube} {
		l := gfx.Light{Type: kind, Position: mgl32.Vec3{2, 1, 0}, Direction: mgl32.Vec3{-2, -1, 0}, Up: mgl32.Vec3{0, 0, 1}, Width: .9, Height: .4, Color: mgl32.Vec3{1, 1, 1}, Intensity: 4, Range: 10}
		s.p.Lights = []gfx.Light{l}
		read := func(angle float32) int {
			s.p.Instances[0].Transform = mgl32.HomogRotate3DY(angle).Mul4(mgl32.Scale3D(6, 1, 6))
			return int(s.draw(t)(32, 32)[0])
		}
		along, across := read(0), read(1.5707963)
		t.Logf("source %d along %d across %d", kind, along, across)
		if across < along+20 || along < 1 {
			t.Error("lighting does not follow the fibre axis")
		}
	}
}
