package render

import (
	"math"
	"os"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

func TestCloudFlight(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	s := cloudStageConfig(t, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, AdaptiveFrameBudget: time.Second})
	p := s.p
	p.Environment.CloudCover.Density = .009
	p.Environment.CloudCover.Thickness = 2600
	p.Instances = nil
	view := func(x float32) {
		eye := mgl32.Vec3{x, 2050, 0}
		s.look(eye, eye.Add(mgl32.Vec3{0, .15, -1}))
		p.Frame++
		s.finish()
	}
	view(-3500)
	var captures [3][][]mgl32.Vec3
	var peak [3]time.Duration
	for _, mode := range []weather.CloudResolution{weather.CloudFull, weather.CloudAdaptive, weather.CloudHalf} {
		p.Environment.CloudCover.Resolution = mode
		// 89 golden-ratio turns return within .006 of the same jitter.
		for i := range 89 {
			p.Views[0].Lens.Cut = i == 0
			view(-3500 + float32(min(i, 24))*260)
			dense := s.r.views[0].clouds.dense
			if dense != (mode == weather.CloudFull || mode == weather.CloudAdaptive && i <= 24) {
				t.Fatal("wrong cloud grid", mode, i, dense)
			}
			if i < 26 {
				captures[mode] = append(captures[mode], s.hdr())
			}
			if i >= 5 && i <= 24 {
				peak[mode] = max(peak[mode], s.r.AdaptiveStats().LastGPU)
			}
		}
	}
	errorAt := func(mode weather.CloudResolution, from, to int) float64 {
		var sum float64
		for k := from; k < to; k++ {
			for j, pixel := range captures[mode][k] {
				sum += float64(pixel.Sub(captures[weather.CloudFull][k][j]).LenSqr())
			}
		}
		return math.Sqrt(sum / float64((to-from)*64*64*3))
	}
	fast, half := errorAt(weather.CloudAdaptive, 1, 25), errorAt(weather.CloudHalf, 1, 25)
	t.Logf("flight RMS adaptive %.6f half %.6f, after stopping %.6f / %.6f, peak sampled GPU frame (half, adaptive, full) %v", fast, half, errorAt(weather.CloudAdaptive, 25, 26), errorAt(weather.CloudHalf, 25, 26), peak)
	if half < .0001 || fast >= half*.5 {
		t.Fatal("missing motion detail")
	}
}
