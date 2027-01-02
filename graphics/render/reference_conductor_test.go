package render

import (
	"math"
	"math/cmplx"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/go-gl/mathgl/mgl64"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
)

// CC0 optical constants, wavelengths converted from micrometres to nm.
// Johnson & Christy, https://refractiveindex.info/?shelf=main&book=Cu&page=Johnson
// Rakić, https://refractiveindex.info/?shelf=main&book=Al&page=Rakic
var conductorTables = map[string][]gfx.OpticalSample{
	"copper": {
		{WavelengthNM: 397.4, N: 1.32, K: 2.116},
		{WavelengthNM: 413.3, N: 1.28, K: 2.207},
		{WavelengthNM: 430.5, N: 1.25, K: 2.305},
		{WavelengthNM: 450.9, N: 1.24, K: 2.397},
		{WavelengthNM: 471.4, N: 1.25, K: 2.483},
		{WavelengthNM: 495.9, N: 1.22, K: 2.564},
		{WavelengthNM: 520.9, N: 1.18, K: 2.608},
		{WavelengthNM: 548.6, N: 1.02, K: 2.577},
		{WavelengthNM: 582.1, N: 0.7, K: 2.704},
		{WavelengthNM: 616.8, N: 0.3, K: 3.205},
		{WavelengthNM: 659.5, N: 0.22, K: 3.747},
		{WavelengthNM: 704.5, N: 0.21, K: 4.205},
	},
	"aluminium": {
		{WavelengthNM: 364.66, N: 0.39877, K: 4.3957},
		{WavelengthNM: 413.28, N: 0.52135, K: 5.0008},
		{WavelengthNM: 442.8, N: 0.6079, K: 5.3676},
		{WavelengthNM: 476.87, N: 0.7278, K: 5.7781},
		{WavelengthNM: 516.6, N: 0.8734, K: 6.2418},
		{WavelengthNM: 563.57, N: 1.0728, K: 6.7839},
		{WavelengthNM: 619.93, N: 1.366, K: 7.4052},
		{WavelengthNM: 652.25, N: 1.5724, K: 7.7354},
		{WavelengthNM: 688.81, N: 1.8301, K: 8.0601},
		{WavelengthNM: 729.32, N: 2.1606, K: 8.3565},
	},
}

func complexReflectance(c *gfx.ConductorSpectrum, cosine, nm float64) float64 {
	m := complex(curveAt(c.N, nm), curveAt(c.K, nm))
	ci := complex(cosine, 0)
	ct := cmplx.Sqrt(1 - (1-ci*ci)/(m*m))
	s := cmplx.Abs((ci - m*ct) / (ci + m*ct))
	p := cmplx.Abs((m*ci - ct) / (m*ci + ct))
	return (s*s + p*p) / 2
}

func TestConductor(t *testing.T) {
	s := lensStage(t, 7, 7)
	p := s.p
	white := mgl32.Vec4{1, 1, 1, 1}
	p.Environment.Sky = weather.Sky{Horizon: white.Vec3(), Ground: white.Vec3(), Zenith: white.Vec3()}
	p.Sun.Color = mgl32.Vec3{}
	p.Views[0].Proj = gfx.PerspectiveReverseZ(.0008, 1, .1)
	c := ReferenceSettings{Spectral: true, Centred: true, Samples: 512, Bounces: 2, Seed: 71}
	trace := func(m *gfx.ConductorSpectrum, angle float64) mgl64.Vec3 {
		t.Helper()
		p.Instances[0].Material = s.surface(gfx.MaterialParams{BaseColor: white, Roughness: .045, Metallic: 1, Optics: gfx.MaterialOptics{Conductor: m}})
		p.Instances[0].Transform = mgl32.Translate3D(0, 0, -2).Mul4(mgl32.HomogRotate3DY(float32(angle))).Mul4(mgl32.Scale3D(12, 12, .001))
		f, err := s.r.TraceReference(t.Context(), p, c)
		if err != nil {
			t.Fatal(err)
		}
		var avg mgl64.Vec3
		for _, v := range f.Pixels {
			for k, x := range v.Indirect {
				avg[k] += float64(x) / float64(len(f.Pixels))
			}
		}
		return avg
	}
	for _, degrees := range []float64{0, 60, 82} {
		angle := degrees * math.Pi / 180
		baseline := trace(nil, angle)
		for label, samples := range conductorTables {
			curve, err := gfx.NewConductorSpectrum(samples)
			if err != nil {
				t.Fatal(err)
			}
			measured := trace(curve, angle)
			for j, x := range baseline {
				if x <= .01 {
					t.Fatal("missing sky", baseline)
				}
				measured[j] /= x
			}
			expected := observerRGB(func(nm float64) float64 { return complexReflectance(curve, math.Cos(angle), nm) })
			t.Logf("%s %.0f° got %.5f reference %.5f", label, degrees, measured, expected)
			if measured.Sub(expected).Len() > .009 {
				t.Fatal("complex Fresnel")
			}
		}
	}
}
