package offscreen_test

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/core/scrollview"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// fakeEngine fills the whole text and a margin as wide as the Glow with its
// color, so that anything cut off shows. A Shine is animated.
type fakeEngine struct {
	calls   int
	times   []time.Duration
	effects []textfx.Effect
}

func fake(t *testing.T) *fakeEngine {
	f := &fakeEngine{}
	oldNew, oldAnimated, oldReach := render.NewEffectRenderer, render.EffectsAnimated, render.EffectsReach
	t.Cleanup(func() {
		render.NewEffectRenderer, render.EffectsAnimated, render.EffectsReach = oldNew, oldAnimated, oldReach
	})
	render.NewEffectRenderer = func() render.EffectRenderer { return f }
	render.EffectsAnimated = func(effects []textfx.Effect) bool {
		for _, e := range effects {
			if _, ok := e.(textfx.Shine); ok {
				return true
			}
		}
		return false
	}
	render.EffectsReach = func(effects []textfx.Effect, _ geometry.Size) geometry.Insets {
		return geometry.UniformInsets(glowOf(effects).Size)
	}
	return f
}

func glowOf(effects []textfx.Effect) textfx.Glow {
	for _, e := range effects {
		if g, ok := e.(textfx.Glow); ok {
			return g
		}
	}
	return textfx.Glow{}
}

func (f *fakeEngine) Draw(t *textfx.Text, effects []textfx.Effect, now time.Duration) (*image.RGBA, image.Point) {
	f.calls++
	f.times = append(f.times, now)
	f.effects = effects
	g := glowOf(effects)
	r := int(g.Size*t.Scale + .5)
	img := image.NewRGBA(image.Rect(0, 0, int(t.Size.Width*t.Scale)+2*r, int(t.Size.Height*t.Scale)+2*r))
	c := widget.ColorRed
	if len(g.Paint.Colors) > 0 {
		c = g.Paint.Colors[0]
	}
	cr, cg, cb, _ := c.RGBA8()
	draw.Draw(img, img.Rect, image.NewUniform(color.RGBA{cr, cg, cb, 255}), image.Point{}, draw.Src)
	return img, image.Pt(-r, -r)
}

func glow(size float32) textfx.Glow {
	return textfx.Glow{Size: size, Paint: textfx.Solid(widget.ColorRed)}
}

// painted returns the rectangle of the red pixels, and fails if it has holes.
func painted(t *testing.T, img *image.RGBA) image.Rectangle {
	t.Helper()
	var r image.Rectangle
	n := 0
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			if c := img.RGBAAt(x, y); c.R > 200 && c.G < 50 {
				r = r.Union(image.Rect(x, y, x+1, y+1))
				n++
			}
		}
	}
	if n != r.Dx()*r.Dy() {
		t.Errorf("the picture has holes: %d pixels in %v", n, r)
	}
	return r
}

func box(w, h float32, child widget.Widget) widget.Widget {
	return primitives.Sized(child, primitives.Fixed(w), primitives.Fixed(h))
}

// label is a text of 60 × 20 points with a glow of 10.
func label() *primitives.TextWidget { return primitives.Text("Hi").FontSize(14).Effects(glow(10)) }

func at(x, y float32, child widget.Widget) widget.Widget {
	return primitives.Stack(primitives.Sized(child, primitives.Hug(), primitives.Hug()).Offset(x, y)).Width(200).Height(150)
}

func TestEffects_NotCutOff(t *testing.T) {
	boundary := func(w widget.Widget) widget.Widget {
		w.(interface{ SetRepaintBoundary(bool) }).SetRepaintBoundary(true)
		return w
	}
	roots := map[string]func() widget.Widget{
		"box": func() widget.Widget { return at(40, 30, box(60, 20, label())) },
		"text is a boundary": func() widget.Widget {
			l := label()
			l.SetRepaintBoundary(true)
			return at(40, 30, box(60, 20, l))
		},
		"container is a boundary": func() widget.Widget {
			return at(40, 30, boundary(primitives.Box(box(60, 20, label()))))
		},
		"nested boundaries": func() widget.Widget {
			return at(40, 30, boundary(primitives.Box(boundary(primitives.Box(box(60, 20, label()))))))
		},
		"repaint boundary": func() widget.Widget {
			return at(40, 30, primitives.NewRepaintBoundary(box(60, 20, label())))
		},
	}
	for name, root := range roots {
		for _, scale := range []float64{1, 1.5, 2} {
			t.Run(fmt.Sprint(name, " ", scale), func(t *testing.T) {
				f := fake(t)
				w := offscreen.NewWindow(root())
				defer w.Close()
				w.Background = widget.ColorWhite
				w.Resize(200, 150, scale)
				s := func(v float64) int { return int(v * scale) }
				want := image.Rect(s(30), s(20), s(110), s(60))
				for range 3 { // the later ones come from a cache
					img, _ := w.Draw()
					if got := painted(t, img); got != want {
						t.Fatalf("painted %v, want %v", got, want)
					}
					w.RequestRedraw()
				}
				if f.calls != 1 {
					t.Errorf("a text that stays the same was painted %d times", f.calls)
				}
			})
		}
	}
}

// A scroll view clips on purpose, and a text whose glow alone can be seen is
// not left out.
func TestEffects_ScrollView(t *testing.T) {
	fake(t)
	y := state.NewSignal[float32](0)
	content := primitives.VBox(box(100, 30, primitives.Text(" ")), box(60, 20, label()), box(100, 300, primitives.Text(" ")))
	w := offscreen.NewWindow(at(40, 30, box(100, 80, scrollview.New(content, scrollview.ScrollYSignal(y), scrollview.ScrollbarOpt(scrollview.ScrollbarNever)))))
	defer w.Close()
	w.Background = widget.ColorWhite
	w.Resize(200, 150, 1)
	for _, tt := range []struct {
		scroll float32
		want   image.Rectangle
	}{
		{0, image.Rect(40, 50, 110, 90)}, // cut off on the left
		{35, image.Rect(40, 30, 110, 55)},
		{55, image.Rect(40, 30, 110, 35)}, // only the glow
		{70, image.Rectangle{}},
	} {
		y.Set(tt.scroll)
		w.RequestRedraw()
		img, _ := w.Draw()
		if got := painted(t, img); got != tt.want {
			t.Errorf("scrolled by %v: painted %v, want %v", tt.scroll, got, tt.want)
		}
	}
}

func TestEffects_ChangeLeavesNothingBehind(t *testing.T) {
	fake(t)
	effects := state.NewSignal([]textfx.Effect{glow(20)})
	text := primitives.Text("Hi").EffectsSignal(effects)
	text.SetRepaintBoundary(true)
	w := offscreen.NewWindow(at(40, 40, box(60, 20, text)))
	defer w.Close()
	w.Background = widget.ColorWhite
	w.Resize(200, 150, 1)
	for _, size := range []float32{20, 5, 25} {
		effects.Set([]textfx.Effect{glow(size)})
		s := int(size)
		img, _ := w.Draw()
		if got, want := painted(t, img), image.Rect(40-s, 40-s, 100+s, 60+s); got != want {
			t.Errorf("a glow of %v paints %v, want %v", size, got, want)
		}
	}
	effects.Set(nil)
	img, _ := w.Draw()
	if got := painted(t, img); !got.Empty() {
		t.Errorf("%v is left of the effects", got)
	}
	plain := offscreen.NewWindow(at(40, 40, box(60, 20, primitives.Text("Hi"))))
	defer plain.Close()
	plain.Background = widget.ColorWhite
	plain.Resize(200, 150, 1)
	if want, _ := plain.Draw(); !bytes.Equal(img.Pix, want.Pix) {
		t.Error("without effects it is not a plain text")
	}
}

func TestEffects_Animation(t *testing.T) {
	for _, boundary := range []string{"none", "text", "wrapper"} {
		t.Run(boundary, func(t *testing.T) {
			f := fake(t)
			now := time.Unix(1000, 0)
			effects := state.NewSignal([]textfx.Effect{glow(4), textfx.Shine{Every: time.Second}})
			text := primitives.Text("Hi").EffectsSignal(effects)
			var root widget.Widget = text
			switch boundary {
			case "text":
				text.SetRepaintBoundary(true)
			case "wrapper":
				root = primitives.NewRepaintBoundary(text)
			}
			w := offscreen.NewWindow(at(40, 40, box(60, 20, root)), app.WithClock(func() time.Time { return now }))
			defer w.Close()
			w.Resize(200, 150, 1)
			frame := func() {
				w.RequestRedraw()
				w.Draw()
			}
			for i := range 4 {
				frame()
				if want := time.Duration(i) * 250 * time.Millisecond; f.calls != i+1 || f.times[i] != want {
					t.Fatalf("frame %d: painted at %v, want %v last", i, f.times, want)
				}
				if !w.Window().NeedsAnimationFrame() {
					t.Fatalf("frame %d does not ask for another", i)
				}
				now = now.Add(250 * time.Millisecond)
			}

			// Static: painted once, then never again.
			effects.Set([]textfx.Effect{glow(4)})
			frame()
			calls := f.calls
			for range 3 {
				now = now.Add(time.Second)
				frame()
			}
			if f.calls != calls || w.Window().NeedsAnimationFrame() {
				t.Errorf("a static text was painted %d times more, and asks for a frame: %v", f.calls-calls, w.Window().NeedsAnimationFrame())
			}

			// Animated again, but hidden.
			effects.Set([]textfx.Effect{textfx.Shine{Every: time.Second}})
			frame()
			if !w.Window().NeedsAnimationFrame() {
				t.Fatal("it does not move again")
			}
			text.SetVisible(false)
			text.SetNeedsRedraw(true)
			calls = f.calls
			frame()
			frame()
			if f.calls != calls || w.Window().NeedsAnimationFrame() {
				t.Error("a hidden text is still animated")
			}
		})
	}
}

// An animation lets the window rest when it ends or its text goes away.
func TestEffects_AnimationLetsTheWindowRest(t *testing.T) {
	f := fake(t)
	text := primitives.Text("Hi").Effects(textfx.Shine{Every: time.Second})
	content := primitives.VBox(text)
	w := offscreen.NewWindow(content)
	defer w.Close()
	// drawUntil draws until done, for as long as a slow machine needs.
	drawUntil := func(done func() bool) bool {
		for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
			w.Draw()
			if done() {
				return true
			}
		}
		return false
	}
	if !drawUntil(func() bool { return f.calls >= 3 }) {
		t.Errorf("painted %d times, and no more", f.calls)
	}
	content.ClearChildren()
	w.Draw()
	calls := f.calls
	// An animation asks for its next frame much sooner than this.
	if !drawUntil(func() bool { time.Sleep(150 * time.Millisecond); return !w.Changed() }) {
		t.Error("the window draws although nothing in it moves")
	}
	if f.calls != calls {
		t.Error("a text that was removed is painted")
	}
}

// A text that is filled with its own color looks like a plain one: the same
// place, size and shape.
func TestEffects_SameAsPlainText(t *testing.T) {
	texts := map[string]func() *primitives.TextWidget{
		"line":  func() *primitives.TextWidget { return primitives.Text("Game Over").FontSize(27).Bold() },
		"lines": func() *primitives.TextWidget { return primitives.Text("a quick fox jumps over the dog").FontSize(19) },
		"center": func() *primitives.TextWidget {
			return primitives.Text("a quick fox jumps\nhigh").Align(primitives.TextAlignCenter)
		},
		"tall": func() *primitives.TextWidget { return primitives.Text("a\nb").LineHeight(1.7).Italic() },
	}
	for name, text := range texts {
		for _, scale := range []float64{1, 1.25, 1.5, 2} {
			picture := func(w widget.Widget) *image.RGBA {
				win := offscreen.NewWindow(at(13, 11, box(151, 120, w)))
				defer win.Close()
				win.Background = widget.ColorWhite
				win.Resize(200, 150, scale)
				img, _ := win.Draw()
				return img
			}
			plain := picture(text())
			got := picture(text().Effects(textfx.Fill{}))
			worst := 0
			for i := range got.Pix {
				d := int(got.Pix[i]) - int(plain.Pix[i])
				worst = max(worst, d, -d)
			}
			if worst > 12 {
				t.Errorf("%s at %v: a pixel differs by %d", name, scale, worst)
			}
		}
	}
}
