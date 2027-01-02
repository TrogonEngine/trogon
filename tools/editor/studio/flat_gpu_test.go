package studio

import (
	"image"
	"os"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/testscene"
)

// Compare the actual scene2d pipeline with the UI fallback, including
// selection outlines, edge clipping and non-integral display scaling.
func TestMapPass(t *testing.T) {
	backend := gfx.Backend(os.Getenv("GOD3_GFX_BACKEND"))
	if backend == "" {
		backend = gfx.BackendSoftware
	}
	dev, err := wgpu.Open(wgpu.Config{Backend: backend})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := dev.Close(); err != nil {
			t.Error(err)
		}
	}()
	r, err := render.New(dev, render.Config{ShadowSize: 64, ProbeSize: 16, TargetBucket: 32})
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
	}()
	a := openPlatform(t, platformMap(t))
	// Include a sloped fill and its selected vertex markers.
	a.pick(7, 1)
	a.nudge("polygon/enabled", 0, 1)
	if a.s.current().shape.Count != 3 {
		t.Fatal(a.s.status)
	}
	s := a.s
	out := image.Pt(251, 161)
	s.paintAt(a.size, out)
	// The next paint reuses the CPU layer. Snapshot the reference first.
	want := image.NewRGBA(s.layer.Rect)
	copy(want.Pix, s.layer.Pix)
	if err := s.mapLayer.open(r, gfx.FormatRGBA8Unorm); err != nil {
		t.Fatal(err)
	}
	defer s.mapLayer.close()
	s.paintAt(a.size, out)
	panel := s.mapLayer.panel
	if panel.Empty() || s.layer.RGBAAt(center(panel).X, center(panel).Y).A != 0 {
		t.Fatal("chrome covers panel", panel)
	}
	img := image.NewRGBA(image.Rectangle{Max: panel.Size()})
	p := gfx.FramePacket{Frame: 1, Views: []gfx.View{testscene.View(uint32(panel.Dx()), uint32(panel.Dy()))}, Sun: testscene.Sun()}
	draw := func() {
		t.Helper()
		if err := r.Render(&p); err != nil {
			t.Fatal(err)
		}
		if err := r.ReadView(0, img.Pix); err != nil {
			t.Fatal(err)
		}
	}
	draw()
	for y := range panel.Dy() {
		for x := range panel.Dx() {
			got, w := img.RGBAAt(x, y), want.RGBAAt(x+panel.Min.X, y+panel.Min.Y)
			if got != w {
				t.Fatalf("pixel %d,%d = %v, want %v", x, y, got, w)
			}
		}
	}
	s.flat = false
	s.paintAt(a.size, out)
	p.Frame++
	draw()
	if img.RGBAAt(0, 0) == want.RGBAAt(panel.Min.X, panel.Min.Y) {
		t.Fatal("map stayed on in 3D")
	}
}
