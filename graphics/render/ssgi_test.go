package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestScreenBounce(t *testing.T) {
	s := newStage(t, 64, 64, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	p := s.p
	p.Views[0].View = mgl32.LookAtV(mgl32.Vec3{0, 1, 0}, mgl32.Vec3{}, mgl32.Vec3{0, 0, -1})
	floor := gfx.Instance{Mesh: s.mesh(shapes.QuadMesh()), Transform: mgl32.Ident4(), Color: mgl32.Vec4{1, 1, 1, 1}, Material: s.unlit(mgl32.Vec4{.02, .02, .02, 1})}
	step := floor
	step.Transform = mgl32.Translate3D(-1, .1, 0)
	step.Material = s.unlit(mgl32.Vec4{1, 0, 0, 1})
	p.Instances = []gfx.Instance{floor, step}
	before := s.draw().NRGBAAt(34, 32)
	p.Frame++
	p.Environment.ScreenBounce = 1
	after := s.draw().NRGBAAt(34, 32)
	if int(after.R) <= int(before.R)+4 || after.G != before.G {
		t.Fatalf("screen bounce %v -> %v", before, after)
	}
	opts := s.r.SceneOptions()
	opts.ScreenBounce = 1
	if err := s.r.SetSceneOptions(opts); err != nil {
		t.Fatal(err)
	}
	p.Frame++
	p.Environment.ScreenBounce = 0
	if c := s.draw().NRGBAAt(34, 32); c != after {
		t.Fatalf("scene setting gave %v, want %v", c, after)
	}
	p.Frame++
	p.Environment.ScreenBounce = -1
	if c := s.draw().NRGBAAt(34, 32); c != before {
		t.Fatalf("override gave %v, want %v", c, before)
	}
}
