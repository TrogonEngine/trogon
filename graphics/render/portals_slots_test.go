package render

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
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

// The slot of a view behind a mirror goes to another window view.
func TestWindowViewTakesPortalSlot(t *testing.T) {
	for _, name := range []string{"second panel", "second panel, no mirror", "texture in front"} {
		t.Run(name, func(t *testing.T) {
			r, _, p := mirrorRoom(t, Config{})
			render := func() {
				t.Helper()
				if err := r.Render(p); err != nil {
					t.Fatal(err)
				}
			}
			for range 3 {
				render()
			}
			if r.stats.Portals.Views != 1 {
				t.Fatal("the mirror is not seen")
			}
			main := p.Views[0]
			if name == "texture in front" {
				tex, err := r.CreateViewTexture("map", 64, 64)
				if err != nil {
					t.Fatal(err)
				}
				p.Views = []gfx.View{{Target: gfx.TargetTexture, Texture: tex, Proj: main.Proj, View: mgl32.Translate3D(0, 0, 9)}, main}
			} else {
				left, right := main, main
				left.Target, left.Width = gfx.TargetPanel, 160
				right.Target, right.Width, right.X = gfx.TargetPanel, 160, 160
				p.Views = []gfx.View{left, right}
				if name == "second panel, no mirror" {
					p.Portals = nil
				}
			}
			render()
			render()
			if r.views[1].role != roleOutput || r.views[1].out == 0 {
				t.Error("the window view draws no picture")
			}
		})
	}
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
			p.FogVolumes = []weather.FogVolume{{Transform: mgl32.Ident4(), Density: .1}}
		}
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
	}
}

// A window that draws on change draws again after a resize until its mirrors
// have the new resolution.
func TestMirrorFollowsResizeAtRest(t *testing.T) {
	r, dev, p := mirrorRoom(t, Config{RedrawOnChange: true, AntiAliasing: AAOff})
	var pk gfx.Packets
	rest := func() uint32 {
		t.Helper()
		// Pipelines build in the background, so allow time and not frames.
		for deadline := time.Now().Add(30 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			*pk.Back() = *p
			pk.Publish()
			if !r.NeedsFrame(&pk) {
				return r.views[1].nativeW
			}
			q, _ := pk.Front()
			if _, err := r.drawScene(r.publishedScene(&pk, q), q); err != nil {
				t.Fatal(err)
			}
		}
		t.Fatal("the window never rests")
		return 0
	}
	small := rest()
	dev.SetSurfaceSize(1280, 800)
	p.Views[0].Width, p.Views[0].Height = 1280, 800
	if large := rest(); large < small*4-8 {
		t.Errorf("the mirror is %d pixels wide in a window of 1280, and was %d in one of 320", large, small)
	}
}
