package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// Masked and wind casters keep a box per instance in the shadow cache. The
// last draw may grow and shrink without an index past the end.
func TestSceneTailShadowPoses(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*gfx.MaterialDesc)
	}{
		{"opaque", func(*gfx.MaterialDesc) {}},
		{"mask", func(d *gfx.MaterialDesc) { d.Alpha, d.Params.AlphaCutoff = gfx.AlphaMask, .5 }},
		{"wind", func(d *gfx.MaterialDesc) { d.Wind = gfx.WindBend{Sway: .3} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, d := newRenderer(t, null.Config{Lag: 2}, Config{VirtualShadows: true, VirtualSunShadows: true, ShadowSize: 128})
			defer closeAll(t, r, d)
			if err := r.PrewarmBuiltins(); err != nil {
				t.Fatal(err)
			}
			mesh, err := r.CreateMesh(shapes.CubeMesh())
			if err != nil {
				t.Fatal(err)
			}
			desc := defaultMaterialDesc()
			tc.edit(&desc)
			mat, err := r.CreateMaterial(&desc)
			if err != nil {
				t.Fatal(err)
			}
			p := &gfx.FramePacket{Sun: gfx.DirectionalLight{Direction: mgl32.Vec3{0, -1, 0}, Color: mgl32.Vec3{1, 1, 1}, Shadows: true}}
			p.Views = []gfx.View{{Width: 64, Height: 64, View: mgl32.LookAtV(mgl32.Vec3{0, 5, 10}, mgl32.Vec3{}, mgl32.Vec3{0, 1, 0}), Proj: gfx.PerspectiveReverseZ(1, 1, .1)}}
			p.Environment.Wind.Velocity = mgl32.Vec2{10, 0}
			for i := range 8 {
				p.Instances = append(p.Instances, gfx.Instance{Mesh: mesh, Material: mat, Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(float32(i)-4, 0, 0)})
			}
			s := NewScene(p)
			draw := func() {
				t.Helper()
				p.Environment.Wind.Seconds += .1
				s.UpdateFrame(p)
				if _, err := r.RenderScene(s); err != nil {
					t.Fatal(err)
				}
			}
			draw()
			draw()
			in := p.Instances[0]
			in.Transform = mgl32.Translate3D(0, 2, 0)
			for range 2 {
				first := s.Add(in)
				draw()
				if tc.name != "opaque" && len(r.shadowCache.poses) != len(r.order) {
					t.Fatal("boxes for", len(r.shadowCache.poses), "of", len(r.order), "casters")
				}
				second := s.Add(in)
				draw()
				s.Remove(second)
				draw()
				s.Remove(first)
				draw()
			}
		})
	}
}
