package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

// Measure CPU encoding only. Each page sees a different subset of the
// same meshes. Force redraws so the layer cache cannot hide the cost.
func BenchmarkShadowPages(b *testing.B) {
	for _, tc := range []struct {
		name           string
		meshes, lights int
	}{
		{"single", 256, 1},
		{"instanced", 16, 8},
		{"mixed", 256, 8},
	} {
		b.Run(tc.name, func(b *testing.B) {
			r, d := newRenderer(b, null.Config{}, Config{
				VirtualShadows: tc.lights > 1, NoShadowCache: true, ShadowSize: 128,
			})
			defer closeAll(b, r, d)
			p := pagedSpotScene(b, r, tc.lights)
			meshes := make([]gfx.MeshID, tc.meshes)
			for i := range meshes {
				id, err := r.CreateMesh(cube())
				if err != nil {
					b.Fatal(err)
				}
				meshes[i] = id
			}
			p.Instances = packet(meshes, 4608).Instances
			for i := range p.Instances {
				x, z := float32(i%64)-32, -float32(i/64)-2
				p.Instances[i].Transform = mgl32.Translate3D(x, 0, z)
			}
			for i := range p.Lights {
				p.Lights[i].Position[0] = float32(i)*4 - 12
			}
			if err := r.Render(p); err != nil {
				b.Fatal(err)
			}
			pass := shadowPass{r}
			r.ctx.Packet = p
			b.ReportAllocs()
			for b.Loop() {
				r.cmds.Reset()
				r.casters.data = r.casters.data[:0]
				r.casters.bounds = r.casters.bounds[:0]
				if err := pass.Encode(&r.ctx); err != nil {
					b.Fatal(err)
				}
			}
			draws := 0
			for _, c := range r.cmds.Cmds {
				if c.Op == gfx.OpDrawIndexed {
					draws++
				}
			}
			if draws == 0 {
				b.Fatal("expected shadow draws")
			}
			b.ReportMetric(float64(draws), "draws/frame")
			b.ReportMetric(float64(len(r.cmds.Passes)), "pages/frame")
			b.ReportMetric(float64(len(r.cmds.Cmds)), "cmds/frame")
		})
	}
}
