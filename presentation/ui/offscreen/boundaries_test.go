package offscreen_test

import (
	"image"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/core/progress"
	"github.com/trogonengine/trogon/presentation/ui/core/scrollview"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// outerBoundaries are the two ways to keep the picture of a box.
var outerBoundaries = map[string]func(widget.Widget) widget.Widget{
	"property": func(w widget.Widget) widget.Widget {
		b := primitives.Box(w)
		b.SetRepaintBoundary(true)
		return b
	},
	"wrapper": func(w widget.Widget) widget.Widget { return primitives.NewRepaintBoundary(primitives.Box(w)) },
}

// A boundary in a kept picture still shows after something else was drawn.
func TestNestedBoundary_SiblingRedraws(t *testing.T) {
	for name, outer := range outerBoundaries {
		t.Run(name, func(t *testing.T) {
			now := time.Unix(1000, 0)
			sibling := primitives.Text("ab")
			w := offscreen.NewWindow(primitives.VBox(outer(progress.New(progress.Indeterminate(true))), sibling), app.WithClock(func() time.Time { return now }))
			defer w.Close()
			w.Resize(200, 150, 1)
			spinner := func() (n int) {
				now = now.Add(400 * time.Millisecond)
				w.RequestRedraw()
				img, _ := w.Draw()
				for y := range 48 {
					for x := range 48 {
						if img.RGBAAt(x, y).A > 0 {
							n++
						}
					}
				}
				return n
			}
			spinner()
			if spinner() == 0 {
				t.Fatal("there is no spinner")
			}
			sibling.SetNeedsRedraw(true)
			for range 3 {
				if spinner() == 0 {
					t.Fatal("the spinner is gone")
				}
			}
		})
	}
}

// Without a window, nobody else draws the boundaries in a kept picture.
func TestNestedBoundary_Renderer(t *testing.T) {
	for name, outer := range outerBoundaries {
		fake(t)
		text := label()
		text.SetRepaintBoundary(true)
		root := at(60, 60, outer(box(60, 20, text)))
		r := offscreen.NewRenderer(200, 150, offscreen.WithBackground(widget.ColorWhite))
		for range 2 {
			r.Render(root)
			if got, want := painted(t, r.Image()), image.Rect(50, 50, 130, 90); got != want {
				t.Errorf("%s: painted %v, want %v", name, got, want)
			}
		}
	}
}

// An effect may reach out of the boundary around its own.
func TestNestedBoundary_EffectGrows(t *testing.T) {
	for name, outer := range outerBoundaries {
		t.Run(name, func(t *testing.T) {
			fake(t)
			fx := state.NewSignal([]textfx.Effect{glow(5)})
			text := primitives.Text("Hi").EffectsSignal(fx)
			text.SetRepaintBoundary(true)
			w := offscreen.NewWindow(at(60, 60, outer(box(60, 20, text))))
			defer w.Close()
			w.Background = widget.ColorWhite
			w.Resize(200, 150, 1)
			for _, s := range []int{5, 30, 10} {
				fx.Set([]textfx.Effect{glow(float32(s))})
				img, _ := w.Draw()
				if got, want := painted(t, img), image.Rect(60-s, 60-s, 120+s, 80+s); got != want {
					t.Errorf("a glow of %d paints %v, want %v", s, got, want)
				}
			}
		})
	}
}

// What is in a boundary moves with it, although neither is drawn again.
func TestNestedBoundary_Scrolls(t *testing.T) {
	for name, outer := range outerBoundaries {
		t.Run(name, func(t *testing.T) {
			y := state.NewSignal[float32](0)
			square := primitives.Box().Width(20).Height(20).Background(widget.ColorRed)
			square.SetRepaintBoundary(true)
			content := primitives.VBox(box(60, 60, primitives.Text(" ")), box(60, 40, outer(square)), box(60, 400, primitives.Text(" ")))
			w := offscreen.NewWindow(primitives.VBox(box(100, 120, scrollview.New(content, scrollview.ScrollYSignal(y), scrollview.ScrollbarOpt(scrollview.ScrollbarNever)))))
			defer w.Close()
			w.Background = widget.ColorWhite
			w.Resize(200, 150, 1)
			for _, s := range []int{0, 20, 70, 90, 0} {
				y.Set(float32(s))
				w.RequestRedraw()
				want := image.Rect(0, 60-s, 20, 80-s).Intersect(image.Rect(0, 0, 100, 120))
				for range 2 {
					img, _ := w.Draw()
					if got := painted(t, img); got != want {
						t.Errorf("scrolled by %d: painted %v, want %v", s, got, want)
					}
					w.RequestRedraw()
				}
			}
		})
	}
}

// An animation out of view lets the window rest, and goes on in view.
func TestEffects_AnimationOutOfView(t *testing.T) {
	for _, boundary := range []string{"none", "text", "wrapper"} {
		t.Run(boundary, func(t *testing.T) {
			f := fake(t)
			y := state.NewSignal[float32](0)
			text := primitives.Text("Hi").Effects(textfx.Shine{Every: time.Second})
			var kept widget.Widget = text
			switch boundary {
			case "text":
				text.SetRepaintBoundary(true)
			case "wrapper":
				kept = primitives.NewRepaintBoundary(text)
			}
			content := primitives.VBox(box(60, 20, kept), box(60, 400, primitives.Text(" ")))
			w := offscreen.NewWindow(box(100, 120, scrollview.New(content, scrollview.ScrollYSignal(y))))
			defer w.Close()
			w.Resize(200, 150, 1)
			for _, s := range []float32{0, 100, 0} {
				y.Set(s)
				w.RequestRedraw()
				w.Draw()
				calls := f.calls
				w.RequestRedraw()
				w.Draw()
				if moves := w.Window().NeedsAnimationFrame(); moves != (s == 0) || f.calls != calls && s != 0 {
					t.Errorf("scrolled by %v: asks for a frame %v, painted %d times", s, moves, f.calls-calls)
				}
			}
		})
	}
}

// The letters stay on the same pixels however far an effect reaches.
func TestEffects_GrowDoesNotMoveLetters(t *testing.T) {
	for name, wrap := range map[string]func(*primitives.TextWidget) widget.Widget{
		"property": func(t *primitives.TextWidget) widget.Widget { t.SetRepaintBoundary(true); return t },
		"wrapper":  func(t *primitives.TextWidget) widget.Widget { return primitives.NewRepaintBoundary(t) },
	} {
		for _, scale := range []float64{1.1, 1.25, 1.5, 1.75} {
			fx := state.NewSignal[[]textfx.Effect](nil)
			w := offscreen.NewWindow(at(10, 14, box(60, 50, wrap(primitives.Text("H").FontSize(40).EffectsSignal(fx)))))
			w.Background = widget.ColorWhite
			w.Resize(200, 150, scale)
			var first *image.RGBA
			for size := range 20 {
				// Nothing but the fill can be seen.
				fx.Set([]textfx.Effect{textfx.Glow{Size: float32(size), Paint: textfx.Solid(widget.RGBA(0, 0, 0, 0))}, textfx.Fill{}})
				img, _ := w.Draw()
				if first == nil {
					first = image.NewRGBA(img.Rect)
					copy(first.Pix, img.Pix)
				} else if !near(img, first) {
					t.Errorf("%s at %v: a glow of %d moves the letter", name, scale, size)
				}
			}
			w.Close()
		}
	}
}

func near(a, b *image.RGBA) bool {
	for i := range a.Pix {
		if d := int(a.Pix[i]) - int(b.Pix[i]); d > 4 || d < -4 {
			return false
		}
	}
	return true
}
