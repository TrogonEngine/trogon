package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func polished(v, rough float32) gfx.MaterialParams {
	return gfx.MaterialParams{BaseColor: mgl32.Vec4{v, v, v, 1}, Metallic: 1, Roughness: rough}
}

// The paths and the photons both know the way from a light over a mirror to
// the floor. With photons the paths have to leave it out.
func TestReferenceCausticMirrorOnce(t *testing.T) {
	s := referenceCausticStage(t)
	s.put(shapes.CubeMesh(), polished(.9, .2), mgl32.Vec3{1.52, .5, 0}, mgl32.Vec3{.02, .5, .8})
	sun := gfx.DirectionalLight{Direction: mgl32.Vec3{.8660254, -.5, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true, Angle: -1}
	lamp := gfx.Light{Type: gfx.LightDisc, Width: 1, Position: mgl32.Vec3{-1.5, 2, 0}, Direction: mgl32.Vec3{.89, -.45, 0}.Normalize(),
		Range: 60, Intensity: 3, Color: mgl32.Vec3{1, 1, 1}, Shadows: true}
	for _, what := range []string{"sun", "lamp", "seen lamp"} {
		s.p.Sun, s.p.Lights = sun, nil
		if what != "sun" {
			s.p.Sun, s.p.Lights = gfx.DirectionalLight{}, []gfx.Light{lamp}
		}
		c := ReferenceSettings{Samples: 512, Bounces: 2, Centred: true, Seed: 83, Scene: true, VisibleLights: what == "seen lamp"}
		if what == "seen lamp" {
			c.Bounces = 3
		}
		_, paths := objectLight(captureCaustics(t, s, c), 1)
		c.Caustics = ReferenceCaustics{Photons: 1 << 17, Radius: .08}
		_, mapped := objectLight(captureCaustics(t, s, c), 1)
		t.Log(what, "paths alone", paths[1], "with photons", mapped[1])
		if paths[1] <= 0 || math.Abs(float64(mapped[1]/paths[1]-1)) > .06 {
			t.Errorf("%s: photons change the light off the mirror from %v to %v", what, paths[1], mapped[1])
		}
	}
}

// In the real-time picture too. A mirror in the sun needs one bounce, in
// the light of a glowing mesh or the sky a second one that finds it.
func TestCausticPathsOnce(t *testing.T) {
	for _, what := range []string{"sun", "glow", "sky"} {
		s := causticStage(t, 128, 128, Config{})
		s.looksDown(6)
		s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{0, -.1, 0}, mgl32.Vec3{6, .1, 6})
		s.put(shapes.CubeMesh(), polished(.9, .2), mgl32.Vec3{1.52, .5, 0}, mgl32.Vec3{.02, .5, .8})
		photons, bounces := gfx.Caustics{Photons: 1 << 17}, uint8(2)
		switch what {
		case "sun":
			bounces = 1
			s.p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{.8660254, -.5, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true, Angle: -1}
		case "glow":
			photons.Emissive = true
			glow := matte(0)
			glow.Emissive = mgl32.Vec3{9, 9, 9}
			s.put(shapes.CubeMesh(), glow, mgl32.Vec3{1, 1.5, 0}, mgl32.Vec3{.2, .2, .2})
		case "sky":
			photons.Sky = true
			white := mgl32.Vec3{1, 1, 1}
			s.p.Environment.Intensity = 1
			s.p.Environment.Sky = weather.Sky{Zenith: white, Horizon: white, Ground: white}
		}
		look := func(mode gfx.TracedLight, c gfx.Caustics) (v float32) {
			s.p.Environment.LightTracing = gfx.LightTracing{Mode: mode, Bounces: bounces, History: 512, NoFilter: true}
			s.p.Environment.Caustics = c
			var px []mgl32.Vec3
			if c.Photons == 0 {
				px = s.traced(mode, 300)
			} else {
				px = s.focused(300)
			}
			// The floor in front of the mirror.
			for i, c := range px {
				if x := i % s.w; x > s.w/2 && x < s.w/2+20 {
					v += c[1]
				}
			}
			return v
		}
		off, on := look(gfx.TracedDirect, gfx.Caustics{}), look(gfx.TracedDirect, photons)
		paths, both := look(gfx.TracedFull, gfx.Caustics{}), look(gfx.TracedFull, photons)
		t.Log(what, "direct", off, "with photons", on, "all paths", paths, "with photons", both)
		want := paths
		if what == "sun" {
			// The bright spots that this path finds rarely are clamped.
			want = on
		}
		if added := on - off; added <= 0 || math.Abs(float64((both-want)/added)) > .3 {
			t.Errorf("%s: %v with paths and photons, want %v", what, both, want)
		}
	}
}
