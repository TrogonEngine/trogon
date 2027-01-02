package render_test

import (
	"math"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// A neutral card faces the eye. A soap film faces the sun, out of
// the camera's way. Compare with the independent Fresnel integration
// used to validate the raster coating.
func TestFilmShadowSpectrum(t *testing.T) {
	if testing.Short() || !gfx.Backend(os.Getenv("GOD3_GFX_BACKEND")).DesktopCompute() {
		t.Skip("desktop GPU")
	}
	f := newImpostorFixture(t, render.Config{AntiAliasing: render.AAOff, NoBackgroundPrewarm: true})
	white := mgl32.Vec4{1, 1, 1, 1}
	mesh := func(m *gfx.MeshData) gfx.MeshID {
		id, err := f.r.CreateMesh(m)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	pane := gfx.Instance{Mesh: mesh(shapes.QuadMesh()), Color: white, Transform: mgl32.Translate3D(-2.9, 0, -3).Mul4(mgl32.HomogRotate3DY(-math.Pi / 4)).Mul4(mgl32.HomogRotate3DX(math.Pi / 2))}
	p := &gfx.FramePacket{Views: []gfx.View{{Width: 17, Height: 17, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, 1, .1)}},
		Sun:       gfx.DirectionalLight{Direction: mgl32.Vec3{1, 0, -1}.Normalize(), Color: white.Vec3(), Shadows: true, Angle: -1},
		Instances: []gfx.Instance{{Mesh: mesh(shapes.CubeMesh()), Color: white, Transform: mgl32.Translate3D(0, 0, -6).Mul4(mgl32.Scale3D(4, 4, .1))}, pane}}
	for _, spectral := range []bool{false, true} {
		read := func(strength, nm float32) mgl32.Vec3 {
			m, err := f.r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaBlend, DoubleSided: true, Params: gfx.MaterialParams{BaseColor: white, GlassIOR: 1, Optics: gfx.MaterialOptics{Film: strength, FilmIOR: 1.5, FilmThickness: nm}}})
			if err != nil {
				t.Fatal(err)
			}
			p.Instances[1].Material = m
			p.Frame++
			samples := 1
			if spectral {
				samples = 512
			}
			frame, err := f.r.TraceReference(t.Context(), p, render.ReferenceSettings{Centred: true, Spectral: spectral, Samples: samples, Bounces: 1})
			if err != nil {
				t.Fatal(err)
			}
			return frame.Pixels[8*17+8].Direct
		}
		bare := read(0, 300)
		if bare[1] < .1 || bare.Sub(read(1, 0)).Len() > .00001 {
			t.Fatal("bare transmission", bare)
		}
		for _, nm := range []float32{215, 310, 440} {
			ratio := read(1, nm)
			for k := range ratio {
				ratio[k] /= bare[k]
			}
			want := white.Vec3().Sub(filmReference(1.5, float64(nm), 0))
			t.Logf("spectral %v, %.0f nm transmitted %v, Fresnel %v", spectral, nm, ratio, want)
			if !(ratio.Sub(want).Len() < .08 && ratio.Sub(white.Vec3()).Len() > .04) {
				t.Error("lost film colour")
			}
		}
	}
}
