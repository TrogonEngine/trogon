package dynamicgi

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

func TestProbeFogCurtain(t *testing.T) {
	p, src := sheetScene()
	src.Media = true
	src.Materials[1].Params.Emissive = vec{1, 0, 0}
	src.Materials[1].Params.BaseColor = mgl32.Vec4{0, 0, 0, 1}
	p.Sun = gfx.DirectionalLight{Color: vec{0, 4, 0}, Direction: vec{0, -1, 0}}
	s := sceneForTest(t, 1)
	for _, shape := range []weather.FogShape{weather.FogBox, weather.FogCylinder, weather.FogSphere} {
		for _, depth := range []float32{0, .5, 1.5} {
			p.FogVolumes = []weather.FogVolume{{Shape: shape, Density: depth * 4, Color: vec{1, 1, 1}, Transform: mgl32.Translate3D(.25, .25, .5).Mul4(mgl32.Scale3D(1, 1, .25))}}
			if err := s.prepare(&p, src, 1); err != nil {
				t.Fatal(err)
			}
			tr := float32(math.Exp(float64(-depth)))
			checkSheet(t, s, .25, .25, 1, vec{tr, 1 - tr, 0})
		}
	}
}

func TestVulkanProbeMedia(t *testing.T) {
	dev := openProbeDevice(t, gfx.BackendVulkan)
	cpu, gpu := sceneForTest(t, 2), sceneForTest(t, 2)
	out, err := dev.CreateBuffer(&gfx.BufferDesc{Size: 48 * 3, Usage: gfx.BufferStorage | gfx.BufferCopySrc | gfx.BufferCopyDst})
	if err != nil {
		t.Fatal(err)
	}
	defer dev.Release(out.Resource())
	defer gpu.Close()
	p, src := room()
	src.Media, src.Sky = true, true
	p.Environment.IBL = probeSkyCube(.5)
	p.FogVolumes = []weather.FogVolume{{Shape: weather.FogSphere, Density: .9, Color: vec{.1, .8, .2}, Transform: mgl32.Scale3D(1.5, 1, 1.2), Falloff: .3, Edge: .04}}
	m := weather.NewCloudMap(2, 2)
	p.Environment.CloudCover = weather.CloudCover{Map: m, Size: mgl32.Vec2{5, 5}, Base: .2, Thickness: .3, Density: 2}
	var prior float32
	for k, stage := range []string{"fog", "cloud paint", "thicker fog", "clear"} {
		switch k {
		case 1:
			for j := range 4 {
				m.Texels[j*4] = 230
			}
			m.Version++
		case 2:
			p.FogVolumes[0].Density = 3
		case 3:
			p.FogVolumes = nil
			p.Environment.CloudCover = weather.CloudCover{}
		}
		if _, err := cpu.Update(&p, src, 3); err != nil {
			t.Fatal(err)
		}
		if left, fence, err := gpu.Compute(dev, out, &p, src, 3, false); err != nil || left != 0 || fence == 0 {
			t.Fatal(stage, left, fence, err)
		}
		checkProbeTreeSH(t, stage, dev, out, cpu.Volume().SH)
		red := cpu.Volume().SH[1][0][0]
		if abs(red-prior) < .001 {
			t.Fatal("stale media", stage, red)
		}
		t.Log(stage, red)
		prior = red
	}
}

// Zero stands for the range from the brightness, and an area light's
// range starts at its edge, as for the surfaces.
func TestProbeMediaLampRange(t *testing.T) {
	source := func(l gfx.Light) vec {
		l.Color, l.Intensity, l.Volumetric = vec{1, 1, 1}, 4, 1
		p := gfx.FramePacket{FogVolumes: []weather.FogVolume{{Density: 1, Color: vec{1, 1, 1}, Transform: mgl32.Ident4()}}, Lights: []gfx.Light{l}}
		return probeMedia(nil, &p, skyLighting{}, gfx.DirectionalLight{})[0].source
	}
	at := vec{0, 2, 0}
	want := source(gfx.Light{Position: at, Range: 20})
	if want[0] <= 0 {
		t.Fatal("no light in the fog", want)
	}
	for _, l := range []gfx.Light{{Position: at}, {Type: gfx.LightRect, Position: at, Width: 4, Height: 1, Range: .5}} {
		if got := source(l); got != want {
			t.Errorf("%+v: %v, want %v", l, got, want)
		}
	}
	if got := source(gfx.Light{Position: at, Range: 1.9}); got != (vec{}) {
		t.Error("out of range", got)
	}
}
