package offscreen_test

import (
	"image"
	"image/color"
	"image/draw"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/app"
	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/theme"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// lettersOnly paints letters without effects, in the size of the display.
type lettersOnly struct{ seen []textfx.Antialias }

func (e *lettersOnly) Draw(t *textfx.Text, _ []textfx.Effect, _ time.Duration) (*image.RGBA, image.Point) {
	e.seen = append(e.seen, t.Antialias)
	fine := 1
	if t.Antialias == textfx.High {
		fine = 2
	}
	var ink image.Rectangle
	for _, l := range t.Letters {
		ink = ink.Union(l.Mask.Rect)
	}
	ink = image.Rect(ink.Min.X/fine-1, ink.Min.Y/fine-1, ink.Max.X/fine+1, ink.Max.Y/fine+1)
	img := image.NewRGBA(image.Rectangle{Max: ink.Size()})
	r, g, b, _ := t.Color.RGBA8()
	for y := range ink.Dy() {
		for x := range ink.Dx() {
			sum := 0
			for _, l := range t.Letters {
				for k := range fine * fine {
					sum += int(l.Mask.AlphaAt((ink.Min.X+x)*fine+k%fine, (ink.Min.Y+y)*fine+k/fine).A)
				}
			}
			a := min(255, sum/fine/fine)
			if t.Antialias == textfx.Off {
				a = a / 128 * 255
			}
			img.Set(x, y, color.NRGBA{r, g, b, uint8(a)})
		}
	}
	return img, ink.Min
}

// Antialiasing changes the edges of a plain text, and not where it stands.
func TestAntialias_SamePlace(t *testing.T) {
	old := render.NewEffectRenderer
	t.Cleanup(func() { render.NewEffectRenderer = old })
	e := &lettersOnly{}
	render.NewEffectRenderer = func() render.EffectRenderer { return e }
	// middle returns the middle of the ink, and how many pixels are neither ink nor paper.
	middle := func(img *image.RGBA) (x, y float64, gray int) {
		ink := 0.
		for i := range img.Rect.Dy() {
			for j := range img.Rect.Dx() {
				a := float64(255 - img.RGBAAt(j, i).G)
				x, y, ink = x+a*float64(j), y+a*float64(i), ink+a
				if a > 0 && a < 255 {
					gray++
				}
			}
		}
		return x / ink, y / ink, gray
	}
	for _, scale := range []float64{1, 1.25, 2} {
		picture := func(a textfx.Antialias) (x, y float64, gray int) {
			win := offscreen.NewWindow(at(13, 11, box(151, 120, primitives.Text("a quick fox jumps\nhigh").FontSize(16).Color(widget.ColorBlack).Align(primitives.TextAlignCenter))),
				app.WithTextSettings(primitives.TextSettings{Antialias: a}))
			defer win.Close()
			win.Background = widget.ColorWhite
			win.Resize(200, 150, scale)
			img, _ := win.Draw()
			return middle(img)
		}
		x, y, gray := picture(textfx.Normal)
		if len(e.seen) != 0 {
			t.Fatal("a plain text went through the engine")
		}
		for a, off := range map[textfx.Antialias]float64{textfx.High: .3, textfx.Off: 1} { // hard pixels lose thin strokes
			gx, gy, g := picture(a)
			if math.Abs(gx-x) > off || math.Abs(gy-y) > off || !slices.Equal(e.seen, []textfx.Antialias{a}) {
				t.Errorf("%v at %v: the middle is at %.2f, %.2f instead of %.2f, %.2f, painted with %v", a, scale, gx, gy, x, y, e.seen)
			}
			if a == textfx.Off && (g > 0 || gray == 0) {
				t.Errorf("without antialiasing %d pixels are smooth, and %d with it", g, gray)
			}
			e.seen = nil
		}
	}
}

// The settings of a window reach all its texts at once, also those that are
// kept as pictures, under another theme or in an overlay.
func TestTextSettings_ChangeWhileOpen(t *testing.T) {
	f := fake(t)
	seen := map[textfx.Antialias]int{}
	render.NewEffectRenderer = func() render.EffectRenderer {
		return engineFunc(func(x *textfx.Text, fx []textfx.Effect, now time.Duration) (*image.RGBA, image.Point) {
			seen[x.Antialias]++
			return f.Draw(x, fx, now)
		})
	}
	text := func() *primitives.TextWidget { return primitives.Text("Hi").FontSize(14).Effects(glow(2)) }
	bounded := func() *primitives.TextWidget { w := text(); w.SetRepaintBoundary(true); return w }
	w := offscreen.NewWindow(primitives.VBox(
		text(), bounded(), primitives.NewRepaintBoundary(primitives.Box(text(), bounded())),
		primitives.ThemeScope(theme.DefaultDark(), bounded()),
		button.New(button.Text("Go"), button.Effects(glow(2))),
		primitives.Text("own").Effects(glow(2)).Antialias(textfx.Off),
	).Gap(8))
	defer w.Close()
	w.Resize(200, 300, 1)
	w.Background = widget.ColorWhite
	w.Frame()
	w.Window().Context().OverlayManager().PushOverlay(bounded(), nil)
	show := func() (red int) {
		t.Helper()
		clear(seen)
		img, changed := w.Draw()
		if !changed {
			t.Error("the window does not draw")
		}
		for i := 0; i < len(img.Pix); i += 4 {
			if img.Pix[i] > 200 && img.Pix[i+1] < 50 {
				red++
			}
		}
		// The window draws a few more frames before it rests.
		end := time.Now().Add(5 * time.Second)
		for time.Sleep(50 * time.Millisecond); w.Changed(); time.Sleep(50 * time.Millisecond) {
			w.Draw()
			if time.Now().After(end) {
				t.Fatal("the window does not rest")
			}
		}
		return red
	}
	if red := show(); red == 0 || seen[textfx.Normal] != 7 || seen[textfx.Off] != 1 {
		t.Fatalf("at first %d pixels are red, painted %v", red, seen)
	}
	w.SetTextSettings(primitives.TextSettings{Antialias: textfx.High})
	if red := show(); red == 0 || seen[textfx.High] != 7 || len(seen) != 1 {
		t.Errorf("%d pixels are red, painted %v", red, seen)
	}
	w.SetTextSettings(primitives.TextSettings{NoEffects: true})
	if red := show(); red != 0 && seen[textfx.Normal] > 0 {
		t.Errorf("without effects %d pixels are red, painted %v", red, seen)
	}
	w.SetTextSettings(w.TextSettings())
	if w.Changed() {
		t.Error("the same settings draw the window again")
	}
	w.SetTextSettings(primitives.TextSettings{})
	if red := show(); red == 0 || seen[textfx.Normal] != 7 {
		t.Errorf("with effects again %d pixels are red, painted %v", red, seen)
	}
}

type engineFunc func(*textfx.Text, []textfx.Effect, time.Duration) (*image.RGBA, image.Point)

func (f engineFunc) Draw(t *textfx.Text, fx []textfx.Effect, now time.Duration) (*image.RGBA, image.Point) {
	return f(t, fx, now)
}

// Without effects nothing moves, and the text has the color of its fill.
func TestTextSettings_NoEffects(t *testing.T) {
	f := fake(t)
	settings := primitives.TextSettings{NoEffects: true}
	text := primitives.Text("HHH").FontSize(40).Effects(textfx.Shine{Every: time.Second}, textfx.Fill{Paint: textfx.Solid(widget.ColorBlue)})
	w := offscreen.NewWindow(primitives.Box(text), app.WithTextSettings(settings))
	defer w.Close()
	r := offscreen.NewRenderer(200, 100, offscreen.WithTextSettings(settings))
	r.Render(text)
	img, _ := w.Draw()
	for name, img := range map[string]*image.RGBA{"window": img, "renderer": r.Image()} {
		blue := image.NewRGBA(img.Rect)
		draw.Draw(blue, img.Rect, img, image.Point{}, draw.Src)
		n := 0
		for i := 0; i < len(blue.Pix); i += 4 {
			if blue.Pix[i+3] == 255 && blue.Pix[i+2] == 255 && blue.Pix[i] == 0 {
				n++
			}
		}
		if n < 100 {
			t.Errorf("%s: %d pixels have the color of the fill", name, n)
		}
	}
	if f.calls != 0 || w.Window().NeedsAnimationFrame() || r.Animated() {
		t.Errorf("painted %d times, animated %v and %v", f.calls, w.Window().NeedsAnimationFrame(), r.Animated())
	}
}

func TestAntialias_Sources(t *testing.T) {
	old := render.NewEffectRenderer
	t.Cleanup(func() { render.NewEffectRenderer = old })
	e := &lettersOnly{}
	render.NewEffectRenderer = func() render.EffectRenderer { return e }
	live := state.NewSignal(textfx.High)
	for name, root := range map[string]widget.Widget{
		"text":   primitives.Text("a").Antialias(textfx.Off).AntialiasSignal(live),
		"button": button.New(button.Text("a"), button.Antialias(textfx.Off), button.AntialiasReadonlySignal(live)),
	} {
		e.seen = nil
		live.Set(textfx.High)
		w := offscreen.NewWindow(primitives.Box(root))
		w.Draw()
		live.Set(textfx.Off)
		w.Draw()
		live.Set(textfx.Normal) // plain again
		w.Draw()
		w.Close()
		if !slices.Equal(e.seen, []textfx.Antialias{textfx.High, textfx.Off}) {
			t.Errorf("%s: painted with %v", name, e.seen)
		}
	}
}
