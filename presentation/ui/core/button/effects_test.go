package button_test

import (
	"image"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/theme/material3"
	"github.com/trogonengine/trogon/presentation/ui/uitest"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// engine fills the bounds of each letter, moved up by the size of a glow.
type engine struct{ calls int }

func (e *engine) Draw(t *textfx.Text, effects []textfx.Effect, _ time.Duration) (*image.RGBA, image.Point) {
	e.calls++
	var all image.Rectangle
	for _, l := range t.Letters {
		all = all.Union(l.Mask.Rect)
	}
	img := image.NewRGBA(image.Rect(0, 0, all.Dx(), all.Dy()))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	up := 0
	if g, ok := effects[0].(textfx.Glow); ok {
		up = int(g.Size * t.Scale)
	}
	return img, all.Min.Sub(image.Pt(0, up))
}

func fake(t *testing.T) *engine {
	e := &engine{}
	newRenderer, animated, reach := render.NewEffectRenderer, render.EffectsAnimated, render.EffectsReach
	t.Cleanup(func() {
		render.NewEffectRenderer, render.EffectsAnimated, render.EffectsReach = newRenderer, animated, reach
	})
	render.NewEffectRenderer = func() render.EffectRenderer { return e }
	render.EffectsAnimated = func(all []textfx.Effect) bool { _, ok := all[0].(textfx.Move); return ok }
	render.EffectsReach = func(all []textfx.Effect, _ geometry.Size) geometry.Insets {
		g, _ := all[0].(textfx.Glow)
		return geometry.Insets{Top: g.Size}
	}
	return e
}

func bright(img *image.RGBA) (r image.Rectangle) {
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			if c := img.RGBAAt(x, y); c.R > 200 && c.G > 200 && c.B > 200 {
				r = r.Union(image.Rect(x, y, x+1, y+1))
			}
		}
	}
	return r
}

// The label is painted by the effects, where the same label without them is,
// and not cut off by the button.
func TestEffects(t *testing.T) {
	e := fake(t)
	fx := state.NewSignal([]textfx.Effect{textfx.Fill{}})
	scheme := button.ButtonColorScheme{FilledBg: widget.Hex(0x202020), FilledFg: widget.ColorWhite}
	window := func(o ...button.Option) (*offscreen.Window, *button.Widget) {
		b := button.New(append([]button.Option{button.Text("HHH"), button.PainterOpt(painter{scheme})}, o...)...)
		w := offscreen.NewWindow(primitives.Stack(primitives.Sized(b, primitives.Fixed(120), primitives.Fixed(40)).Offset(20, 50)))
		w.Background = widget.ColorBlack
		w.Resize(200, 120, 2)
		return w, b
	}
	plain, _ := window()
	defer plain.Close()
	img, _ := plain.Draw()
	want := bright(img)
	w, b := window(button.EffectsReadonlySignal(fx))
	defer w.Close()
	img, _ = w.Draw()
	if got := bright(img); want.Empty() || abs(got.Min.X-want.Min.X) > 2 || abs(got.Max.X-want.Max.X) > 2 || abs(got.Min.Y-want.Min.Y) > 2 || abs(got.Max.Y-want.Max.Y) > 2 {
		t.Errorf("the label is at %v, want %v", got, want)
	}
	if e.calls != 1 {
		t.Errorf("painted %d times", e.calls)
	}
	w.Draw()
	if e.calls != 1 {
		t.Error("painted again for nothing")
	}
	fx.Set([]textfx.Effect{textfx.Glow{Size: 45}})
	img, changed := w.Draw()
	if got := bright(img); !changed || abs(got.Min.Y-(want.Min.Y-90)) > 2 || abs(got.Dy()-want.Dy()) > 4 {
		t.Errorf("above the button the label is at %v", got)
	}
	if o := widget.PaintOverflow(b); o.Top < 45 || o.Top > 47 {
		t.Errorf("it reaches %v above", o.Top)
	}
	fx.Set(nil)
	if img, _ = w.Draw(); bright(img) != want {
		t.Errorf("without effects the label is at %v, want %v", bright(img), want)
	}
}

func abs(v int) int { return max(v, -v) }

// painter is that of a theme, with colors that can be measured.
type painter struct{ scheme button.ButtonColorScheme }

func (p painter) PaintButton(c widget.Canvas, s button.PaintState) {
	s.ColorScheme = p.scheme
	button.DefaultPainter{}.PaintButton(c, s)
}

func TestEffects_Animate(t *testing.T) {
	e := fake(t)
	now := time.Unix(5, 0)
	b := button.New(button.Text("Play"), button.PainterOpt(material3.ButtonPainter{Theme: material3.NewDark(widget.Hex(0x6750A4))}), button.Effects(textfx.Move{Size: 1}))
	w := offscreen.NewWindow(primitives.Box(b), app.WithClock(func() time.Time { return now }))
	defer w.Close()
	for range 3 {
		w.Draw()
		now = now.Add(time.Second)
		w.RequestRedraw()
	}
	if e.calls != 3 {
		t.Errorf("painted %d times in 3 frames", e.calls)
	}
	b.SetVisible(false)
	w.Draw()
	painted := e.calls
	w.RequestRedraw()
	w.Draw()
	if e.calls != painted {
		t.Error("a hidden button is still painted")
	}
}

// A canvas that cannot show the pictures gets the plain label.
func TestEffects_Plain(t *testing.T) {
	canvas := &uitest.MockCanvas{}
	b := button.New(button.Text("Play"), button.Effects(textfx.Fill{}))
	b.SetBounds(geometry.NewRect(0, 0, 80, 30))
	b.Draw(widget.NewContext(), canvas)
	if len(canvas.Texts) != 1 || canvas.Texts[0].Text != "Play" {
		t.Errorf("drew %v", canvas.Texts)
	}
}

// nothing paints no button, so that only the widget is measured.
type nothing struct{}

func (nothing) PaintButton(widget.Canvas, button.PaintState) {}

func TestEffects_NoneAllocateNothing(t *testing.T) {
	b := button.New(button.Text("Play"), button.PainterOpt(nothing{}))
	var ctx widget.Context = widget.NewContext()
	var canvas widget.Canvas = &uitest.MockCanvas{}
	if n := testing.AllocsPerRun(100, func() { b.Draw(ctx, canvas) }); n > 0 {
		t.Errorf("%v allocations", n)
	}
}
