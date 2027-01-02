package integration

import (
	"errors"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// TestViewsCullAndShadowIndependently draws two places a kilometre apart,
// each a cube on a floor lit by a shadowing sun, one view looking at each:
// farther apart than either view's shadow distance, and each out of the
// other's frustum. Every view of the two-view packet must come out as it
// does alone, so each view culls and fits its shadow cascades for itself
// (§15.12, "one camera per packet is not enough"), and each must show its
// cube's shadow.
func TestViewsCullAndShadowIndependently(t *testing.T) {
	backend := gfx.Backend(os.Getenv("GOD3_GFX_BACKEND"))
	if backend == "" {
		backend = gfx.BackendSoftware
	}
	dev, err := wgpu.Open(wgpu.Config{Backend: backend})
	if errors.Is(err, gfx.ErrNoAdapter) {
		t.Skipf("no %s adapter: %v", backend, err)
	}
	if err != nil {
		t.Fatal(err)
	}
	r, err := render.New(dev, render.Config{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		r.Close()
		dev.Close()
	})
	cube, err := r.CreateMesh(shapes.CubeMesh())
	if err != nil {
		t.Fatal(err)
	}
	if err := r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	const w, h = 64, 64
	place := func(x float32) []gfx.Instance {
		return []gfx.Instance{
			{Mesh: cube, Transform: mgl32.Translate3D(x, -1, 0).Mul4(mgl32.Scale3D(8, 0.1, 8)), Color: mgl32.Vec4{0.8, 0.8, 0.8, 1}},
			{Mesh: cube, Transform: mgl32.Translate3D(x, 0, 0).Mul4(mgl32.Scale3D(0.5, 0.5, 0.5)), Color: mgl32.Vec4{0.9, 0.5, 0.2, 1}},
		}
	}
	look := func(x float32) gfx.View {
		eye := mgl32.Vec3{x + 3, 4, 6}
		return gfx.View{Width: w, Height: h, View: mgl32.LookAtV(eye, mgl32.Vec3{x, -0.5, 0}, mgl32.Vec3{0, 1, 0}),
			Proj: gfx.PerspectiveReverseZ(1, 1, 0.1), Clear: gfx.Color{A: 1}}
	}
	sun := func(shadows bool) gfx.DirectionalLight {
		return gfx.DirectionalLight{Direction: mgl32.Vec3{0.4, -1, -0.3}.Normalize(), Color: mgl32.Vec3{3, 3, 3},
			Ambient: 0.1, Shadows: shadows, ShadowDistance: 40}
	}
	instances := append(place(0), place(1000)...)
	draw := func(views []gfx.View, shadows bool) [][]byte {
		p := &gfx.FramePacket{Views: views, Sun: sun(shadows), Instances: instances}
		for range 200 {
			if err := r.Render(p); err != nil {
				t.Fatal(err)
			}
			if r.Settled(0).Settled {
				break
			}
		}
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
		out := make([][]byte, len(views))
		for i := range views {
			out[i] = make([]byte, w*h*4)
			if err := r.ReadView(i, out[i]); err != nil {
				t.Fatal(err)
			}
		}
		return out
	}
	a, b := look(0), look(1000)
	both := draw([]gfx.View{a, b}, true)
	aloneA := draw([]gfx.View{a}, true)[0]
	aloneB := draw([]gfx.View{b}, true)[0]
	unshadowedB := draw([]gfx.View{b}, false)[0]
	differ := func(x, y []byte) int {
		n := 0
		for i := 0; i < len(x); i += 4 {
			for c := range 3 {
				if d := int(x[i+c]) - int(y[i+c]); d > 8 || d < -8 {
					n++
					break
				}
			}
		}
		return n
	}
	lit := 0
	for i := 0; i < len(aloneB); i += 4 {
		if aloneB[i]+aloneB[i+1]+aloneB[i+2] > 30 {
			lit++
		}
	}
	if lit < w*h/4 {
		t.Fatalf("view B lights %d of %d pixels; the test shows nothing", lit, w*h)
	}
	if n := differ(aloneB, unshadowedB); n < 20 {
		t.Fatalf("view B with and without sun shadows differs in %d pixels; its cube casts no shadow", n)
	}
	if n := differ(both[0], aloneA); n > 0 {
		t.Errorf("view A drawn with view B differs from view A alone in %d pixels", n)
	}
	if n := differ(both[1], aloneB); n > 0 {
		t.Errorf("view B drawn after view A differs from view B alone in %d pixels: it shares view A's culling or shadows", n)
	}
}
