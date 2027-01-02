package style_test

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/style"
)

func TestResolve(t *testing.T) {
	base := style.Style{Radius: 4, Padding: image.Pt(8, 5), Shadow: style.Shadow{Blur: 4, Offset: image.Pt(0, -2)}}
	zero, rounded, flat := 0.0, 8.0, style.Shadow{}
	rules := []style.Rule{{When: style.Hovered, Radius: &rounded}, {When: style.Hovered | style.Focused, Radius: &zero, Shadow: &flat, Padding: &image.Point{}}}
	if base.Resolve(style.Focused, rules...) != base || base.Resolve(style.Disabled|style.Hovered, rules...) != base {
		t.Fatal("rule matched unrelated state")
	}
	if base.Resolve(style.Hovered, rules...).Radius != 8 || base.Resolve(style.Focused|style.Hovered, rules...) != (style.Style{}) {
		t.Fatal("cascade or explicit zero failed")
	}
	got := base.Scale(1.5)
	if got.Radius != 6 || got.Padding != image.Pt(12, 8) || got.Shadow.Offset.Y != -3 || base.Radius != 4 {
		t.Fatalf("scaled=%+v original=%+v", got, base)
	}
	if s := (style.Style{Border: style.Stroke{Width: 1}}); s.Scale(.3).Border.Width != 1 || (style.Style{}).Scale(.3).Border.Width != 0 {
		t.Fatal("a hairline must survive scaling, and no border must stay none")
	}
	for _, scale := range []float64{math.NaN(), math.Inf(1), -1, 0} {
		if base.Scale(scale) != (style.Style{}) {
			t.Fatal("invalid scale accepted")
		}
	}
}

func TestCoverage(t *testing.T) {
	dst := image.NewRGBA(image.Rect(0, 0, 30, 30))
	box := image.Rect(5, 5, 25, 25)
	s := style.Style{Radius: 5, Border: style.Stroke{Width: 2, Color: style.RGB(0x00ff00)}, Fill: style.Brush{Top: style.RGB(0xff0000), Bottom: style.RGB(0x0000ff)}}
	if err := style.Draw(dst, box, dst.Rect, s, nil); err != nil {
		t.Fatal(err)
	}
	if dst.RGBAAt(5, 5).A != 0 || dst.RGBAAt(15, 5).G != 255 || dst.RGBAAt(15, 8).R <= dst.RGBAAt(15, 8).B || dst.RGBAAt(15, 21).R >= dst.RGBAAt(15, 21).B {
		t.Fatal("corner, stroke or gradient")
	}
	for y := 7; y <= 22; y++ {
		for x := 7; x <= 22; x++ {
			if dst.RGBAAt(x, y).A != 255 {
				t.Fatalf("seam at %d,%d", x, y)
			}
		}
	}
	s.Shadow = style.Shadow{Color: color.NRGBA{A: 160}, Offset: image.Pt(0, 2), Blur: 2}
	if err := style.Draw(dst, box, image.Rect(0, 0, 30, 28), s, nil); err != nil {
		t.Fatal(err)
	}
	if dst.RGBAAt(15, 26).A <= dst.RGBAAt(15, 27).A || dst.RGBAAt(15, 27).A == 0 || dst.RGBAAt(15, 28).A != 0 {
		t.Fatal("shadow falloff or clipping")
	}
}

func fill(c uint32, a uint8) style.Brush {
	n := style.RGB(c)
	n.A = a
	return style.Solid(n)
}

func render(t *testing.T, size image.Point, box image.Rectangle, s style.Style) *image.RGBA {
	t.Helper()
	dst := image.NewRGBA(image.Rectangle{Max: size})
	if err := style.Draw(dst, box, dst.Rect, s, nil); err != nil {
		t.Fatal(err)
	}
	return dst
}

// The shadow of a long straight edge is the Gaussian integral: half
// strength on the edge, 16% one standard deviation out and 2% two out.
func TestShadowIsGaussian(t *testing.T) {
	s := style.Style{Shadow: style.Shadow{Color: color.NRGBA{A: 255}, Blur: 20}} // sigma 10
	dst := render(t, image.Pt(400, 400), image.Rect(100, 100, 300, 300), s)
	for _, d := range []int{0, 5, 10, 20, 28} {
		want := 255 * math.Erfc((float64(d)+.5)/10/math.Sqrt2) / 2
		if got := float64(dst.RGBAAt(200, 300+d).A); math.Abs(got-want) > 2 {
			t.Errorf("%d px outside: alpha %v, want %.1f", d, got, want)
		}
	}
	if dst.RGBAAt(200, 299).A != 0 {
		t.Error("the shadow shows inside the box")
	}
	// The cached tile stands for boxes of every length, on all four sides.
	for _, box := range []image.Rectangle{image.Rect(100, 100, 300, 300), image.Rect(80, 90, 321, 240), image.Rect(100, 100, 112, 106)} {
		dst := render(t, image.Pt(400, 400), box, s)
		for i := range 60 {
			a, b := dst.RGBAAt(box.Min.X-30+i, box.Min.Y-5), dst.RGBAAt(box.Max.X+29-i, box.Max.Y+4)
			if d := int(a.A) - int(b.A); d < -1 || d > 1 {
				t.Fatalf("%v: shadow not symmetric at %d: %d and %d", box, i, a.A, b.A)
			}
		}
	}
}

func TestShadowLayers(t *testing.T) {
	box := image.Rect(20, 20, 60, 60)
	s := style.Style{Fill: fill(0x808080, 255), Inset: style.Shadow{Color: color.NRGBA{A: 200}, Offset: image.Pt(0, 2), Blur: 4}}
	dst := render(t, image.Pt(80, 80), box, s)
	if top, mid, low := dst.RGBAAt(40, 20).R, dst.RGBAAt(40, 40).R, dst.RGBAAt(40, 59).R; top >= low || low > mid || mid != 128 {
		t.Errorf("inset shadow: top %d, middle %d, bottom %d", top, mid, low)
	}
	// Spread grows the silhouette and the ambient layer adds to it.
	s = style.Style{Shadow: style.Shadow{Color: color.NRGBA{A: 100}, Spread: 3}, Ambient: style.Shadow{Color: color.NRGBA{A: 100}, Spread: 1}}
	dst = render(t, image.Pt(80, 80), box, s)
	if one, two, none := dst.RGBAAt(40, 60).A, dst.RGBAAt(40, 62).A, dst.RGBAAt(40, 63).A; one <= two || two != 100 || none != 0 {
		t.Errorf("layers: %d, %d, %d", one, two, none)
	}
}

// A translucent rim lies on the fill instead of cutting a hole in it, and
// its colour runs from the top edge to the bottom.
func TestRim(t *testing.T) {
	box := image.Rect(0, 0, 40, 40)
	s := style.Style{Fill: fill(0x202020, 255), Border: style.Stroke{Color: color.NRGBA{255, 255, 255, 100}, Low: color.NRGBA{255, 255, 255, 10}, Width: 1.5}}
	dst := render(t, box.Max, box, s)
	top, half, in, low := dst.RGBAAt(20, 0), dst.RGBAAt(20, 1), dst.RGBAAt(20, 2), dst.RGBAAt(20, 39)
	if top.A != 255 || in.R != 0x20 || top.R <= half.R || half.R <= in.R || low.R <= in.R || low.R >= top.R {
		t.Errorf("rim: top %v, half covered %v, inside %v, bottom %v", top, half, in, low)
	}
}

// Dithering breaks up the steps of a slow gradient without shifting it.
func TestGradientHasNoBands(t *testing.T) {
	box := image.Rect(0, 0, 64, 256)
	s := style.Style{Fill: style.Brush{Top: style.RGB(0x202020), Bottom: style.RGB(0x242424)}}
	dst := render(t, box.Max, box, s)
	mixed := 0
	for y := range 256 {
		sum, levels := 0, map[uint8]bool{}
		for x := range 64 {
			v := dst.RGBAAt(x, y).R
			sum += int(v)
			levels[v] = true
		}
		if len(levels) > 1 {
			mixed++
		}
		if want := 32 + 4*(float64(y)+.5)/256; math.Abs(float64(sum)/64-want) > .5 {
			t.Fatalf("row %d averages %.2f, want %.2f", y, float64(sum)/64, want)
		}
	}
	if mixed < 150 { // none without dithering
		t.Errorf("only %d of 256 rows are dithered", mixed)
	}
}

func TestMaterialSampling(t *testing.T) {
	// Non-zero image origins and clipped, non-zero destination bounds.
	src := image.NewNRGBA(image.Rect(5, 5, 7, 6))
	src.SetNRGBA(5, 5, style.RGB(0xff0000))
	src.SetNRGBA(6, 5, style.RGB(0x008000))
	b := image.Rect(10, 20, 18, 22)
	dst := image.NewRGBA(b)
	s := style.Style{Fill: style.Solid(style.RGB(0xffffff))}
	s.Fill.Material = "stripe"
	for _, bad := range []style.Materials{nil, {"stripe": {}}, {"stripe": {Texture: image.NewRGBA(image.Rectangle{})}}} {
		if style.Draw(dst, b, b, s, bad) == nil || dst.RGBAAt(14, 20).A != 0 {
			t.Fatal("invalid resource painted")
		}
	}
	calls := 0
	mat := style.Material{Texture: src, Shade: func(sample style.Sample) color.NRGBA {
		calls++
		if sample.U <= .5 || sample.V <= 0 || sample.V >= 1 {
			t.Fatal("cropping rescaled texture")
		}
		c := sample.Color
		c.A = 128
		return c
	}}
	if err := style.Draw(dst, b, image.Rect(14, 20, 18, 22), s, style.Materials{"stripe": mat}); err != nil {
		t.Fatal(err)
	}
	if calls != 8 || dst.RGBAAt(14, 20) != (color.RGBA{G: 64, A: 128}) || dst.RGBAAt(13, 20).A != 0 {
		t.Fatal("wrong material, alpha or clip")
	}
}

func TestCompositing(t *testing.T) {
	b := image.Rect(0, 0, 12, 8)
	dst := image.NewRGBA(b)
	if style.Draw(nil, b, b, style.Style{}, nil) == nil {
		t.Fatal("nil target")
	}
	if err := style.Draw(dst, b, b, style.Style{Fill: style.Solid(style.RGB(0xffffff))}, nil); err != nil {
		t.Fatal(err)
	}
	if err := style.Draw(dst, b, b, style.Style{Radius: 1, Fill: style.Solid(color.NRGBA{A: 128})}, nil); err != nil {
		t.Fatal(err)
	}
	if dst.RGBAAt(4, 4) != (color.RGBA{127, 127, 127, 255}) {
		t.Fatal("incorrect source over")
	}
}

func BenchmarkPanel(b *testing.B) {
	dst := image.NewRGBA(image.Rect(0, 0, 960, 540))
	s := style.Style{Fill: style.Brush{Top: color.NRGBA{35, 39, 43, 222}, Bottom: color.NRGBA{22, 24, 27, 228}}, Radius: 14,
		Border: style.Stroke{Color: color.NRGBA{255, 255, 255, 44}, Low: color.NRGBA{255, 255, 255, 12}, Width: 1},
		Shadow: style.Shadow{Color: color.NRGBA{A: 120}, Offset: image.Pt(0, 10), Blur: 32}}
	for b.Loop() {
		if err := style.Draw(dst, dst.Rect.Inset(40), dst.Rect, s, nil); err != nil {
			b.Fatal(err)
		}
	}
}

func TestTextFont(t *testing.T) {
	for _, tc := range []struct {
		text style.Text
		want int
	}{
		{style.Text{}, 400}, {style.Text{Bold: true}, 700}, {style.Text{Weight: 300, Bold: true}, 300}, {style.Text{Weight: 5000}, 1000},
	} {
		if got := tc.text.FontWeight(); got != tc.want {
			t.Errorf("%+v: weight %d, want %d", tc.text, got, tc.want)
		}
	}
	// Scaling changes the size and keeps the face and the paragraph.
	game := style.Text{Size: 10, Family: "Harbour", Weight: 600, Italic: true, Wrap: true, MaxLines: 2, Ellipsis: true}
	want := game
	want.Size = 20
	if got := (style.Style{Text: game}).Scale(2).Text; got != want {
		t.Errorf("scaled text %+v, want %+v", got, want)
	}
	if got := (style.Style{}).Resolve(style.Hovered, style.Rule{When: style.Hovered, Text: &game}).Text; got != game {
		t.Errorf("rule text %+v, want %+v", got, game)
	}
}
