package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"testing"
)

func TestFogBeamChanges(t *testing.T) {
	lamp := gpuLight{PositionRange: mgl32.Vec4{4, 2, -3, 8}, ColorShadow: mgl32.Vec4{1, 1, 1, 1}}
	lamp2 := lamp
	lamp2.PositionRange[0] = 8
	prior := fogTargets{priorLights: []gpuLight{lamp, lamp2}, nextLights: []gpuLight{lamp2, lamp}}
	var f gpuFrame
	prior.changedLamps(&f, mgl32.Vec3{})
	if f.FogShift[3] != 0 {
		t.Fatal("light order invalidated history")
	}
	prior.nextLights[1].PositionRange[0] = 5
	prior.changedLamps(&f, mgl32.Vec3{})
	if f.FogShift[3] != 2 || f.FogChanges[0][0] != 4 || f.FogChanges[2][0] != 5 {
		t.Fatal("missed motion")
	}
}

func TestMovingFogBeam(t *testing.T) {
	s := fogStage(t)
	p := s.p
	p.Views[0].Lens.Cut = false
	p.Instances[0].Material = s.unlit(mgl32.Vec4{0, 0, 0, 1})
	p.Environment.Sky = weather.Sky{}
	p.Environment.Intensity = .025
	p.Sun = gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{.2, .2, .2}}
	f := s.fog(weather.FogBox, mgl32.Vec3{0, 0, -6}, mgl32.Vec3{15, 15, 3}, .42)
	f.Color, f.Noise, f.NoiseSize = mgl32.Vec3{1, 1, 1}, .65, .7
	p.Lights = []gfx.Light{{Type: gfx.LightSpot, Position: mgl32.Vec3{-1.55, 0, -2}, Direction: mgl32.Vec3{0, 0, -1}, Inner: .085, Outer: .16, Intensity: 36, Color: mgl32.Vec3{1, 0, 0}, Range: 8, Volumetric: 1}}
	sample := func() (left, right, background float32) {
		s.draw()
		hdr := s.hdr()
		for y := 27; y <= 36; y++ {
			for x := 12; x <= 22; x++ {
				a, b := hdr[y*64+x], hdr[y*64+63-x]
				left += a[0] - a[1]
				right += b[0] - b[1]
				background += hdr[(y-23)*64+x][1]
			}
		}
		return left / 110, right / 110, background / 110
	}
	for range 16 {
		sample()
	}
	on, _, base := sample()
	p.Lights[0].Position[0] = 1.55
	trail, moved, bg := sample()
	p.Lights = nil
	_, off, bg2 := sample()
	t.Logf("left %.6f -> %.6f, right %.6f -> %.6f, background %.8f/%.8f/%.8f", on, trail, moved, off, base, bg, bg2)
	if on < .01 || moved < .01 || trail > on*.02 || off > moved*.02 || base <= 0 || mgl32.Abs(bg-base) > .12*base || mgl32.Abs(bg2-base) > .12*base {
		t.Fatal("beam history or background instability")
	}
}
