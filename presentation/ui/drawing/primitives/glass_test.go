package primitives_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/core/scrollview"
	"github.com/trogonengine/trogon/presentation/ui/drawing/glass"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func glassBox(w, h float32) *primitives.BoxWidget {
	m := glass.Clear()
	return primitives.Box(primitives.Box().Width(w).Height(h)).Background(widget.RGBA(1, 0, 0, .5)).Rounded(8).Glass(&m)
}

func TestPanes(t *testing.T) {
	hidden := glassBox(10, 10)
	hidden.SetVisible(false)
	zoomed := primitives.Zoomed(glassBox(20, 20)).Set(primitives.Zoom{Scale: 2, Opacity: .5})
	scrolled := scrollview.New(primitives.VBox(primitives.Box().Height(40), glassBox(50, 100)))
	root := primitives.VBox(glassBox(100, 30), hidden, primitives.Box(zoomed).PaddingLeft(5), primitives.Box(scrolled).Height(60))
	w := offscreen.NewWindow(root, app.WithComposedGlass())
	defer w.Close()
	w.Resize(300, 300, 2)
	img, _ := w.Draw()
	panes := primitives.Panes(root, 2)
	if len(panes) != 3 {
		t.Fatalf("there are %d panes: %+v", len(panes), panes)
	}
	if p := panes[0]; p.Bounds != geometry.NewRect(0, 0, p.Bounds.Width(), 60) || p.Radius != 16 || p.Scale != 2 || p.Opacity != 1 ||
		p.Plate != (glass.Color{R: 255, A: 128}) || p.Material != glass.Clear() || !p.Clip.IsEmpty() {
		t.Errorf("the first one is %+v", p)
	}
	if p := panes[1]; p.Bounds.Min != geometry.Pt(10, 80) || p.Bounds.Height() != 80 || p.Radius != 32 || p.Scale != 4 || p.Opacity != .5 {
		t.Errorf("the zoomed one is %+v", p)
	}
	if p := panes[2]; p.Clip.Min != geometry.Pt(0, 160) || p.Clip.Height() != 120 || p.Bounds.Min.Y != 240 {
		t.Errorf("the scrolled one is %+v", p)
	}
	if a := img.RGBAAt(20, 20).A; a != 0 {
		t.Errorf("the box draws its plate too: %d", a)
	}

	// A window that says nothing has the plate.
	plain := offscreen.NewWindow(glassBox(100, 30))
	defer plain.Close()
	plain.Resize(300, 300, 1)
	if img, _ := plain.Draw(); img.RGBAAt(20, 20).A < 120 {
		t.Errorf("the plate is %v", img.RGBAAt(20, 20))
	}
}
