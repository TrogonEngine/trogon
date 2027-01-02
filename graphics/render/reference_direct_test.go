package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestDenoiseDirect(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	const w, h = 96, 40
	s := causticStage(t, w, h, Config{HardwareRayQueries: true})
	s.looksDown(2)
	s.p.Sun = gfx.DirectionalLight{}
	s.put(shapes.QuadMesh(), matte(.8), mgl32.Vec3{}, mgl32.Vec3{5, 1, 5})
	for _, x := range []float32{-.52, 0, .52} {
		s.put(shapes.CubeMesh(), matte(0), mgl32.Vec3{x, 2.4, 0}, mgl32.Vec3{.12, .01, 2})
	}
	s.p.Lights = []gfx.Light{
		{Type: gfx.LightRect, Position: mgl32.Vec3{0, 5, 0}, Direction: mgl32.Vec3{0, -1, 0}, Intensity: 70, Range: 15, Color: mgl32.Vec3{1, 0, 0}, Width: .44, Height: .4, Shadows: true},
		{Position: mgl32.Vec3{0, 1.5, 0}, Intensity: .3, Range: 8, Color: mgl32.Vec3{0, 1, 0}},
	}
	var rawErr, denErr [2]float64
	var widths [2]float64
	var peakGreen float32
	for j, x := range []float32{-.14, 0, .14} {
		s.p.Lights[0].Position[0] = x
		c := ReferenceSettings{Samples: 512, Bounces: 1, Centred: true, Seed: 793, Scene: true, Sobol: true, ResetHistory: true}
		dense := captureCaustics(t, s, c)
		c.Samples = 8
		c.Seed = uint32(11 + 127*j)
		c.Sobol = false
		for k := range 2 {
			c.DenoisePasses = k + 1
			c.DenoiseDirect = false
			plain := captureCaustics(t, s, c)
			c.DenoiseDirect = true
			guided := captureCaustics(t, s, c)
			var edge [2]int
			var peak float32
			for _, p := range dense.Pixels {
				peak = max(peak, p.Direct[0])
			}
			for i, p := range guided.Pixels {
				if p != plain.Pixels[i] || p.Direct[1] != guided.Denoised[i][1] {
					t.Fatalf("changed raw or deterministic light at %d: %v %v", i, p.Direct, guided.Denoised[i])
				}
				peakGreen = max(peakGreen, p.Direct[1])
				target := dense.Pixels[i].Direct[0]
				v := guided.Denoised[i][0]
				if target > .1*peak && target < .9*peak {
					rawErr[k] += math.Pow(float64(p.Direct[0]-target), 2)
					denErr[k] += math.Pow(float64(v-target), 2)
				}
				if target > .2*peak && target < .7*peak {
					edge[0]++
				}
				if v > .2*peak && v < .7*peak {
					edge[1]++
				}
			}
			widths[k] += math.Abs(float64(edge[0]-edge[1])) / (6 * h * 3)
		}
	}
	t.Logf("moving slats squared error %v -> %v, mean penumbra width change %v px, green peak %g", rawErr, denErr, widths, peakGreen)
	for k := range 2 {
		if !(peakGreen > 0 && denErr[k] < rawErr[k]*.75 && widths[k] < 1) {
			t.Fatal("soft shadow filtering")
		}
	}
}

// The scene reference adds the moon as the picture does.
func TestReferenceSceneMoon(t *testing.T) {
	s := referenceCausticStage(t)
	at := s.floorPixel(0, 0)
	c := ReferenceSettings{Samples: 1, Bounces: 1, Centred: true, Scene: true, Raster: true, LightGroups: []ReferenceLightGroup{{Name: "moon", Moon: true}}}
	sun := captureCaustics(t, s, c).Pixels[at].Beauty()
	s.p.Moon, s.p.Sun = s.p.Sun, gfx.DirectionalLight{}
	withExtras(t, s)
	check := func(name string, want mgl32.Vec3) {
		t.Helper()
		f := captureCaustics(t, s, c)
		p := f.Pixels[at]
		group := f.LightLayers[0].Pixels[at]
		t.Log(name, "raster", p.Raster, "beauty", p.Beauty(), "group", group)
		if p.Beauty().Sub(want).Len() > .001 || p.Raster.Sub(want).Len() > .005 || group.Sub(want).Len() > .001 {
			t.Errorf("%s: raster %v, beauty %v, group %v, want %v", name, p.Raster, p.Beauty(), group, want)
		}
	}
	check("moon", sun)
	s.put(shapes.CubeMesh(), matte(.8), mgl32.Vec3{1.6, 1.2, 0}, mgl32.Vec3{.5, .06, .6})
	check("shadow", mgl32.Vec3{})
	s.p.Moon.Shadows = false
	check("no shadows", sun)
	s.p.Moon.Channels, s.p.Instances[0].Channels = 1, 2
	check("other channel", mgl32.Vec3{})
}
