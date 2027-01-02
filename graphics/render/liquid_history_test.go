package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestVulkanLiquidReflectionHistory(t *testing.T) {
	s, l := liquidFireHistoryStage(t, .78)
	flame := s.volume(block(t, 2, gfx.VolumePoint{Emission: 1}))
	s.p.Volumes = []gfx.Volume{{Volume: flame, Transform: mgl32.Translate3D(0, 1.25, -3.5).Mul4(mgl32.Scale3D(.58, .46, .065)), Emission: mgl32.Vec3{60, 0, 0}}}
	s.p.Liquids[0].ReflectionSamples = 4
	s.settle(2)
	read := func(cut bool, x, power float32) float64 {
		s.p.Views[0].Lens.Cut = cut
		s.p.Volumes[0].Transform[12] = x
		s.p.Volumes[0].Emission[0] = power
		img := s.settle(1)
		var energy float64
		for y := 31; y < 51; y++ {
			for x := 19; x < 45; x++ {
				v := img[64*y+x]
				energy += float64(max(0, v[0]-v[2]))
			}
		}
		return energy
	}
	// Repeating the same trajectory with a cut every frame is an
	// unfiltered control, using the same ray count and half-float output.
	var steady, control, filtered [20]float64
	for run, out := range []*[20]float64{&steady, &control, &filtered} {
		for k := range out {
			power := float32(60)
			if run > 0 {
				power += float32(1-2*(k%2)) * 3
			}
			out[k] = read(run < 2 || k == 0, float32(k-10)*.036, power)
		}
	}
	var base, noise, smooth float64
	for k := 2; k < len(steady); k++ {
		base += steady[k] * steady[k]
		noise += math.Pow(steady[k]-control[k], 2)
		smooth += math.Pow(steady[k]-filtered[k], 2)
	}
	t.Logf("moving emitter RMS %.6f -> %.6f, energy %.4f", math.Sqrt(noise/base), math.Sqrt(smooth/base), base)
	if !(base > 1 && smooth < .8*noise) {
		t.Error("history failed to stabilize moving emitter")
	}
	// Keep the emitter in the packet and cover its reflected path in
	// one frame. The radiance test must reject the old flame.
	s.put(shapes.CubeMesh(), matte(.001), mgl32.Vec3{0, .75, -2.85}, mgl32.Vec3{2, 1, .05})
	blocked := read(false, .32, 60)
	blockedControl := read(true, .32, 60)
	s.p.Instances = nil
	revealed := read(false, .32, 60)
	revealedControl := read(true, .32, 60)
	t.Logf("blocked %.4f / %.4f, revealed %.4f / %.4f", blocked, blockedControl, revealed, revealedControl)
	if !(blocked < .2*revealed && math.Abs(blocked-blockedControl) < .01*revealed && math.Abs(revealed-revealedControl) < .01*revealed) {
		t.Error("stale reflection across occlusion")
	}
	// Keep the flame still and move a paddle through the pool.
	var moving int
	for k := range 9 {
		step := LiquidStep{Seconds: 1. / 60, Shapes: []LiquidShape{{Center: mgl32.Vec3{-.46, float32(k)*.025 - .1, -1.15}, Radius: .12, Velocity: mgl32.Vec3{0, 1.5, 0}}}}
		if err := l.Step(step); err != nil {
			t.Fatal(err)
		}
		if read(false, .32, 60) > .1 {
			moving++
		}
	}
	h := s.r.views[0].liquid.history
	if h == nil || h.previous.time != l.timing.time || moving == 0 {
		t.Fatal("missing simulated motion", moving)
	}
	dark := read(false, .32, 0)
	next := read(false, .32, 0)
	t.Logf("ripple frames %d, residual light %.6f %.6f", moving, dark, next)
	if dark > .001 || next > .001 {
		t.Fatal("ghost flame after shutoff")
	}
	restored := read(false, .32, 60)
	fresh := read(true, .32, 60)
	if !(fresh > 0 && math.Abs(restored-fresh) < .01*fresh) {
		t.Fatal("stale history after gap", restored, fresh)
	}
}
