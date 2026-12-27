package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/gfx/ibl"
	"github.com/trogonengine/trogon/render/testscene"
)

// clearPlate is solid glass that bends nothing: the photons through it have
// to replace exactly the straight light it takes away.
func clearPlate() gfx.MaterialParams {
	return gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1, Optics: gfx.MaterialOptics{SolidGlass: true}}
}

// objectLight sums what an object shows.
func objectLight(f *ReferenceFrame, object uint32) (direct, indirect mgl32.Vec3) {
	for _, p := range f.Pixels {
		if p.Object == object {
			direct, indirect = direct.Add(p.Direct), indirect.Add(p.Indirect)
		}
	}
	return direct, indirect
}

// A window pane gets no photons of its own, but light goes through it to
// the glass that does.
func TestReferenceCausticPane(t *testing.T) {
	s := referenceCausticStage(t)
	s.put(testscene.CubeMesh(), clearPlate(), mgl32.Vec3{1.6, 1.2, 0}, mgl32.Vec3{.5, .06, .6})
	lamp := gfx.Light{Color: mgl32.Vec3{1, 1, 1}, Position: mgl32.Vec3{4, 3, 0}, Range: 40, Intensity: 20, Radius: .001, Shadows: true}
	area := lamp
	area.Type, area.Direction, area.Width, area.Height = gfx.LightRect, mgl32.Vec3{-.8, -.6, 0}, .1, .1
	sun := s.p.Sun
	pane := gfx.MaterialParams{BaseColor: mgl32.Vec4{.5, 1, .25, 1}, GlassIOR: 1.0001}
	thick := pane
	thick.GlassIOR, thick.Optics.SolidGlass = 1, true
	for _, c := range []struct {
		name   string
		sun    gfx.DirectionalLight
		lights []gfx.Light
		at     mgl32.Vec3
		scene  bool
	}{
		{"lamp", gfx.DirectionalLight{}, []gfx.Light{lamp}, mgl32.Vec3{3.2, 2.4, 0}, false},
		{"scene lamp", gfx.DirectionalLight{}, []gfx.Light{lamp}, mgl32.Vec3{3.2, 2.4, 0}, true},
		{"rectangle", gfx.DirectionalLight{}, []gfx.Light{area}, mgl32.Vec3{3.2, 2.4, 0}, true},
		{"sun", sun, nil, mgl32.Vec3{3.2, 2.4, 0}, false},
		// So close that it is inside the sphere the sunlight aims at.
		{"sun near", sun, nil, mgl32.Vec3{1.7, 1.45, 0}, false},
	} {
		s.p.Sun, s.p.Lights = c.sun, c.lights
		s.p.Instances = s.p.Instances[:2]
		s.put(testscene.CubeMesh(), pane, c.at, mgl32.Vec3{1, .01, 1})
		cfg := ReferenceSettings{Samples: 16, Bounces: 1, Centred: true, Seed: 83, Scene: c.scene}
		off, _ := objectLight(captureCaustics(t, s, cfg), 1)
		cfg.Caustics = ReferenceCaustics{Photons: 1 << 16, Radius: .08}
		on, photons := objectLight(captureCaustics(t, s, cfg), 1)
		removed := off.Sub(on)
		t.Log(c.name, "straight light removed", removed, "photons", photons)
		for k := range 3 {
			if !(removed[k] > 1 && math.Abs(float64(photons[k]/removed[k]-1)) < .08) {
				t.Errorf("%s: %v of straight light became %v", c.name, removed, photons)
				break
			}
		}
	}
	// A luminous mesh has no straight term to compare with: a clear pane
	// must leave its photons alone. An opaque board must stop them.
	s.p.Sun, s.p.Lights = gfx.DirectionalLight{}, nil
	s.p.Instances = s.p.Instances[:2]
	glow := matte(0)
	glow.Emissive = mgl32.Vec3{200, 200, 200}
	s.put(testscene.QuadMesh(), glow, mgl32.Vec3{4, 3, 0}, mgl32.Vec3{.1, 1, .1})
	cfg := ReferenceSettings{Samples: 1, Bounces: 1, Centred: true, Seed: 83, Caustics: ReferenceCaustics{Photons: 1 << 16, Radius: .08, Emissive: true}}
	_, open := objectLight(captureCaustics(t, s, cfg), 1)
	pane.BaseColor = mgl32.Vec4{1, 1, 1, 1}
	s.put(testscene.CubeMesh(), pane, mgl32.Vec3{3.2, 2.4, 0}, mgl32.Vec3{1, .01, 1})
	_, glazed := objectLight(captureCaustics(t, s, cfg), 1)
	s.p.Instances = s.p.Instances[:3]
	s.put(testscene.CubeMesh(), matte(.8), mgl32.Vec3{3.2, 2.4, 0}, mgl32.Vec3{1, .01, 1})
	_, shut := objectLight(captureCaustics(t, s, cfg), 1)
	t.Log("mesh", open, "behind a pane", glazed, "behind a board", shut)
	if !(open[1] > 1 && math.Abs(float64(glazed[1]/open[1]-1)) < .03) || shut[1] > .02*open[1] {
		t.Error("a pane or board changes the light of a mesh wrongly")
	}
}

// The real-time photons share the shader and the pane.
func TestCausticPane(t *testing.T) {
	s := causticStage(t, 128, 128, Config{})
	s.looksDown(6)
	s.put(testscene.CubeMesh(), matte(.8), mgl32.Vec3{0, -.1, 0}, mgl32.Vec3{6, .1, 6})
	s.put(testscene.CubeMesh(), clearPlate(), mgl32.Vec3{1.6, 1.2, 0}, mgl32.Vec3{.5, .06, .6})
	s.p.Lights = []gfx.Light{{Color: mgl32.Vec3{1, 1, 1}, Position: mgl32.Vec3{4, 3, 0}, Range: 40, Intensity: 20, Radius: .001, Shadows: true}}
	s.p.Environment.LightTracing = gfx.LightTracing{Mode: gfx.TracedFull, Bounces: 1, History: 256}
	s.p.Environment.Caustics = gfx.Caustics{Photons: 1 << 17}
	at := s.floorPixel(0, 0) // under the plate as the lamp sees it
	open := around(s.focused(60), at, s.w, 3)
	s.put(testscene.CubeMesh(), gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1.0001}, mgl32.Vec3{3.2, 2.4, 0}, mgl32.Vec3{1, .01, 1})
	glazed := around(s.focused(60), at, s.w, 3)
	t.Log("open", open, "behind a pane", glazed)
	if !(open[1] > .01 && math.Abs(float64(glazed[1]/open[1]-1)) < .06) {
		t.Error("a clear pane changes the light behind the glass")
	}
}

// withExtras captures until the program that knows light channels is built.
func withExtras(t *testing.T, s *stage) {
	t.Helper()
	for range 600 {
		s.settle(1)
		if s.r.lightExtras.on && !s.r.incomplete {
			return
		}
	}
	t.Fatal("no light channels")
}

func TestReferenceCausticChannels(t *testing.T) {
	s := referenceCausticStage(t)
	s.put(testscene.CubeMesh(), clearPlate(), mgl32.Vec3{1.6, 1.2, 0}, mgl32.Vec3{.5, .06, .6})
	s.p.Sun.Channels = 1
	lamp := gfx.Light{Color: mgl32.Vec3{1, 1, 1}, Position: mgl32.Vec3{4, 3, 0}, Range: 40, Intensity: 20, Radius: .001, Shadows: true, Channels: 1}
	sun := s.p.Sun
	for _, scene := range []bool{false, true} {
		for _, c := range []struct {
			name         string
			sun          gfx.DirectionalLight
			lights       []gfx.Light
			floor, plate uint8
		}{
			{"sun, floor outside", sun, nil, 2, 1},
			{"lamp, floor outside", gfx.DirectionalLight{}, []gfx.Light{lamp}, 2, 1},
			// The light goes past the plate, so there is nothing to focus.
			{"sun, plate outside", sun, nil, 1, 2},
			{"lamp, plate outside", gfx.DirectionalLight{}, []gfx.Light{lamp}, 1, 2},
		} {
			s.p.Sun, s.p.Lights = c.sun, c.lights
			s.p.Instances[0].Channels, s.p.Instances[1].Channels = c.floor, c.plate
			withExtras(t, s)
			cfg := ReferenceSettings{Samples: 1, Bounces: 1, Centred: true, Seed: 83, Scene: scene, Caustics: ReferenceCaustics{Photons: 1 << 16, Radius: .08}}
			direct, photons := objectLight(captureCaustics(t, s, cfg), 1)
			t.Log("scene", scene, c.name, "direct", direct[1], "photons", photons[1])
			if (direct[1] > 1) != (c.floor == 1) || photons != (mgl32.Vec3{}) {
				t.Errorf("scene %t %s: direct %v, photons %v", scene, c.name, direct, photons)
			}
		}
	}
	// The real-time photons follow the same rule.
	s.p.Sun, s.p.Lights = sun, nil
	s.p.Instances[0].Channels, s.p.Instances[1].Channels = 2, 1
	at := s.floorPixel(0, 0)
	s.p.Environment.Caustics = gfx.Caustics{Photons: 1 << 14}
	if c := around(s.focused(20), at, s.w, 3); c[1] > .001 {
		t.Error("real-time sunlight on a floor outside its channels", c)
	}
}

// Photons bring the diffuse share of a surface. What its gloss reflects of
// the sky or of a lamp behind glass has to stay in the paths.
func TestReferenceCausticGloss(t *testing.T) {
	s := referenceCausticStage(t)
	p := s.p
	p.Instances, p.Sun = nil, gfx.DirectionalLight{}
	env := bakedSky(16, 1)
	for _, set := range [][6][]byte{env.Specular[0], env.Irradiance} {
		for _, b := range set {
			for i := 0; i+8 <= len(b); i += 8 {
				for k := range 3 {
					ibl.PutF16(b[i+2*k:], 1)
				}
			}
		}
	}
	sky := p.Environment
	sky.IBL, sky.Intensity = env, 1
	dark := p.Environment
	s.put(testscene.CubeMesh(), gfx.MaterialParams{BaseColor: mgl32.Vec4{.8, .8, .8, 1}, Metallic: .9, Roughness: .1}, mgl32.Vec3{0, -.1, 0}, mgl32.Vec3{6, .1, 6})
	s.put(testscene.CubeMesh(), clearPlate(), mgl32.Vec3{0, 8, 0}, mgl32.Vec3{4, .06, 4})
	glow := matte(0)
	glow.Emissive = mgl32.Vec3{1, 1, 1}
	for _, mesh := range []bool{false, true} {
		p.Environment = sky
		if mesh {
			p.Environment = dark
			s.put(testscene.CubeMesh(), glow, mgl32.Vec3{0, 9, 0}, mgl32.Vec3{3.8, .05, 3.8})
		}
		for _, scene := range []bool{false, true} {
			c := ReferenceSettings{Samples: 64, Bounces: 5, Centred: true, Seed: 83, Scene: scene}
			_, off := objectLight(captureCaustics(t, s, c), 1)
			c.Caustics = ReferenceCaustics{Photons: 1 << 18, Radius: .3, Sky: !mesh, Emissive: mesh}
			_, on := objectLight(captureCaustics(t, s, c), 1)
			t.Log("mesh", mesh, "scene", scene, "paths", off[1], "with the map", on[1], "ratio", on[1]/off[1])
			if math.Abs(float64(on[1]/off[1]-1)) > .07 {
				t.Errorf("mesh %t scene %t: the map changes %v to %v", mesh, scene, off, on)
			}
		}
	}
}

// Half covered glass takes half of the light at each face. What a photon
// misses of its caster or of another one on the way counts only once.
func TestReferenceCausticCoverage(t *testing.T) {
	s := referenceCausticStage(t)
	half := clearPlate()
	half.BaseColor[3] = .5
	s.put(testscene.CubeMesh(), half, mgl32.Vec3{1.6, 1.2, 0}, mgl32.Vec3{.5, .06, .6})
	lamp := gfx.Light{Color: mgl32.Vec3{1, 1, 1}, Position: mgl32.Vec3{4, 3, 0}, Range: 40, Intensity: 20, Radius: .001, Shadows: true}
	sun := s.p.Sun
	check := func(name string) {
		t.Helper()
		cfg := ReferenceSettings{Samples: 16, Bounces: 1, Centred: true, Seed: 83}
		off, _ := objectLight(captureCaustics(t, s, cfg), 1)
		cfg.Caustics = ReferenceCaustics{Photons: 1 << 17, Radius: .08}
		on, photons := objectLight(captureCaustics(t, s, cfg), 1)
		removed := off[1] - on[1]
		t.Log(name, "straight light removed", removed, "photons", photons[1], "ratio", photons[1]/removed)
		if !(removed > 1 && math.Abs(float64(photons[1]/removed-1)) < .06) {
			t.Errorf("%s: %v of straight light became %v", name, removed, photons[1])
		}
	}
	for _, two := range []bool{false, true} {
		if two {
			s.put(testscene.CubeMesh(), half, mgl32.Vec3{2.4, 1.8, 0}, mgl32.Vec3{.5, .06, .6})
		}
		s.p.Sun, s.p.Lights = gfx.DirectionalLight{}, []gfx.Light{lamp}
		check("lamp")
		s.p.Sun, s.p.Lights = sun, nil
		check("sun")
	}
}

// An object outside the light's channels does not stop photons either,
// wherever it is.
func TestReferenceCausticExcludedBoard(t *testing.T) {
	s := referenceCausticStage(t)
	s.put(testscene.CubeMesh(), clearPlate(), mgl32.Vec3{1.6, 1.2, 0}, mgl32.Vec3{.5, .06, .6})
	s.p.Sun.Channels = 1
	s.p.Instances[0].Channels, s.p.Instances[1].Channels = 1, 1
	withExtras(t, s)
	cfg := ReferenceSettings{Samples: 1, Bounces: 1, Centred: true, Seed: 83, Caustics: ReferenceCaustics{Photons: 1 << 16, Radius: .08}}
	_, open := objectLight(captureCaustics(t, s, cfg), 1)
	// Upright and thin, so that the camera above does not lose the floor.
	s.put(testscene.CubeMesh(), matte(.8), mgl32.Vec3{.8, .6, 0}, mgl32.Vec3{.001, .5, 1})
	s.p.Instances[2].Channels = 2
	_, photons := objectLight(captureCaustics(t, s, cfg), 1)
	s.p.Instances[2].Channels = 1
	_, shut := objectLight(captureCaustics(t, s, cfg), 1)
	t.Log("open", open, "board outside", photons, "board inside", shut)
	if !(open[1] > 1 && math.Abs(float64(photons[1]/open[1]-1)) < .03) || shut[1] > .5*open[1] {
		t.Error("a board outside the light's channels changes its photons")
	}
}

// The map also holds what reaches the floor through a pane or by a mirror
// after the caster. The paths must not add it again.
func TestReferenceCausticBelowPane(t *testing.T) {
	s := referenceCausticStage(t)
	p := s.p
	p.Sun = gfx.DirectionalLight{}
	s.put(testscene.CubeMesh(), clearPlate(), mgl32.Vec3{0, 8, 0}, mgl32.Vec3{4, .06, 4})
	glow := matte(0)
	glow.Emissive = mgl32.Vec3{1, 1, 1}
	s.put(testscene.CubeMesh(), glow, mgl32.Vec3{0, 9, 0}, mgl32.Vec3{3.8, .05, 3.8})
	s.put(testscene.CubeMesh(), gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, GlassIOR: 1.0001}, mgl32.Vec3{0, 7, 0}, mgl32.Vec3{5, .01, 5})
	for _, scene := range []bool{false, true} {
		c := ReferenceSettings{Samples: 64, Bounces: 6, Centred: true, Seed: 83, Scene: scene}
		_, off := objectLight(captureCaustics(t, s, c), 1)
		c.Caustics = ReferenceCaustics{Photons: 1 << 18, Radius: .3, Emissive: true}
		_, on := objectLight(captureCaustics(t, s, c), 1)
		t.Log("scene", scene, "paths", off[1], "with the map", on[1], "ratio", on[1]/off[1])
		if math.Abs(float64(on[1]/off[1]-1)) > .07 {
			t.Errorf("scene %t: the map changes %v to %v", scene, off, on)
		}
		if !scene {
			continue
		}
		// Without traced lighting only the photons light the floor, which
		// fills the picture. Its mean has the least noise.
		p.Environment.Caustics = gfx.Caustics{Photons: 1 << 18, Emissive: true}
		var got float32
		for _, v := range s.focused(60) {
			got += v[1]
		}
		t.Log("real time", got, "reference", on[1])
		if math.Abs(float64(got/on[1]-1)) > .1 {
			t.Error("real-time photons of a mesh have another brightness")
		}
	}
}
