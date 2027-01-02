package render

import (
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	gg "github.com/trogonengine/canvas"
	"github.com/trogonengine/canvas/scene"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// paintAt draws on a canvas and returns the pixels: directly, or through a
// recorded scene.
func paintAt(t *testing.T, w, h int, scale float64, recorded bool, fn func(widget.Canvas)) *image.RGBA {
	t.Helper()
	dc := gg.NewContext(w, h, gg.WithDeviceScale(scale))
	defer dc.Close()
	dc.ClearWithColor(gg.RGBA{R: 1, G: 1, B: 1, A: 1})
	canvas := NewCanvas(dc, w, h)
	if recorded {
		sc := scene.NewScene()
		rec := NewSceneCanvas(sc, w, h)
		rec.SetDeviceScale(float32(scale))
		fn(rec)
		canvas.ReplayScene(sc)
	} else {
		fn(canvas)
	}
	img := dc.Image()
	out := image.NewRGBA(img.Bounds())
	draw.Draw(out, out.Rect, img, img.Bounds().Min, draw.Src)
	return out
}

// diff returns the largest difference of a channel, and where it is.
func diff(a, b *image.RGBA) (worst int, at image.Point) {
	if a.Rect != b.Rect {
		return 999, a.Rect.Max
	}
	for i := range a.Pix {
		d := int(a.Pix[i]) - int(b.Pix[i])
		if d = max(d, -d); d > worst {
			worst, at = d, image.Pt(i%a.Stride/4, i/a.Stride)
		}
	}
	return worst, at
}

func eachScale(t *testing.T, fn func(t *testing.T, scale float64, recorded bool)) {
	for _, scale := range []float64{1, 1.25, 1.5, 2} {
		for _, recorded := range []bool{false, true} {
			t.Run(fmt.Sprintf("scale=%v/scene=%v", scale, recorded), func(t *testing.T) { fn(t, scale, recorded) })
		}
	}
}

func TestDrawScaledImage_PixelForPixel(t *testing.T) {
	rnd := rand.New(rand.NewPCG(1, 2))
	img := image.NewRGBA(image.Rect(0, 0, 61, 47))
	for y := range 47 {
		for x := range 61 {
			img.Set(x, y, color.NRGBA{uint8(rnd.IntN(256)), uint8(rnd.IntN(256)), uint8(rnd.IntN(256)), uint8(rnd.IntN(256))})
		}
	}
	eachScale(t, func(t *testing.T, scale float64, recorded bool) {
		for _, at := range []geometry.Point{{X: 5, Y: 7}, {X: 3.4, Y: 9.7}, {X: -11.2, Y: -3}} {
			got := paintAt(t, 100, 80, scale, recorded, func(c widget.Canvas) {
				d := c.(widget.ScaledImageDrawer)
				if d.DeviceScale() != float32(scale) {
					t.Fatalf("DeviceScale = %v, want %v", d.DeviceScale(), scale)
				}
				c.PushTransform(geometry.Pt(2, 1))
				d.DrawScaledImage(img, at, float32(scale))
				c.PopTransform()
			})
			want := image.NewRGBA(got.Rect)
			draw.Draw(want, want.Rect, image.White, image.Point{}, draw.Src)
			corner := image.Pt(int(snapTo(at.X+2, float32(scale))*scale+100.5)-100, int(snapTo(at.Y+1, float32(scale))*scale+100.5)-100)
			draw.Draw(want, img.Rect.Add(corner), img, image.Point{}, draw.Over)
			if d, p := diff(got, want); d > 2 {
				t.Errorf("at %v: a pixel is off by %d at %v", at, d, p)
			}
		}
	})
}

func TestDrawScaledImage_HiddenAndShared(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 40, 40))
	sc := scene.NewScene()
	c := NewSceneCanvas(sc, 100, 100)
	c.SetDeviceScale(2)
	c.DrawScaledImage(img, geometry.Pt(-25, 0), 2) // 20 points wide
	c.DrawScaledImage(nil, geometry.Pt(0, 0), 2)
	if len(sc.Images()) != 0 {
		t.Error("an image outside the canvas was recorded")
	}
	c.DrawScaledImage(img, geometry.Pt(-15, 0), 2)
	if len(sc.Images()) != 1 || &sc.Images()[0].Data[0] != &img.Pix[0] {
		t.Error("the scene must share the pixels of the image")
	}
	// Part of a larger image has rows that do not follow each other.
	sub := img.SubImage(image.Rect(10, 10, 20, 20))
	c.DrawScaledImage(sub, geometry.Pt(0, 0), 1)
	if got := len(sc.Images()[1].Data); got != 400 {
		t.Errorf("a part of an image has %d bytes, want 400", got)
	}
}

// drawLetters draws text as a widget with effects does, with the letters
// filled in one color.
func drawLetters(c widget.Canvas, bounds geometry.Rect, lines []TextLine, style widget.TextStyle) *textfx.Text {
	d := c.(widget.ScaledImageDrawer)
	scale := d.DeviceScale()
	l, at := NewLetterLayout(c, scale, bounds, lines, style)
	text := l.Text()
	all := image.Rectangle{}
	for _, l := range text.Letters {
		all = all.Union(l.Mask.Rect)
	}
	img := image.NewRGBA(image.Rectangle{Max: all.Size()})
	r, g, b, a := style.Color.RGBA8()
	for _, l := range text.Letters {
		draw.DrawMask(img, l.Mask.Rect.Sub(all.Min), image.NewUniform(color.NRGBA{r, g, b, a}), image.Point{}, l.Mask, l.Mask.Rect.Min, draw.Over)
	}
	at = at.Add(all.Min)
	offset := c.TransformOffset()
	d.DrawScaledImage(img, geometry.Pt(float32(at.X)/scale, float32(at.Y)/scale).Sub(offset), scale)
	return text
}

// compareLetters fails unless letters filled with a color look as the text.
func compareLetters(t *testing.T, scale float64, recorded bool, bounds geometry.Rect, lines []TextLine, style widget.TextStyle, fonts widget.TextFonts) {
	t.Helper()
	with := func(fn func(widget.Canvas)) *image.RGBA {
		return paintAt(t, 260, 150, scale, recorded, func(c widget.Canvas) {
			c.(widget.TextFontSetter).SetTextFonts(fonts)
			c.PushTransform(geometry.Pt(3, 2))
			fn(c)
			c.PopTransform()
		})
	}
	want := with(func(c widget.Canvas) {
		for _, l := range lines {
			c.(widget.StyledTextDrawer).DrawStyledText(l.Text, l.Bounds, style)
		}
	})
	got := with(func(c widget.Canvas) { drawLetters(c, bounds, lines, style) })
	if d, at := diff(got, want); d > 12 {
		t.Errorf("a pixel differs by %d at %v", d, at)
	}
	if left, right := inkColumns(want); left < 0 || right == 0 {
		t.Error("the text is empty, so there is nothing to compare")
	}
}

func TestLetters_StandWhereNormalTextDoes(t *testing.T) {
	for _, tt := range []struct {
		name   string
		lines  []string
		size   float32
		bold   bool
		italic bool
		align  widget.TextAlign
		bounds geometry.Rect
	}{
		{"small", []string{"Hello, AVATAR Te fi ffl"}, 13, false, false, widget.TextAlignLeft, geometry.NewRect(5, 4, 200, 30)},
		{"fractions", []string{"Hello, AVATAR"}, 17, true, false, widget.TextAlignRight, geometry.NewRect(5.3, 4.7, 180.2, 30.4)},
		{"center", []string{"Wavy quick", "foxes jump", "over"}, 24, true, false, widget.TextAlignCenter, geometry.NewRect(7, 3.5, 211, 90)},
		{"accents", []string{"ação é ñ ß"}, 31, false, false, widget.TextAlignLeft, geometry.NewRect(0, 0, 240, 50)},
		{"italic", []string{"Slanted fjord"}, 28, false, true, widget.TextAlignCenter, geometry.NewRect(1, 1, 240, 60)},
		{"large", []string{"Wg"}, 120, true, false, widget.TextAlignLeft, geometry.NewRect(3, 0, 250, 140)},
	} {
		t.Run(tt.name, func(t *testing.T) {
			eachScale(t, func(t *testing.T, scale float64, recorded bool) {
				style := widget.TextStyle{FontSize: tt.size, Bold: tt.bold, Italic: tt.italic, Align: tt.align, Color: widget.Hex(0x103070)}
				var lines []TextLine
				h := tt.bounds.Height() / float32(len(tt.lines))
				for i, s := range tt.lines {
					lines = append(lines, TextLine{s, geometry.NewRect(tt.bounds.Min.X, tt.bounds.Min.Y+float32(i)*h, tt.bounds.Width(), h)})
				}
				compareLetters(t, scale, recorded, tt.bounds, lines, style, widget.TextFonts{})
			})
		})
	}
}

func TestLetters_FallbackAndShaper(t *testing.T) {
	registerFallbacks(t)
	box := geometry.NewRect(4, 4, 250, 40)
	style := widget.TextStyle{FontSize: 20, Color: widget.ColorBlack, Align: widget.TextAlignCenter}
	eachScale(t, func(t *testing.T, scale float64, recorded bool) {
		compareLetters(t, scale, recorded, box, []TextLine{{"Save שלום あい", box}}, style, testFonts)
	})
	var calls []string
	installShaper(t, wideShaper{advance: 30, calls: &calls})
	eachScale(t, func(t *testing.T, scale float64, recorded bool) {
		compareLetters(t, scale, recorded, box, []TextLine{{"iWi", box}}, style, testFonts)
	})
}

func TestLetters_PlaceAndLine(t *testing.T) {
	eachScale(t, func(t *testing.T, scale float64, recorded bool) {
		var text *textfx.Text
		box := geometry.NewRect(10, 10, 200, 80)
		paintAt(t, 260, 150, scale, recorded, func(c widget.Canvas) {
			text = drawLetters(c, box, []TextLine{{"a b", geometry.NewRect(10, 10, 200, 40)}, {"c", geometry.NewRect(10, 50, 200, 40)}},
				widget.TextStyle{FontSize: 30, Color: widget.ColorBlack})
		})
		if len(text.Letters) != 3 || text.Letters[1].Line != 0 || text.Letters[2].Line != 1 {
			t.Fatalf("letters = %+v, want a and b on the first line and c on the second", text.Letters)
		}
		if text.Scale != float32(scale) || text.Size != box.Size() {
			t.Errorf("text has scale %v and size %v", text.Scale, text.Size)
		}
		for i, l := range text.Letters {
			// None of them goes below the baseline, and round ones pass it a little.
			if d := float64(l.Mask.Rect.Max.Y) - float64(l.Baseline.Y); d < -0.5 || d > 2*scale+1 {
				t.Errorf("letter %d ends %v below its baseline", i, d)
			}
			mid := float32(l.Mask.Rect.Min.X+l.Mask.Rect.Max.X) / 2
			if d := l.Baseline.X - mid; d < -3*float32(scale) || d > 3*float32(scale) {
				t.Errorf("letter %d stands at %v, but its ink around %v", i, l.Baseline.X, mid)
			}
		}
	})
}

// A glyph that gg's rasterizer finds too large is still a letter.
func TestLetters_Huge(t *testing.T) {
	for _, recorded := range []bool{false, true} {
		sc := NewSceneCanvas(scene.NewScene(), 100, 100)
		var c widget.Canvas = sc
		if !recorded {
			c = newTestCanvas(100, 100)
		}
		box := geometry.NewRect(0, 0, 2000, 900)
		l, _ := NewLetterLayout(c, 1, box, []TextLine{{"WM", box}}, widget.TextStyle{FontSize: 700})
		all := l.Text().Letters
		if len(all) != 2 || all[0].Mask.Rect.Dx() < 500 || all[1].Mask.Rect.Min.X < 500 {
			t.Errorf("recorded %v: got %d letters", recorded, len(all))
		}
	}
}

func TestLetterGroups(t *testing.T) {
	all := func(int) bool { return true }
	for _, tt := range []struct {
		s    string
		own  func(int) bool
		want []int
	}{
		{"", all, []int{}},
		{"ab c", all, []int{0, 1, 2, 3}},
		{"e\u0301a", all, []int{0, 0, 1}},
		{"office", func(i int) bool { return i != 2 && i != 3 }, []int{0, 1, 1, 1, 2, 3}},
		{"سلام يا", all, []int{0, 0, 0, 0, 1, 2, 2}},
		{"नमस्ते a", all, []int{0, 0, 0, 0, 0, 0, 1, 2}},
		{"👩‍🚀x", all, []int{0, 0, 0, 1}},
		{"שלו", all, []int{0, 1, 2}},
	} {
		got, count := letterGroups([]rune(tt.s), tt.own)
		if !slices.Equal(got, tt.want) {
			t.Errorf("letterGroups(%q) = %v, want %v", tt.s, got, tt.want)
		}
		if n := len(got); n > 0 && count != got[n-1]+1 || n == 0 && count != 0 {
			t.Errorf("letterGroups(%q) counts %d", tt.s, count)
		}
	}
}

func TestLetterLayout_Equal(t *testing.T) {
	c := NewSceneCanvas(scene.NewScene(), 100, 100)
	layout := func(scale float32, at geometry.Point, text string, style widget.TextStyle) LetterLayout {
		box := geometry.NewRect(at.X, at.Y, 80, 30)
		l, _ := NewLetterLayout(c, scale, box, []TextLine{{text, box}}, style)
		return l
	}
	style := widget.TextStyle{FontSize: 20, Color: widget.ColorBlack}
	base := layout(1.5, geometry.Pt(2, 2), "a", style)
	red := style
	red.Color = widget.ColorRed
	bold := style
	bold.Bold = true
	for name, tt := range map[string]struct {
		l    LetterLayout
		want bool
	}{
		"same":                      {layout(1.5, geometry.Pt(2, 2), "a", style), true},
		"moved by whole pixels":     {layout(1.5, geometry.Pt(4, 8), "a", style), true},
		"other color":               {layout(1.5, geometry.Pt(2, 2), "a", red), true},
		"moved by half a pixel":     {layout(1.5, geometry.Pt(3, 2), "a", style), false},
		"other scale":               {layout(2, geometry.Pt(2, 2), "a", style), false},
		"other text":                {layout(1.5, geometry.Pt(2, 2), "b", style), false},
		"other style":               {layout(1.5, geometry.Pt(2, 2), "a", bold), false},
		"less than a point further": {layout(1.5, geometry.Pt(2.3, 2), "a", style), true},
	} {
		if got := base.Equal(tt.l); got != tt.want {
			t.Errorf("%s: Equal = %v, want %v", name, got, tt.want)
		}
	}
}

func BenchmarkLetters(b *testing.B) {
	dc := gg.NewContext(800, 200)
	for _, recorded := range []bool{false, true} {
		var c widget.Canvas = NewCanvas(dc, 800, 200)
		if recorded {
			c = NewSceneCanvas(scene.NewScene(), 800, 200)
		}
		b.Run(fmt.Sprintf("scene=%v", recorded), func(b *testing.B) {
			box := geometry.NewRect(0, 0, 800, 120)
			l, _ := NewLetterLayout(c, 1, box, []TextLine{{"GAME OVER", box}}, widget.TextStyle{FontSize: 96, Bold: true})
			for b.Loop() {
				l.Text()
			}
		})
	}
}

// Fine letters are the same as normal ones: four of their pixels make one.
func TestLetters_Fine(t *testing.T) {
	registerFallbacks(t)
	// middle returns the middle of the ink in pixels of the display, and how much it is.
	middle := func(m *image.Alpha, fine float64) (x, y, ink float64) {
		for i := range m.Rect.Dy() {
			for j := range m.Rect.Dx() {
				a := float64(m.Pix[i*m.Stride+j])
				x, y, ink = x+a*(float64(m.Rect.Min.X+j)+.5), y+a*(float64(m.Rect.Min.Y+i)+.5), ink+a
			}
		}
		return x / ink / fine, y / ink / fine, ink / fine / fine
	}
	eachScale(t, func(t *testing.T, scale float64, recorded bool) {
		for _, size := range []float32{12, 17, 48, 300} {
			for _, at := range []geometry.Point{{X: 3, Y: 2}, {X: 3.6, Y: 2.8}} {
				var normal, fine []textfx.Letter
				paintAt(t, 100, 100, scale, recorded, func(c widget.Canvas) {
					box := geometry.NewRect(at.X, at.Y, 700, 400)
					l, _ := NewLetterLayout(c, float32(scale), box, []TextLine{{"Áe\u0301 fi", box}}, widget.TextStyle{FontSize: size, Align: widget.TextAlignCenter})
					normal = l.Text().Letters
					l.antialias = textfx.High
					fine = l.Text().Letters
				})
				if len(fine) != len(normal) || len(fine) == 0 {
					t.Fatalf("size %v: %d letters instead of %d", size, len(fine), len(normal))
				}
				for i, n := range normal {
					f := fine[i]
					if d := f.Baseline.Sub(n.Baseline.Scale(2)); d.X*d.X+d.Y*d.Y > .01 || f.Line != n.Line {
						t.Errorf("size %v: letter %d stands at %v, want twice %v", size, i, f.Baseline, n.Baseline)
					}
					x, y, ink := middle(n.Mask, 1)
					fx, fy, fink := middle(f.Mask, 2)
					// The smooth edges of gg's rasterizer are not exact.
					if math.Abs(fx-x) > .15 || math.Abs(fy-y) > .15 || math.Abs(fink/ink-1) > .06 {
						t.Errorf("size %v at %v: the middle of letter %d is off by %.3f, %.3f, and it has %.3f of the ink", size, at, i, fx-x, fy-y, fink/ink)
					}
				}
			}
		}
	})
}
