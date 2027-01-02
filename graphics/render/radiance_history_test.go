//go:build !nullbackend

package render

import (
	"image"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

// Pass the same-size input through the provider conversion shader so
// the test can examine both sides of the real adapter boundary.
func radianceAdapter(t *testing.T, s *stage) {
	r := s.r
	provider := fidelityProvider{r: r, linear: true}
	a := TemporalAdapter{Name: "radiance probe", Backend: r.Caps().Backend, SceneLinear: true}
	a.Upscale = func(c *gfx.CommandList, d TemporalDispatch) error {
		if !d.SceneLinear || d.PreExposure != 1 || d.Exposure != s.p.Environment.Exposure || d.Scene == d.HDR || d.Scene == d.Previous || d.Output == d.Previous || d.InputWidth != d.Width || d.InputHeight != d.Height {
			t.Fatal("inconsistent radiance dispatch", d)
		}
		return provider.draw(c, d, 0, d.Output, d.InputGroup)
	}
	if err := r.SetTemporalAdapter(&a); err != nil {
		t.Fatal(err)
	}
}

func TestRadianceHUD(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	const n = 96
	s := newStage(t, n, n, Config{AntiAliasing: AATemporal, NoBackgroundPrewarm: true, Display: Display{200, 800, 120}})
	r, p := s.r, s.p
	radianceAdapter(t, s)
	tex, err := r.dev.CreateTexture(&gfx.TextureDesc{Label: "radiance surface", Width: n, Height: n, Format: hdrFormat, Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Defer(tex.Resource())
	r.surf = hdrTestSurface{r.dev, tex, hdrFormat}
	if err = r.PrewarmBuiltins(hdrFormat); err != nil {
		t.Fatal(err)
	}
	ui := image.NewRGBA(image.Rect(0, 0, 12, 12))
	for i := range ui.Pix {
		ui.Pix[i] = 255
	}
	if err = r.SetSurfaceHUD(ui, 1); err != nil {
		t.Fatal(err)
	}
	p.Views[0].Target = gfx.TargetSurface
	p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Color: mgl32.Vec4{1, 1, 1, 1}, Material: s.unlit(mgl32.Vec4{8, 2, .5, 1}), Transform: mgl32.Translate3D(0, 0, -3)}}
	var low, high float32
	for _, gain := range []float32{1, .125, .03125, 1} {
		p.Environment.Exposure = gain
		p.Frame++
		s.finish()
		h := &r.views[0].taa
		raw := readGuide(t, r, h.linear.result[1-h.write], n, n)[44*n+48]
		display := readGuide(t, r, tex, n, n)
		red, hud := display[44*n+48][0]*80, display[56*n+48].Vec3().Mul(80)
		t.Logf("gain %.5f unexposed %v display %.2f HUD %.1f nits", gain, raw, red, hud)
		if raw.Vec3().Sub(mgl32.Vec3{8, 2, .5}).Len() > .01 || hud.Sub(mgl32.Vec3{120, 120, 120}).Len() > 1 {
			t.Fatal("clipped source or exposed HUD")
		}
		if gain == 1 {
			if high != 0 && !within(red, high, 1) {
				t.Fatal("unstable return from exposure change")
			}
			high = red
		}
		if gain == .125 && !within(red, 200, 2) {
			t.Fatal("diffuse white changed", red)
		}
		if gain == .03125 {
			low = red
		}
	}
	if !(high > 720 && low > 20 && low < 160) {
		t.Fatal("missing highlight range", high, low)
	}
}

func TestRadianceDLSSD(t *testing.T) {
	path := os.Getenv("TROGON_DLSSD")
	if testing.Short() || path == "" {
		t.Skip("set TROGON_DLSSD to a trusted bridge")
	}
	const w, h = 640, 384
	s := newStage(t, w, h, Config{AntiAliasing: AATemporal, ResolutionScale: .5, NoBackgroundPrewarm: true, SceneLinearReconstruction: true})
	r, p := s.r, s.p
	if err := r.SetDLSSRayReconstruction(path); err != nil {
		t.Fatal(err)
	}
	p.Environment.RayTracing = true
	p.Environment.Intensity = .00001
	p.Elapsed = 1. / 60
	p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Color: mgl32.Vec4{1, 1, 1, 1}, Material: s.unlit(mgl32.Vec4{8, 2, .5, 1}), Transform: mgl32.Translate3D(-.8, 0, -3).Mul4(mgl32.Scale3D(.5, .55, .1))}}
	p.Volumes = []gfx.Volume{guideFlame(t, s, mgl32.Vec3{.6, 0, -2.5})}
	var first [2]float32
	for _, gain := range []float32{1, .125, .03125, 1} {
		p.Environment.Exposure = gain
		var img *image.NRGBA
		for range 5 {
			p.Frame++
			img = s.draw()
		}
		hist := &r.views[0].taa
		raw := readGuide(t, r, hist.linear.result[1-hist.write], w, h)
		for index, x := range []int{224, 404} {
			c := raw[w*h/2+x][0]
			out := img.NRGBAAt(x, h/2).R
			if first[index] == 0 {
				first[index] = c
			}
			t.Logf("gain %.5f patch %d raw %.3f red %d expected %d", gain, index, c, out, shown(c*gain))
			if !(c > 4 && within(c, first[index], .5) && within(float32(out), float32(shown(c*gain)), 3)) {
				t.Fatal("radiance lost or exposure applied twice")
			}
		}
	}
}
