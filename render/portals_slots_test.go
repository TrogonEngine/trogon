package render

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/render/null"
)

// mirrorRoom is a window view in front of a mirror, on the null device.
func mirrorRoom(t *testing.T, cfg Config) (*Renderer, *null.Device, *gfx.FramePacket) {
	t.Helper()
	cfg.DisableRayTracing = true
	r, dev := newRenderer(t, null.Config{SurfaceWidth: 320, SurfaceHeight: 200}, cfg)
	if err := r.PrewarmBuiltins(gfx.FormatBGRA8Unorm); err != nil {
		t.Fatal(err)
	}
	id, err := r.CreateMesh(cube())
	if err != nil {
		t.Fatal(err)
	}
	p := packet([]gfx.MeshID{id}, 1)
	p.Views[0] = gfx.View{Target: gfx.TargetSurface, Width: 320, Height: 200, Proj: gfx.PerspectiveReverseZ(1, 1.6, .1), View: mgl32.Translate3D(0, 0, -3)}
	p.Portals = []gfx.Portal{{Transform: mgl32.Ident4(), Size: mgl32.Vec2{2, 1.5}}}
	return r, dev, p
}

// The first fog drops the targets of all views. A camera that nobody watches
// is not drawn then, but its openings still name the views behind them.
func TestFirstFogWithHiddenScreen(t *testing.T) {
	r, _, p := mirrorRoom(t, Config{})
	tex, err := r.CreateViewTexture("camera", 64, 64)
	if err != nil {
		t.Fatal(err)
	}
	main := p.Views[0]
	main.View = mgl32.Translate3D(0, 0, 50)
	p.Views = []gfx.View{main, {Target: gfx.TargetTexture, Texture: tex, WhenSeen: true, Proj: main.Proj, View: mgl32.Translate3D(0, 0, -3)}}
	for i := range 4 {
		if i == 2 {
			p.FogVolumes = []gfx.FogVolume{{Transform: mgl32.Ident4(), Density: .1}}
		}
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
	}
}
