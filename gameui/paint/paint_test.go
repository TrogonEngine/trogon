package paint_test

import (
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/gameui"
	"github.com/trogonengine/trogon/gameui/paint"
	"github.com/trogonengine/ui/style"
	"github.com/trogonengine/ui/style/studio"
)

func layout(t *testing.T, root *gameui.Widget, view gameui.Viewport) *gameui.Frame {
	t.Helper()
	screen, err := gameui.Compile(root)
	if err != nil {
		t.Fatal(err)
	}
	f, err := screen.Layout(view, nil)
	if err != nil {
		t.Fatal(err)
	}
	if f.Viewport() != view {
		t.Fatalf("frame lost viewport %+v", view)
	}
	return f
}

func TestClipAgainstParentSafeAreaAndDestination(t *testing.T) {
	view := gameui.Viewport{Width: 100, Height: 80, Scale: 1.5, Safe: gameui.Insets{Left: 5, Top: 2, Right: 3, Bottom: 5}}
	f := layout(t, &gameui.Widget{ID: "root", Box: gameui.Fill(6), Children: []*gameui.Widget{
		{ID: "wide", Box: gameui.Fill(-4), Text: "An exceptionally long caption", Style: "subtitle"},
	}}, view)
	dst := image.NewRGBA(image.Rect(19, 0, 99, 63))
	visible := image.Rect(19, 11, 88, 63)
	p := paint.Painter{
		Resolve: func(item gameui.Item, state style.State, base style.Style) style.Style {
			if item.Style != "subtitle" || state != 0 || base.Text != studio.Default().Caption().Text {
				t.Fatalf("unexpected style for %q", item.ID)
			}
			base.Text.Size = 14
			base.Padding = image.Pt(8, 4)
			return base
		},
		Text: func(tile *image.RGBA, bounds image.Rectangle, item gameui.Item, s style.Style) {
			if tile.Bounds() != visible || bounds != image.Rect(8, 5, 94, 72) {
				t.Fatalf("clip %v, bounds %v", tile.Bounds(), bounds)
			}
			if s.Text.Size != 21 || s.Padding != image.Pt(12, 6) {
				t.Fatalf("expected one scale step, got %+v", s)
			}
			draw.Draw(tile, bounds, image.White, image.Point{}, draw.Src)
		},
	}
	if err := p.Draw(dst, f, paint.Input{}); err != nil {
		t.Fatal(err)
	}
	for y := dst.Rect.Min.Y; y < dst.Rect.Max.Y; y++ {
		for x := dst.Rect.Min.X; x < dst.Rect.Max.X; x++ {
			if (dst.RGBAAt(x, y).A != 0) != image.Pt(x, y).In(visible) {
				t.Fatalf("incorrect clip at (%d,%d)", x, y)
			}
		}
	}
}

func TestInteractionByIDAndDrawOrder(t *testing.T) {
	f := layout(t, &gameui.Widget{ID: "menu", Box: gameui.Fill(0), Children: []*gameui.Widget{
		{ID: "first", Action: "start", Style: "primary", Box: gameui.Fill(0)},
		{ID: "second", Action: "start", Box: gameui.Fill(0)},
		{ID: "group", Disabled: true, Box: gameui.Fill(0), Children: []*gameui.Widget{
			{ID: "locked", Action: "quit", Box: gameui.Fill(0)},
		}},
		{ID: "outside", Box: gameui.Box{Offsets: gameui.Rect{Left: 200, Right: 220, Bottom: 24}}, Text: "offscreen"},
	}}, gameui.Viewport{Width: 120, Height: 40, Scale: 1})
	hit, ok := f.Hit(60, 20)
	if !ok || hit.Source != "second" {
		t.Fatal(hit)
	}
	ids := [...]gameui.ID{"first", "second", "locked"}
	for _, tc := range []struct {
		input  paint.Input
		states [3]style.State
	}{
		{paint.Input{Focused: f.Focus("", false), Hovered: hit.Source, Pressed: hit.Source}, [3]style.State{style.Focused, style.Hovered | style.Pressed, style.Disabled}},
		{paint.Input{Hovered: "first", Focused: "first"}, [3]style.State{style.Hovered | style.Focused, 0, style.Disabled}},
		{paint.Input{Hovered: "locked", Pressed: "locked", Focused: "locked"}, [3]style.State{0, 0, style.Disabled}},
	} {
		dst := image.NewRGBA(image.Rect(0, 0, 120, 40))
		count := 0
		p := paint.Painter{
			Resolve: func(item gameui.Item, state style.State, base style.Style) style.Style {
				if count >= len(ids) || item.ID != ids[count] || state != tc.states[count] {
					t.Fatalf("step %d got %q state %v", count, item.ID, state)
				}
				if base != studio.Default().Button(item.ID == "first", state) {
					t.Fatalf("incorrect button style for %q", item.ID)
				}
				count++
				return base
			},
		}
		if err := p.Draw(dst, f, tc.input); err != nil {
			t.Fatal(err)
		}
		if count != len(ids) || dst.RGBAAt(60, 20).A == 0 {
			t.Fatal("missing controls")
		}
	}
}

func TestFractionalClipMatchesHit(t *testing.T) {
	for _, offset := range []float64{.49, .5, .51, 1.5} {
		f := layout(t, &gameui.Widget{ID: "button", Text: "go", Box: gameui.Fill(offset), Action: "go"}, gameui.Viewport{Width: 64, Height: 32, Scale: 1})
		dst := image.NewRGBA(image.Rect(0, 0, 64, 32))
		p := paint.Painter{
			Resolve: func(_ gameui.Item, _ style.State, s style.Style) style.Style {
				s.Shadow = style.Shadow{}
				return s
			},
			Text: func(tile *image.RGBA, bounds image.Rectangle, _ gameui.Item, _ style.Style) {
				draw.Draw(tile, bounds, image.Black, image.Point{}, draw.Src)
			},
		}
		if err := p.Draw(dst, f, paint.Input{}); err != nil {
			t.Fatal(err)
		}
		for y := range dst.Rect.Dy() {
			for x := range dst.Rect.Dx() {
				_, hit := f.Hit(float64(x)+.5, float64(y)+.5)
				if hit != (dst.RGBAAt(x, y).A != 0) {
					t.Fatalf("offset %v: click and clip disagree at (%d,%d)", offset, x, y)
				}
			}
		}
	}
}

func TestShadowCannotEscapeParentClip(t *testing.T) {
	view := gameui.Viewport{Width: 64, Height: 48, Scale: 1, Safe: gameui.Insets{Left: 1, Top: 2, Right: 3, Bottom: 4}}
	f := layout(t, &gameui.Widget{ID: "parent", Box: gameui.Fill(4), Children: []*gameui.Widget{
		{ID: "box", Style: "shadow", Box: gameui.Fill(3)},
	}}, view)
	if f.ParentClip("parent") != (gameui.Rect{Left: 1, Top: 2, Right: 61, Bottom: 44}) || f.ParentClip("unknown") != (gameui.Rect{}) {
		t.Fatal("bad parent clip")
	}
	p := paint.Painter{Resolve: func(_ gameui.Item, _ style.State, s style.Style) style.Style {
		s.Shadow = style.Shadow{Color: style.RGB(0x00ffff), Offset: image.Pt(0, 6)}
		return s
	}}
	dst := image.NewRGBA(image.Rect(0, 0, 64, 48))
	if err := p.Draw(dst, f, paint.Input{}); err != nil {
		t.Fatal(err)
	}
	if dst.RGBAAt(32, 39).A == 0 || dst.RGBAAt(32, 40).A != 0 {
		t.Fatal("shadow must extend beyond the box and stop at its parent")
	}
}

func TestNamedMaterial(t *testing.T) {
	f := layout(t, &gameui.Widget{ID: "panel", Style: "hologram", Box: gameui.Fill(0)}, gameui.Viewport{Width: 10, Height: 10, Scale: 1})
	p := paint.Painter{Resolve: func(item gameui.Item, _ style.State, s style.Style) style.Style {
		s.Fill.Material = item.Style
		return s
	}}
	dst := image.NewRGBA(image.Rect(0, 0, 10, 10))
	err := p.Draw(dst, f, paint.Input{})
	if err == nil || !strings.Contains(err.Error(), "panel") || !strings.Contains(err.Error(), "hologram") {
		t.Fatalf("missing material context: %v", err)
	}
	p.Materials = style.Materials{"hologram": {Shade: func(style.Sample) color.NRGBA { return style.RGB(0x123456) }}}
	if err := p.Draw(dst, f, paint.Input{}); err != nil {
		t.Fatal(err)
	}
	if dst.RGBAAt(2, 2) != (color.RGBA{R: 0x12, G: 0x34, B: 0x56, A: 255}) {
		t.Fatal("shader did not run")
	}
}
