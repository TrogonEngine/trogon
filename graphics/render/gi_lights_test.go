package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestAutomaticGIMoonLamp(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{RetainGISources: true})
	defer closeAll(t, r, dev)
	if err := r.SetDynamicGI(GIConfig{Enabled: true, ProbeBudget: 32, BurstProbeBudget: 1024}); err != nil {
		t.Fatal(err)
	}
	p := packet(nil, 0)
	p.Sun = gfx.DirectionalLight{}
	p.Moon = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{.05, .05, .05}, Channels: 2}
	budget := func() int {
		t.Helper()
		// The null device builds no probes. The lights are chosen before that.
		_ = r.updateAutomaticGI(p)
		if len(p.Lights) > 1 || r.autoGI.lights[len(p.Lights)].Channels != 2 {
			t.Fatal("the moon joined the packet's lamps or lost its channels")
		}
		return r.autoGI.work.ProbeBudget
	}
	if n := budget(); n != 32 {
		t.Fatal("budget of a still scene", n)
	}
	p.Lights = []gfx.Light{{Intensity: 200, Color: mgl32.Vec3{1, 1, 1}, Range: 20}}
	if n := budget(); n != 1024 {
		t.Fatal("no burst for a lamp under the moon", n)
	}
	for range 4 {
		budget()
	}
	if n := budget(); n != 32 {
		t.Fatal("budget of a settled scene", n)
	}
	p.Moon.Color = mgl32.Vec3{.5, .5, .5}
	if n := budget(); n != 1024 {
		t.Fatal("no burst for the moon", n)
	}
}

// A shell whose faces look outwards lets its light in only when the probes
// know that the walls have two sides.
func TestAutomaticGIDoubleSided(t *testing.T) {
	if testing.Short() {
		t.Skip("desktop GPU")
	}
	s := newIndirectStage(t, 60, 45, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff, RetainGISources: true})
	p := s.p
	mat, err := s.r.CreateMaterial(&gfx.MaterialDesc{DoubleSided: true, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{.8, .8, .8, 1}, Roughness: 1}})
	if err != nil {
		t.Fatal(err)
	}
	p.Environment.Intensity, p.Environment.Exposure = .00001, 1
	p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Material: mat, Color: mgl32.Vec4{1, 1, 1, 1},
		Transform: mgl32.Translate3D(0, 0, -1).Mul4(mgl32.Scale3D(3, 2, 4))}}
	p.Lights = []gfx.Light{{Position: mgl32.Vec3{.9, 1.2, -3}, Intensity: 3, Range: 12, Color: mgl32.Vec3{1, 1, 1}, Shadows: true}}
	if bounced := s.bounced(); bounced < .25 {
		t.Fatalf("bounced light %.4f", bounced)
	}
}

func TestAutomaticGIMoonChannels(t *testing.T) {
	if testing.Short() {
		t.Skip("desktop GPU")
	}
	for _, channels := range []uint8{1, 2} {
		s := newIndirectStage(t, 60, 45, Config{NoBackgroundPrewarm: true, AntiAliasing: AAOff, RetainGISources: true})
		p := s.p
		cube := s.mesh(shapes.CubeMesh())
		p.Environment.Intensity, p.Environment.Exposure = .00001, 1
		white := mgl32.Vec4{.8, .8, .8, 1}
		p.Instances = []gfx.Instance{
			{Mesh: cube, Color: white, Channels: 1, Transform: mgl32.Translate3D(0, -2, -3).Mul4(mgl32.Scale3D(4, .1, 4))},
			{Mesh: cube, Color: white, Channels: 1, Transform: mgl32.Translate3D(0, 0, -6).Mul4(mgl32.Scale3D(4, 4, .1))},
		}
		p.Moon = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, -.3}, Color: mgl32.Vec3{.5, .5, .5}, Channels: channels}
		if bounced := s.bounced(); (bounced > .03) != (channels == 1) || channels == 2 && bounced > .001 {
			t.Errorf("moon in channel %d: bounced light %.4f", channels, bounced)
		}
	}
}

// bounced is the mean light that automatic GI adds to the picture.
func (s *stage) bounced() float32 {
	s.t.Helper()
	direct := meanColor(s.settle(3))
	if err := s.r.SetDynamicGI(GIConfig{Enabled: true, Quality: "high", Rays: 128, Bounces: 4, ProbeBudget: 4096}); err != nil {
		s.t.Fatal(err)
	}
	return meanColor(s.settle(40)).Sub(direct)[1]
}
