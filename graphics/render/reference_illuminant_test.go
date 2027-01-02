package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

// Integrate the engine's observer bands at 256 midpoint samples each.
// Derive the primary transform from the hats, independently of the GPU.
func observerRGB(f func(nm float64) float64) mgl64.Vec3 {
	cmf := [16]mgl64.Vec3{
		{0.01431000, 0.00039600, 0.06785000},
		{0.13438000, 0.00400000, 0.64560000},
		{0.34828000, 0.02300000, 1.74706000},
		{0.29080000, 0.06000000, 1.66920000},
		{0.09564000, 0.13902000, 0.81295000},
		{0.00490000, 0.32300000, 0.27200000},
		{0.06327000, 0.71000000, 0.07825000},
		{0.29040000, 0.95400000, 0.02030000},
		{0.59450000, 0.99500000, 0.00390000},
		{0.91630000, 0.87000000, 0.00165000},
		{1.06220000, 0.63100000, 0.00080000},
		{0.85445000, 0.38100000, 0.00019000},
		{0.44790000, 0.17500000, 0.00002000},
		{0.16490000, 0.06100000, 0.00000000},
		{0.04677000, 0.01700000, 0.00000000},
		{0.01135900, 0.00410200, 0.00000000},
	}
	var xyz mgl64.Vec3
	var matrix mgl64.Mat3
	for i, response := range cmf {
		at := float64(400 + 20*i)
		r, b := min(1, max(0, (at-540)/80)), min(1, max(0, (540-at)/80))
		for j, v := range []float64{r, 1 - r - b, b} {
			for k := range 3 {
				matrix[3*j+k] += response[k] * v
			}
		}
		lo, hi := max(400, at-10), min(700, at+10)
		sum := 0.
		for j := range 256 {
			sum += f(lo + (hi-lo)*(float64(j)+.5)/256)
		}
		xyz = xyz.Add(response.Mul(sum / 256))
	}
	return matrix.Inv().Mul3x1(xyz)
}
func curveAt(s gfx.Spectrum, nm float64) float64 {
	x := (nm - 400) / 20
	i := min(14, int(x))
	return float64(s[i]) + (x-float64(i))*float64(s[i+1]-s[i])
}
func observeCurves(curves ...gfx.Spectrum) mgl64.Vec3 {
	return observerRGB(func(nm float64) float64 {
		f := 1.
		for _, s := range curves {
			f *= curveAt(s, nm)
		}
		return f
	})
}

func TestLampSpectra(t *testing.T) {
	s := lensStage(t, 20, 14)
	p := s.p
	// Build a spectral difference in the observer null space using
	// four tent functions. Both the two lights and the two reflectors
	// match on a neutral target. Only their product distinguishes them.
	var a mgl64.Mat3
	indices := [...]int{3, 6, 10, 8}
	var difference gfx.Spectrum
	difference[indices[3]] = 1
	for j, i := range indices[:3] {
		var spike gfx.Spectrum
		spike[i] = 1
		v := observeCurves(spike)
		copy(a[3*j:], v[:])
	}
	weights := a.Inv().Mul3x1(observeCurves(difference)).Mul(-1)
	peak := 1.
	for i, x := range weights {
		difference[indices[i]] = float32(x)
		peak = max(peak, math.Abs(x))
	}
	var lamps, mats [2]gfx.Spectrum
	for i, x := range difference {
		lamps[0][i] = 1
		lamps[1][i] = 1 + .92*x/float32(peak)
		mats[0][i] = .5
		mats[1][i] = .5 * lamps[1][i]
	}
	white := mgl32.Vec4{1, 1, 1, 1}
	p.Sun.Color = white.Vec3().Mul(math.Pi)
	p.Sun.Angle = -1
	c := ReferenceSettings{Spectral: true, Samples: 256, Centred: true, Seed: 117, Bounces: 1}
	trace := func() mgl64.Vec3 {
		f, err := s.r.TraceReference(t.Context(), p, c)
		if err != nil {
			t.Fatal(err)
		}
		var avg mgl64.Vec3
		for _, v := range f.Pixels {
			for j, q := range v.Direct {
				avg[j] += float64(q) / float64(len(f.Pixels))
			}
		}
		return avg
	}
	p.LightSpectra = []gfx.Spectrum{lamps[0], lamps[1], {}}
	for i := range lamps {
		p.Sun.Spectrum = uint32(i + 1)
		var result [2]mgl64.Vec3
		for j := range mats {
			p.Instances[0].Material = s.surface(gfx.MaterialParams{BaseColor: white, Roughness: 1, Optics: gfx.MaterialOptics{ReflectanceSpectrum: &mats[j]}})
			result[j] = trace()
			want := observeCurves(lamps[i], mats[j])
			t.Logf("lamp %d, swatch %d got %.5f want %.5f", i, j, result[j], want)
			if result[j].Sub(want).Len() > .008 {
				t.Fatal("integrated radiance")
			}
		}
		delta := result[1].Sub(result[0]).Len()
		if i == 0 && delta > .006 || i == 1 && delta < .04 {
			t.Fatal("metamers", delta)
		}
	}
	p.Sun.Color = mgl32.Vec3{}
	aLamp := gfx.Light{Color: white.Vec3(), Range: 20, Position: mgl32.Vec3{0, 0, -1}, Intensity: 3, Spectrum: 1}
	other := aLamp
	other.Intensity = 20
	other.Shadows = true
	other.Spectrum = 3
	p.Lights = []gfx.Light{aLamp}
	one := trace()
	p.Lights = []gfx.Light{aLamp, other}
	two := trace()
	p.Lights = []gfx.Light{other, aLamp}
	swapped := trace()
	if one.Len() <= .1 || one.Sub(two).Len() > .002 || one.Sub(swapped).Len() > .002 {
		t.Fatal("lamp mapping", one, two, swapped)
	}
	p.Lights[0].Spectrum = 4
	if _, err := s.r.TraceReference(t.Context(), p, c); err == nil {
		t.Fatal("invalid index")
	}
	p.Lights[0].Spectrum = 3
	p.LightSpectra[2][0] = -1
	if _, err := s.r.TraceReference(t.Context(), p, c); err == nil {
		t.Fatal("negative light spectrum")
	}
	p.LightSpectra[2][0] = 0
	p.Lights = nil
	p.Instances[0].Transform = mgl32.Translate3D(0, 0, 3)
	p.Environment.Sky = weather.Sky{Zenith: white.Vec3(), Horizon: white.Vec3(), Ground: white.Vec3()}
	sky := func(curve uint32) mgl32.Vec3 {
		p.Environment.SkySpectrum = curve
		f, err := s.r.TraceReference(t.Context(), p, c)
		if err != nil {
			t.Fatal(err)
		}
		return f.Pixels[112].Indirect
	}
	full, zero := sky(1), sky(3)
	if full.Len() < .1 || zero.Len() > 1e-5 {
		t.Fatal("sky modulation", full, zero)
	}
}

func TestAdaptiveWavelengths(t *testing.T) {
	s := lensStage(t, 64, 32)
	white := mgl32.Vec4{1, 1, 1, 1}
	c := ReferenceSettings{Samples: 16, Spectral: true, Bounces: 1, Seed: 621}
	check := func(curve gfx.Spectrum) float64 {
		s.p.Instances[0].Material = s.surface(gfx.MaterialParams{BaseColor: white, Emissive: white.Vec3(), Optics: gfx.MaterialOptics{EmissionSpectrum: &curve}})
		expected := observeCurves(curve)
		for j, v := range expected {
			expected[j] = max(0, v)
		}
		var errors [2]float64
		for j := range 2 {
			c.AdaptiveWavelengths = j == 1
			f, err := s.r.TraceReference(t.Context(), s.p, c)
			if err != nil {
				t.Fatal(err)
			}
			var mean mgl64.Vec3
			for _, p := range f.Pixels {
				for k, v := range p.Emission {
					diff := float64(v) - expected[k]
					errors[j] += diff * diff
					mean[k] += float64(v) / float64(len(f.Pixels))
				}
			}
			errors[j] = math.Sqrt(errors[j] / float64(len(f.Pixels)))
			t.Logf("adaptive %t RGB %.5f reference %.5f RMS %.6f", j == 1, mean, expected, errors[j])
			if mean.Sub(expected).Len() > .017*expected.Len() {
				t.Fatal("wavelength bias", mean, expected)
			}
		}
		return errors[1] / max(1e-6, errors[0])
	}
	var narrow, neutral gfx.Spectrum
	for i := range neutral {
		neutral[i] = 1
	}
	narrow[11] = 4
	if check(narrow) > .65 || check(neutral) > 1.01 {
		t.Fatal("spectral noise")
	}
}
