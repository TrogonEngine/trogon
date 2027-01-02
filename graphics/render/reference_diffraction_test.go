package render

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

func TestApertureTransform(t *testing.T) {
	const n = diffractionSide
	power := irisPSF(gfx.Iris{})
	sum := 0.
	for _, v := range power {
		sum += v
	}
	if math.Abs(sum-1) > 1e-10 {
		t.Fatal(sum)
	}
	peak := (n + 1) * (n / 2)
	for i := 1; i <= 24; i++ {
		x := float64(i) * math.Pi / 4
		airy := math.Pow(2*math.J1(x)/x, 2)
		if math.Abs(power[peak+i]/power[peak]-airy) > .001 {
			t.Fatal(i, airy, power[peak+i]/power[peak])
		}
	}
}

func TestLensDiffraction(t *testing.T) {
	const n = 49
	s := lensStage(t, n, n)
	camera := StandardCamera()
	camera.Width, camera.Height = .45, .45
	camera.Focus = 3
	v := &s.p.Views[0]
	white := mgl32.Vec4{1, 1, 1, 1}
	s.p.Instances[0].Transform = mgl32.Translate3D(0, 0, -3).Mul4(mgl32.Scale3D(.000235, .000235, .000001))
	type pattern struct{ flux, width, cross float64 }
	measure := func(stop float32, iris gfx.Iris, band int) pattern {
		t.Helper()
		camera.Aperture, camera.Iris = stop, iris
		if err := camera.Apply(v, 24, nil); err != nil {
			t.Fatal(err)
		}
		lamp := gfx.MaterialParams{BaseColor: white, Emissive: white.Vec3()}
		if band >= 0 {
			var spectrum gfx.Spectrum
			spectrum[band] = 1
			lamp.Optics.EmissionSpectrum = &spectrum
		}
		s.p.Instances[0].Material = s.surface(lamp)
		c := ReferenceSettings{Lens: Doublet(), Diffraction: true, Samples: 1024, Bounces: 1, Seed: 513, Spectral: band >= 0}
		for j := range c.Lens {
			c.Lens[j].Abbe = 0
		}
		f, err := s.r.TraceReference(t.Context(), s.p, c)
		if err != nil {
			t.Fatal(err)
		}
		var m pattern
		wings := 0.
		for i, p := range f.Pixels {
			x, y := float64(i%n-n/2), float64(i/n-n/2)
			r := math.Hypot(x, y)
			value := float64(p.Emission.Len())
			m.flux += value
			m.width += value * min(6, r)
			if r > 5 {
				m.cross += value * math.Cos(4*math.Atan2(y, x))
				wings += value
			}
		}
		m.width /= m.flux
		m.cross /= wings
		t.Logf("f/%.0f blades %d angle %.2f band %d energy %.5f capped radius %.3f px wing harmonic %.3f", stop, iris.Blades, iris.Rotation, band, m.flux, m.width, m.cross)
		if !(m.flux > 0 && wings > 0) {
			t.Fatal("empty diffraction pattern")
		}
		return m
	}
	open := measure(24, gfx.Iris{}, -1)
	closed := measure(64, gfx.Iris{}, -1)
	square := measure(64, gfx.Iris{Blades: 4}, -1)
	turned := measure(64, gfx.Iris{Blades: 4, Rotation: math.Pi / 4}, -1)
	if closed.width < 1.5*open.width || math.Abs(closed.flux/open.flux-1) > .17 || square.cross < .3 || turned.cross > -0.3 {
		t.Fatal("iris response")
	}
	blue := measure(64, gfx.Iris{}, 3)
	red := measure(64, gfx.Iris{}, 11)
	if red.width < 1.12*blue.width {
		t.Fatal("missing spectral spread")
	}
}
