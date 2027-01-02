package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// The history of traced light follows a surface that moves, in both kinds of
// view and in every tile, and starts again on a new one.
func TestPathObjectHistory(t *testing.T) {
	for _, view := range []string{"perspective", "parallel", "tiles"} {
		t.Run(view, func(t *testing.T) {
			const w, h = 64, 320
			s := newIndirectStage(t, w, h, Config{NoBackgroundPrewarm: true, AntiAliasing: AATemporal})
			if view == "tiles" {
				s.r.limits.MaxStorageBufferBindingSize = pathBytes(64, 192)
			}
			s.looksDown(4)
			if view == "parallel" {
				s.p.Views[0].Proj = orthoReverseZ(1, 5, .1, 100)
			}
			s.put(shapes.QuadMesh(), matte(.8), mgl32.Vec3{}, mgl32.Vec3{3, 1, 9})
			in := &s.p.Instances[0]
			in.MotionID = 123
			s.p.Environment.RayTracing = true
			s.p.Environment.LightTracing = gfx.LightTracing{Mode: gfx.TracedFull, Bounces: 1}
			s.traced(gfx.TracedFull, 8)
			if n := len(s.r.views[0].path.tiles); (n > 1) != (view == "tiles") {
				t.Fatalf("%d tiles", n)
			}
			history := func() float32 {
				t.Helper()
				s.p.Frame++
				img, err := s.r.CaptureTracedLight(s.p, true)
				if err != nil {
					t.Fatal(err)
				}
				v := img.Surface[h*4/5*w+w/2]
				t.Log("depth, history, motion", v.Z, v.Frames, s.r.frame.MotionActive)
				return v.Frames
			}
			base := history()
			in.Transform[13] += .5
			followed := history()
			in.Transform[12] += .3
			slid := history()
			in.MotionID++
			fresh := history()
			if base <= 1 || followed <= base || slid <= followed || fresh != 1 {
				t.Fatal("history belongs to a moving surface and to no other")
			}
			plane := shapes.QuadMesh()
			plane.Skin = make([]gfx.Influence, len(plane.Vertices)/plane.Format.Floats())
			for i := range plane.Skin {
				plane.Skin[i].Weights[0] = 1
			}
			pal, joints := s.p.AddPalette(1)
			joints[0] = mgl32.Ident4()
			in.Mesh, in.Palette = s.mesh(plane), pal
			s.traced(gfx.TracedFull, 5)
			static := history()
			joints[0] = mgl32.Translate3D(.1, .45, 0)
			if deformed := history(); static <= 1 || deformed <= static {
				t.Fatal("a joint lost the history")
			}
		})
	}
}
