package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"os"
	"testing"
)

func TestVulkanEmitterSmoke(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("select Vulkan")
	}
	s, d := newParityStage(t, 48, 48, Config{NoBackgroundPrewarm: true, DisableRayTracing: true, AntiAliasing: AAOff, SmokeGrid: 17})
	step := SmokeStep{Min: mgl32.Vec3{-2, -2, -4}, Width: 2, Seconds: .05, Sources: []SmokeSource{{Position: mgl32.Vec3{-1, -1, -3}, Radius: .6, Heat: 6, Density: 2, Updraft: 8}}}
	e := gfx.GPUEmitter{Count: 1, Seed: 2, Burst: true, Lifetime: 120, Origin: step.Sources[0].Position, Start: mgl32.Vec2{.04, .04}, End: mgl32.Vec2{.04, .04}, Color: mgl32.Vec4{1, 1, 1, 1}, SmokeDrag: 1}
	s.p.Tick = 9
	s.p.GPUEmitters = []gfx.GPUEmitter{e, e, e}
	s.p.GPUEmitters[1].Origin[0] = 0
	s.p.GPUEmitters[2].SmokeDrag = 0
	run := func() {
		t.Helper()
		s.p.Frame++
		s.draw()
		stats, err := s.r.ReadEffectStats(0)
		if err != nil || len(stats) != 3 {
			t.Fatal(err, stats)
		}
		for i, st := range stats {
			if st.Visible != 1 {
				t.Fatal("not visible", i, st)
			}
			var raw [12]byte
			if err := d.ReadBuffer(s.r.views[0].effects.output, uint64(i)*effectBlock, raw[:]); err != nil {
				t.Fatal(err)
			}
			drift := readStreamFloat(raw[4:]) + 1
			t.Logf("volume %d slot %d drift %.6f", s.p.GPUEmitters[i].SmokeVolume, i, drift)
			if i == 0 && drift <= .002 || i != 0 && abs32(drift) > .0001 {
				t.Fatal("bad field coupling", i, drift)
			}
		}
	}
	for range 5 {
		if err := s.r.StepSmoke(step); err != nil {
			t.Fatal(err)
		}
	}
	run()
	smoke, err := s.r.NewSmoke(SmokeConfig{Grid: 17, ParticleFlow: true, Turbulence: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer smoke.Close()
	for range 5 {
		if err := smoke.Step(step); err != nil {
			t.Fatal(err)
		}
	}
	for i := range s.p.GPUEmitters {
		s.p.GPUEmitters[i].SmokeVolume = smoke.VolumeID()
	}
	run()
}
