package glass

import (
	"encoding/json"
	"image"
	"image/color"
	"math"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
)

func filled(w, h int, at func(x, y int) color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, at(x, y))
		}
	}
	return img
}

func plain(c color.RGBA) func(x, y int) color.RGBA { return func(int, int) color.RGBA { return c } }

func pane(m Material) Pane {
	return Pane{Material: m, Bounds: geometry.NewRect(40, 30, 120, 100), Radius: 24, Scale: 1, Opacity: 1}
}

func lum(c color.RGBA) float64 {
	return float64(luminance([3]float32{toLinear[c.R], toLinear[c.G], toLinear[c.B]}))
}

// A text can be read on every glass, whatever is behind it.
func TestReadable(t *testing.T) {
	for name, m := range Presets() {
		for _, c := range []color.RGBA{{255, 255, 255, 255}, {0, 0, 0, 255}, {255, 240, 0, 255}, {0, 0, 255, 255}, {0, 255, 0, 255}} {
			img := filled(200, 160, plain(c))
			Draw(img, pane(m))
			l := lum(img.RGBAAt(100, 80))
			contrast := 1.05 / (l + .05) // of white
			if name == "light" {
				contrast = (l + .05) / (lum(color.RGBA{16, 20, 28, 255}) + .05)
			}
			if contrast < 4.1 {
				t.Errorf("a text on %s over %v has a contrast of %.1f", name, c, contrast)
			}
		}
	}
}

// The edge bends what is behind it, in another place for each color, and the
// middle does not.
func TestRefraction(t *testing.T) {
	stripes := func(x, _ int) color.RGBA {
		v := uint8(128 + 100*math.Sin(float64(x)/4))
		return color.RGBA{v, v, v, 255}
	}
	m := Material{Depth: 20, Thickness: 30, Refraction: 1, Saturation: 1, Lightest: 1}
	before, img := filled(200, 160, stripes), filled(200, 160, stripes)
	Draw(img, pane(m))
	if a, b := before.RGBAAt(100, 80), img.RGBAAt(100, 80); max(a.R, b.R)-min(a.R, b.R) > 1 {
		t.Errorf("the middle is %v, want %v", b, a)
	}
	if a, b := before.RGBAAt(45, 80), img.RGBAAt(45, 80); max(a.R, b.R)-min(a.R, b.R) < 10 {
		t.Errorf("the edge is %v, as without glass", b)
	}
	if c := img.RGBAAt(45, 80); c.R != c.G || c.G != c.B {
		t.Errorf("without dispersion, the edge is %v", c)
	}
	m.Dispersion = 1
	img = filled(200, 160, stripes)
	Draw(img, pane(m))
	if c := img.RGBAAt(45, 80); c.R == c.B {
		t.Errorf("with dispersion, the edge is %v", c)
	}
	m.Refraction, m.Dispersion = 0, 0
	img = filled(200, 160, stripes)
	Draw(img, pane(m))
	if a, b := before.RGBAAt(45, 80), img.RGBAAt(45, 80); max(a.R, b.R)-min(a.R, b.R) > 1 {
		t.Errorf("without refraction, the edge is %v, want %v", b, a)
	}
}

func TestBlurAndRim(t *testing.T) {
	half := func(x, _ int) color.RGBA {
		if x < 100 {
			return color.RGBA{A: 255}
		}
		return color.RGBA{200, 200, 200, 255}
	}
	img := filled(200, 160, half)
	Draw(img, pane(Material{Blur: 8, Saturation: 1, Lightest: 1, Shine: 1, Light: 270}))
	if l, r := img.RGBAAt(96, 80).R, img.RGBAAt(104, 80).R; l < 30 || r > 185 || l >= r {
		t.Errorf("the edge behind is %d to %d", l, r)
	}
	if c := img.RGBAAt(40, 80).R; c < 200 {
		t.Errorf("the rim toward the light is %d", c)
	}
	if c := img.RGBAAt(100, 30).R; c > 200 {
		t.Errorf("the rim beside the light is %d", c)
	}
}

// Nothing changes outside: not beyond the shadow, the corners or the clip.
func TestBounds(t *testing.T) {
	c := color.RGBA{90, 120, 150, 255}
	m := Regular()
	m.Shadow = 0
	p := pane(m)
	p.Clip = geometry.NewRect(60, 50, 40, 40)
	for _, v := range []struct {
		name    string
		p       Pane
		in, out image.Point
	}{
		{"corner", pane(m), image.Pt(100, 80), image.Pt(42, 32)},
		{"clip", p, image.Pt(80, 70), image.Pt(120, 80)},
		{"beside", pane(Regular()), image.Pt(38, 80), image.Pt(5, 5)},
		{"partly", Pane{Material: Regular(), Bounds: geometry.NewRect(-50, -50, 100, 100), Radius: 10, Scale: 1, Opacity: 1}, image.Pt(0, 0), image.Pt(150, 150)},
	} {
		img := filled(200, 160, plain(c))
		Draw(img, v.p)
		if img.RGBAAt(v.in.X, v.in.Y) == c || img.RGBAAt(v.out.X, v.out.Y) != c {
			t.Errorf("%s: inside is %v, and outside %v", v.name, img.RGBAAt(v.in.X, v.in.Y), img.RGBAAt(v.out.X, v.out.Y))
		}
	}
	far, none, empty := pane(m), pane(m), pane(m)
	far.Bounds, none.Opacity, empty.Bounds = geometry.NewRect(900, 900, 50, 50), 0, geometry.Rect{}
	img := filled(200, 160, plain(c))
	Draw(img, far, none, empty)
	DrawPlain(img, none)
	for i := 0; i < len(img.Pix); i += 4 {
		if img.Pix[i] != c.R {
			t.Fatal("a pane that nobody sees draws something")
		}
	}
}

func TestDrawPlain(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 200, 160))
	p := pane(Regular())
	p.Plate = Color{100, 50, 0, 204}
	DrawPlain(img, p)
	if c := img.RGBAAt(100, 80); c != (color.RGBA{80, 40, 0, 204}) {
		t.Errorf("the plate is %v", c)
	}
	if c := img.RGBAAt(100, 136); c.R != 0 || c.A == 0 || c.A > 90 {
		t.Errorf("the shadow is %v", c)
	}
	if c := img.RGBAAt(5, 5); c.A != 0 {
		t.Errorf("far away it is %v", c)
	}
}

func TestColor(t *testing.T) {
	for _, s := range []string{"#102030", "#10203040"} {
		var c Color
		if err := c.UnmarshalText([]byte(s)); err != nil {
			t.Error(err)
		}
		if b, _ := c.MarshalText(); string(b) != s {
			t.Errorf("%s becomes %s", s, b)
		}
	}
	for _, s := range []string{"", "102030", "#1020", "#xx2030"} {
		if new(Color).UnmarshalText([]byte(s)) == nil {
			t.Errorf("%q is a color", s)
		}
	}
	if c := RGBA(1, .5, 0, 2); c != (Color{255, 128, 0, 255}) {
		t.Error(c)
	}
}

func TestMaterial(t *testing.T) {
	for _, name := range Names() {
		m, back := Presets()[name], Material{}
		if err := m.Validate(); err != nil {
			t.Errorf("%s: %v", name, err)
		}
		b, err := json.Marshal(m)
		if err == nil {
			err = json.Unmarshal(b, &back)
		}
		if err != nil || back != m {
			t.Errorf("%s becomes %+v, %v", b, back, err)
		}
	}
	m := Regular()
	m.Blur, m.Light, m.Darkest, m.Shine = float32(math.NaN()), 900, .9, -1
	err := m.Validate()
	for _, want := range []string{"blur", "light", "darkest", "shine"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v does not mention %s", err, want)
		}
	}
}

func TestAdjust(t *testing.T) {
	if m := Prism(); AsDesigned().Apply(m) != m || AsDesigned().Validate() != nil {
		t.Error("AsDesigned changes the glass")
	}
	m := Adjust{Refraction: 2, Dispersion: 2}.Apply(Prism())
	if m.Blur != 0 || m.Refraction != 2 || m.Dispersion != 1 || m.Tint.A != 0 || m.Validate() != nil {
		t.Errorf("the glass is %+v", m)
	}
	if (Adjust{Blur: 3}).Validate() == nil || (Adjust{Tint: float32(math.NaN())}).Validate() == nil {
		t.Error("a bad number is valid")
	}
}

func TestUniforms(t *testing.T) {
	p := pane(Regular())
	p.Scale = 2
	u := p.Uniforms(800, 600, false)
	if u[0] != 100 || u[1] != 80 || u[2] != 60 || u[3] != 50 || u[10] != 800 || u[15] != 2*p.Material.Blur || u[35] != -1 {
		t.Errorf("the numbers are %v", u)
	}
	if b := Bytes(u); len(b) != UniformSize || b[3] != 0x42 || b[2] != 0xc8 {
		t.Errorf("the bytes are %v", b[:4])
	}
	p.Clip, p.Opacity = geometry.NewRect(-10, 20, 100, 2000), 0
	u = p.Uniforms(800, 600, true)
	if u[8] != 0 || u[9] != 20 || u[10] != 90 || u[11] != 600 || u[14] != 0 || u[35] != 0 {
		t.Errorf("the numbers of a plain one are %v", u)
	}
}

func BenchmarkDraw(b *testing.B) {
	frame := filled(1920, 1080, func(x, y int) color.RGBA { return color.RGBA{uint8(x), uint8(y), 90, 255} })
	for _, name := range Names() {
		b.Run(name, func(b *testing.B) {
			p := Pane{Material: Presets()[name], Bounds: geometry.NewRect(500, 250, 720, 540), Radius: 40, Scale: 1.5, Opacity: 1}
			for b.Loop() {
				Draw(frame, p)
			}
		})
	}
}
