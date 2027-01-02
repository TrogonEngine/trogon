package render

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestSpectrumStorage(t *testing.T) {
	var a, b gfx.Spectrum
	a[5], b[6] = .4, 2
	o := gfx.MaterialOptics{ReflectanceSpectrum: &a, EmissionSpectrum: &b}
	k := coverageKey{spectrum: newRaySpectrum(o)}
	a[5] = 1
	if k.spectrum.curves[0][5] != .4 || k.spectrum.flags != 3<<24 {
		t.Fatal("mutable spectrum or bad mask")
	}
	c := rayCoverage{keys: []coverageKey{k, k}, active: map[coverageKey]uint32{k: 0}}
	const size = 4 + 48 + 2*16*4
	if c.pack(nil, size-1) || !c.pack(nil, size) || len(c.data) != size {
		t.Fatal("spectral storage budget", len(c.data))
	}
}

func TestSpectralAuthored(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	s := newStage(t, 17, 17, Config{AntiAliasing: AAOff, NoBackgroundPrewarm: true, HardwareRayQueries: true})
	white := mgl32.Vec4{1, 1, 1, 1}
	s.p.Instances = []gfx.Instance{
		{Mesh: s.mesh(shapes.QuadMesh()), Color: white, Transform: mgl32.Translate3D(0, 0, -2).Mul4(mgl32.HomogRotate3DX(math.Pi / 2))},
		{Mesh: s.mesh(shapes.CubeMesh()), Color: white, Transform: mgl32.Translate3D(0, 0, -6).Mul4(mgl32.Scale3D(4, 4, .1))},
	}
	var rho, sigma, ior, emission gfx.Spectrum
	for i := range rho {
		rho[i] = .5
		sigma[i] = math.Ln2
		ior[i] = 1
		emission[i] = 2
	}
	glass := gfx.MaterialParams{BaseColor: white, GlassIOR: 1.8, Thickness: 1, Optics: gfx.MaterialOptics{ReflectanceSpectrum: &rho, AbsorptionSpectrum: &sigma, IORSpectrum: &ior}}
	lamp := gfx.MaterialParams{BaseColor: white, Emissive: white.Vec3(), Optics: gfx.MaterialOptics{EmissionSpectrum: &emission}}
	trace := func(spectral bool) mgl32.Vec3 {
		s.p.Instances[0].Material = s.surface(glass)
		s.p.Instances[1].Material = s.surface(lamp)
		f := captureCaustics(t, s, ReferenceSettings{Samples: 256, Spectral: spectral, Centred: true, Bounces: 2, ResetHistory: true})
		return f.Pixels[144].Beauty()
	}
	flat := trace(true)
	rgb := trace(false)
	// 2 units of radiance, half tint, half remaining after 1 metre.
	if flat.Sub(white.Vec3().Mul(.5)).Len() > .003 {
		t.Fatal("incorrect spectral transport", flat)
	}
	for i := range rho {
		if i < 10 {
			rho[i] = 0
		}
	}
	red := trace(true)
	if red[0] < .25 || red[2] > .01 {
		t.Fatal("red filter", red)
	}
	for i := range rho {
		rho[i] = 1
		if i > 4 {
			emission[i] = 0
		}
	}
	blue := trace(true)
	if blue[2] < .5 || blue[0] > .1 || trace(false) != rgb {
		t.Fatal("emission or RGB fallback", blue, rgb)
	}
	t.Log("flat, red reflectance, blue emitter", flat, red, blue)
}
