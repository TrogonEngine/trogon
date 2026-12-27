package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

// Three matched simulations separate lighting noise from the changing
// silhouette, camera pan and translation of the smoke box.
func TestVulkanSmokeHistory(t *testing.T) {
	s := volumeStage(t, Config{AntiAliasing: AAOff, VolumeLightHistory: .8})
	s.p.Environment.Intensity = .00001
	smoke, err := s.r.NewSmoke(SmokeConfig{Grid: 25, Turbulence: -1})
	if err != nil {
		t.Fatal(err)
	}
	defer smoke.Close()
	const frames = 24
	run := func(weight, noise float32) [][]mgl32.Vec3 {
		s.r.cfg.VolumeLightHistory = weight
		var out [][]mgl32.Vec3
		for k := 0; k <= frames; k++ {
			x := float32(k-12) * .055
			step := SmokeStep{
				Width: 3, Seconds: 1. / 30, Reset: k == 0, Wind: mgl32.Vec3{.7, 0, 0},
				Min:     mgl32.Vec3{x - 1.5, -1.5, -6},
				Sources: []SmokeSource{{Position: mgl32.Vec3{x, -.5, -4.5}, Radius: .68, Density: 4, Updraft: 1.5}},
			}
			if err := smoke.Step(step); err != nil {
				t.Fatal(err)
			}
			s.p.Volumes = nil
			smoke.Append(s.p)
			s.p.Views[0].View = mgl32.Translate3D(-.5*x, 0, 0)
			intensity := float32(24) * (1 + noise*float32(1-2*(k%2)))
			s.p.Lights = []gfx.Light{{Position: mgl32.Vec3{x, .2, -2.55}, Color: mgl32.Vec3{0, 1, 0}, Range: 7, Intensity: intensity}}
			if k == frames {
				s.p.Lights = nil
			}
			out = append(out, s.settle(1))
			motion := s.r.plumes.uniforms.Items[0].Motion
			if (motion[1] == 0) != (k == 0) || motion[0] == 0 || motion[2] == 0 {
				t.Fatalf("motion addresses at step %d: %v", k, motion)
			}
		}
		return out
	}
	steady := run(0, 0)
	raw := run(0, .045)
	smooth := run(.8, .045)
	var energy, before, after, trail float64
	for k := 4; k < frames; k++ {
		for j, v := range steady[k] {
			g := float64(v[1] - v[0])
			energy += g * g
			a := float64(raw[k][j][1]-raw[k][j][0]) - g
			b := float64(smooth[k][j][1]-smooth[k][j][0]) - g
			before += a * a
			after += b * b
		}
	}
	for _, c := range smooth[frames] {
		trail = math.Max(trail, math.Abs(float64(c[1]-c[0])))
	}
	t.Logf("moving plume relative RMS %.5f to %.5f, peak trail %.7f", math.Sqrt(before/energy), math.Sqrt(after/energy), trail)
	if !(energy > 0 && after < .7*before && trail < .0001) {
		t.Error("unstable reprojected illumination")
	}
	// The last displacement covers only one tick. Skipping a render must
	// break the chain even if the same volume still occupies this slot.
	for range 2 {
		if err := smoke.Step(SmokeStep{Width: 3, Min: mgl32.Vec3{-1, -1, -6}, Seconds: 1. / 30}); err != nil {
			t.Fatal(err)
		}
	}
	s.settle(1)
	if s.r.plumes.uniforms.Items[0].Motion[1] != 0 {
		t.Fatal("reused history across skipped tick")
	}
}
