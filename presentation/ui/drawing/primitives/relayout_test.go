package primitives_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// TestSettersRelayout changes every layout setting on a widget that was
// already laid out: each must ask for a new layout once, and setting the
// same value again must not.
func TestSettersRelayout(t *testing.T) {
	type setter struct {
		name string
		call func()
	}
	box := primitives.Box(primitives.Text("a"), primitives.Text("b"))
	text := primitives.Text("a")
	setters := []setter{
		{"Padding", func() { box.Padding(1) }},
		{"PaddingXY", func() { box.PaddingXY(2, 3) }},
		{"PaddingTop", func() { box.PaddingTop(4) }},
		{"PaddingRight", func() { box.PaddingRight(4) }},
		{"PaddingBottom", func() { box.PaddingBottom(4) }},
		{"PaddingLeft", func() { box.PaddingLeft(4) }},
		{"Gap", func() { box.Gap(5) }},
		{"CrossAlign", func() { box.CrossAlign(primitives.CrossAxisEnd) }},
		{"SetDirection", func() { box.SetDirection(primitives.DirectionHorizontal) }},
		{"Width", func() { box.Width(100) }},
		{"Height", func() { box.Height(100) }},
		{"MinWidthValue", func() { box.MinWidthValue(10) }},
		{"MinHeightValue", func() { box.MinHeightValue(10) }},
		{"MaxWidthValue", func() { box.MaxWidthValue(200) }},
		{"MaxHeightValue", func() { box.MaxHeightValue(200) }},
		{"FontSize", func() { text.FontSize(30) }},
		{"Bold", func() { text.Bold() }},
		{"Italic", func() { text.Italic() }},
		{"FontFamily", func() { text.FontFamily("Other") }},
		{"Align", func() { text.Align(primitives.TextAlignCenter) }},
		{"MaxLines", func() { text.MaxLines(2) }},
		{"Ellipsis", func() { text.Ellipsis() }},
		{"LineHeight", func() { text.LineHeight(2) }},
	}

	ctx := widget.NewContext()
	root := primitives.VBox(box, text)
	asked := 0
	root.SetOnLayoutDirty(func() { asked++ })
	layout := func() {
		widget.LayoutChild(root, ctx, geometry.Loose(geometry.Sz(400, 400)))
		asked = 0
	}
	for _, s := range setters {
		layout()
		s.call()
		if asked != 1 {
			t.Errorf("%s: %d layouts asked for, want 1", s.name, asked)
		}
		layout()
		s.call()
		if asked != 0 {
			t.Errorf("%s with the same value: %d layouts asked for, want 0", s.name, asked)
		}
	}
}

// TestPaintSettersRedraw: settings that only change pixels ask for a redraw
// and not for a layout.
func TestPaintSettersRedraw(t *testing.T) {
	box, text := primitives.Box(), primitives.Text("a")
	root := primitives.VBox(box, text)
	root.SetRepaintBoundary(true)
	asked := 0
	root.SetOnLayoutDirty(func() { asked++ })
	widget.LayoutChild(root, widget.NewContext(), geometry.Loose(geometry.Sz(400, 400)))

	for name, call := range map[string]func(){
		"Background":  func() { box.Background(widget.ColorRed) },
		"Rounded":     func() { box.Rounded(4) },
		"BorderStyle": func() { box.BorderStyle(1, widget.ColorRed) },
		"ShadowLevel": func() { box.ShadowLevel(2) },
		"Color":       func() { text.Color(widget.ColorRed) },
	} {
		for _, again := range []bool{false, true} {
			box.ClearRedraw()
			text.ClearRedraw()
			root.ClearRedraw()
			root.ClearSceneDirty()
			call()
			if root.IsSceneDirty() == again {
				t.Errorf("%s (same value: %v): redraw = %v", name, again, again)
			}
		}
	}
	if asked != 0 {
		t.Errorf("%d layouts asked for, want 0", asked)
	}
}

// TestExpandedDrawsThroughDrawChild: a repaint boundary inside Expanded is
// painted by its own recording, not a second time into the parent's.
func TestExpandedDrawsThroughDrawChild(t *testing.T) {
	inner := &drawCounter{}
	inner.SetVisible(true)
	inner.SetRepaintBoundary(true)
	e := primitives.Expanded(inner)
	ctx := widget.NewContext()
	e.Layout(ctx, geometry.Tight(geometry.Sz(10, 10)))
	e.Draw(ctx, &recordingCanvas{})
	if inner.draws != 0 {
		t.Errorf("boundary drawn %d times into its parent's recording, want 0", inner.draws)
	}
}

type drawCounter struct {
	widget.WidgetBase
	draws int
}

func (d *drawCounter) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	return c.Smallest()
}
func (d *drawCounter) Draw(widget.Context, widget.Canvas)     { d.draws++ }
func (d *drawCounter) Event(widget.Context, event.Event) bool { return false }

// recordingCanvas is a canvas that records a repaint boundary.
type recordingCanvas struct{ widget.Canvas }

func (*recordingCanvas) IsBoundaryRecording() bool        { return true }
func (*recordingCanvas) PushTransform(geometry.Point)     {}
func (*recordingCanvas) PopTransform()                    {}
func (*recordingCanvas) TransformOffset() geometry.Point  { return geometry.Point{} }
func (*recordingCanvas) ScreenOriginBase() geometry.Point { return geometry.Point{} }
func (*recordingCanvas) ClipBounds() geometry.Rect        { return geometry.Rect{} }
