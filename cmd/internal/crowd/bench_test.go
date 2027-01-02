package crowd_test

import (
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/cmd/internal/crowd"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

// What a frame costs at 1920 by 1080 on the machine's own GPU, one tick
// each, while the crowd walks and in the close-up, and the same with every
// far character in full. Frames wait for the GPU when it falls behind, so
// over many of them this is the slower of the two.
func BenchmarkCrowdFrame(b *testing.B) {
	for _, c := range []struct {
		name   string
		act    crowd.Act
		detail float32
	}{
		{"crowd", crowd.ActWalk, 0},
		{"crowd in full", crowd.ActWalk, -1},
		{"close-up", crowd.ActSay, 0},
		{"close-up in full", crowd.ActSay, -1},
	} {
		b.Run(c.name, func(b *testing.B) {
			g := start(b, setup{seed: 42, device: wgpu.NewPlugin(wgpu.Config{}), width: 1920, height: 1080, detail: c.detail})
			r := g.app.MustResource[gfx.Renderer]()
			for g.at.Tick < 240 || g.at.Scene.Act < c.act { // what is in view is there, the pipelines are built
				g.tick()
			}
			from := r.Stats()
			times := make([]time.Duration, 0, b.N)
			for b.Loop() {
				if g.at.Scene.Act != c.act {
					b.Fatal("the scene is over; run fewer frames")
				}
				at := time.Now()
				g.tick()
				times = append(times, time.Since(at))
			}
			to := r.Stats()
			slices.Sort(times)
			n := float64(to.Frames - from.Frames)
			b.ReportMetric(float64(times[len(times)*99/100].Microseconds()), "p99-µs")
			b.ReportMetric(float64(to.Draws-from.Draws)/n, "draws/op")
			b.ReportMetric(float64(to.Instances-from.Instances)/n, "instances/op")
			b.ReportMetric(float64(to.Device.HeapUsage)/(1<<20), "GPU-MiB")
			b.ReportMetric(float64(to.PoseSamples), "palettes")
			if to.JointOverflows != 0 || to.PoseSamples == 0 {
				b.Fatalf("invalid crowd frame: %d overflows, %d palettes", to.JointOverflows, to.PoseSamples)
			}
		})
	}
}
