package render

import (
	"github.com/go-gl/mathgl/mgl32"
	"math"
	"os"
	"testing"
)

func TestSpectralCovariance(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	const w, h = 128, 12
	s := brightPrism(t, w, h)
	c := ReferenceSettings{Samples: 1024, Bounces: 3, Seed: 97, Spectral: true, ResetHistory: true}
	dense := captureCaustics(t, s, c)
	for _, passes := range []int{1, 4} {
		c.DenoisePasses = passes
		c.Samples = 128 / passes
		c.Seed = 101
		c.DenoiseSpectral = false
		plain := captureCaustics(t, s, c)
		c.DenoiseSpectral = true
		guided := captureCaustics(t, s, c)
		var energy, center, squares [3][3]float64
		var hue, err [3]float64
		for i, q := range dense.Pixels {
			if plain.Pixels[i] != guided.Pixels[i] {
				t.Fatal("raw changed", i)
			}
			ref := q.Beauty()
			for j, v := range [3]mgl32.Vec3{plain.Denoised[i], guided.Denoised[i], ref} {
				if ref.Len() > .05 {
					if v.Len() > .001 {
						hue[j] += float64(ref.Len()) * float64(ref.Normalize().Sub(v.Normalize()).Len())
					} else {
						hue[j] += float64(ref.Len())
					}
				}
				err[j] += float64(v.Sub(ref).LenSqr())
				x := float64(i % w)
				for k, y := range v {
					energy[j][k] += float64(y)
					center[j][k] += float64(y) * x
					squares[j][k] += float64(y) * x * x
				}
			}
		}
		var widths [3][3]float64
		for j, rgb := range energy {
			for k, q := range rgb {
				widths[j][k] = math.Sqrt(squares[j][k]/q - math.Pow(center[j][k]/q, 2))
			}
		}
		t.Logf("%d passes hue distance %v, squared error %v, widths %v", passes, hue, err, widths)
		if !(hue[1] < hue[0]*1.05 && err[1] < err[0]*1.12) {
			t.Error("chromatic degradation")
		}
		for k, d := range widths[1] {
			if !(math.Abs(d-widths[2][k]) < .65) {
				t.Error("broadening", k)
			}
		}
	}
}

func TestSpectralPins(t *testing.T) {
	const w, h = 17, 9
	var plain, guided ReferencePreview
	guided.covariance = make([]colorCovariance, w*h)
	for j := range 4 {
		f := &ReferenceFrame{Width: w, Height: h, Pixels: make([]ReferencePixel, w*h)}
		for i := range f.Pixels {
			v := mgl32.Vec3{.12, .12, .12}
			// Adjacent pin lights have high energy variance along their own
			// RGB direction. An isolated single-sample outlier lacks that support.
			if i == w*4+8 {
				v = mgl32.Vec3{1, .04, .02}
			}
			if i == w*4+9 {
				v = mgl32.Vec3{.01, .1, 1}
			}
			if (j+i)%2 == 0 {
				v = v.Mul(.1)
			} else {
				v = v.Mul(1.9)
			}
			if i == w*4+3 && j == 0 {
				v[1] += 2
			}
			f.Pixels[i].Indirect = v
		}
		if err := plain.Add(f); err != nil {
			t.Fatal(err)
		}
		if err := guided.Add(f); err != nil {
			t.Fatal(err)
		}
	}
	raw := plain.Beauty(false)
	before, after := plain.Beauty(true), guided.Beauty(true)
	var d [2]float32
	for j, c := range [][]mgl32.Vec3{before, after} {
		for _, i := range []int{w*4 + 8, w*4 + 9} {
			d[j] += raw[i].Normalize().Sub(c[i].Normalize()).Len()
		}
	}
	t.Logf("pin hue error %v, isolated green %.4f to %.4f", d, raw[w*4+3][1], after[w*4+3][1])
	if !(d[1] < d[0] && after[w*4+3][1] < .35) {
		t.Fatal("pin lights or isolated noise")
	}
}
