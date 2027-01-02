package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

// One view's frame uniform and all CPU light preparation. No GPU waiting.
func BenchmarkReusedLighting(b *testing.B) {
	for _, tc := range []struct {
		name          string
		count, period int
	}{
		{"fixed16", 16, 0}, {"fixed256", 256, 0}, {"fixed1024", 1024, 0},
		{"editEvery30", 256, 30}, {"editEveryFrame", 256, 1}, {"twoEdits", 256, 1}, {"camera", 256, -1},
	} {
		b.Run(tc.name, func(b *testing.B) {
			r, d := newRenderer(b, null.Config{}, Config{LocalLights: tc.count, PixelLights: 8})
			defer closeAll(b, r, d)
			if err := r.PrewarmBuiltins(); err != nil {
				b.Fatal(err)
			}
			p := clusterPacketForBudget(tc.count)
			v := &p.Views[0]
			v.Width, v.Height = 1920, 1080
			if err := r.Render(p); err != nil {
				b.Fatal(err)
			}
			t := &r.views[0]
			two := tc.name == "twoEdits"
			step := func() {
				p.Frame++
				if tc.period < 0 {
					v.View = mgl32.Translate3D(.01*float32(p.Frame%100), 0, 0)
				}
				if tc.period > 0 && p.Frame%uint64(tc.period) == 0 {
					p.Lights[136].Position[0] = 2 - p.Lights[136].Position[0]
					if two {
						p.Lights[208].Position[0] = -14 - p.Lights[208].Position[0]
					}
				}
				r.fillViewFrame(p, v, t, 0)
			}
			for range 5 {
				step()
			}
			if t.lb.len() == 0 {
				b.Fatal("empty light lists")
			}
			b.ReportAllocs()
			for b.Loop() {
				step()
			}
		})
	}
}
