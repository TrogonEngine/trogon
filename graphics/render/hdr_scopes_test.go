//go:build !nullbackend

package render

import (
	"encoding/binary"
	"image"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestHDRScopes(t *testing.T) {
	if testing.Short() || os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("Vulkan")
	}
	const n = 96
	s := newStage(t, n, n, Config{AntiAliasing: AAOff, Display: Display{200, 800, 120}, DisableRayTracing: true, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	tex, err := r.dev.CreateTexture(&gfx.TextureDesc{Label: "scope comparison", Width: n, Height: n, Format: gfx.FormatRGB10A2Unorm, Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Defer(tex.Resource())
	r.surf = hdrTestSurface{r.dev, tex, gfx.FormatRGB10A2Unorm}
	if err = r.PrewarmBuiltins(gfx.FormatRGB10A2Unorm); err != nil {
		t.Fatal(err)
	}
	ui := image.NewRGBA(image.Rect(0, 0, 12, 12))
	for i := range ui.Pix {
		ui.Pix[i] = 255
	}
	if err = r.SetSurfaceHUDFade(ui, 1, 51); err != nil {
		t.Fatal(err)
	}
	mesh := s.mesh(shapes.CubeMesh())
	for i, gain := range []float32{.01, .03, .1, .3, .6, 1, 3, 36} {
		w := float32(2.99) / p.Views[0].Proj[0] / 8
		p.Instances = append(p.Instances, gfx.Instance{Mesh: mesh, Material: s.unlit(mgl32.Vec4{gain, gain, gain, 1}), Color: mgl32.Vec4{1, 1, 1, 1}, Transform: mgl32.Translate3D(w*float32(2*i-7), 0, -3).Mul4(mgl32.Scale3D(w, 2, .01))})
	}
	var a HDRScopes
	for range 4 {
		p.Frame++
		a, err = r.RenderHDRScopes(p, 64)
		if err != nil {
			t.Fatal(err)
		}
		if !r.lastIncomp {
			break
		}
		waitSettled(t, r.Pipelines())
	}
	if r.lastIncomp || r.views[0].outFormat != gfx.FormatRGB10A2Unorm || !within(a.ScenePeak, 800, 5) || !within(a.HUDPeak, 96, .2) || a.CompositePeak != a.ScenePeak {
		t.Fatal("incorrect peaks", a.ScenePeak, a.HUDPeak, a.CompositePeak)
	}
	var last float32
	for x := 6; x < n; x += 12 {
		level := a.Nits[36*n+x]
		y := waveformRow(level, 800, 64)
		c := a.Waveform.RGBAAt(x, y)
		if !(level > last && max(c.R, c.G, c.B) > 100) {
			t.Fatal("missing luminance ramp", x, y, c, last, level)
		}
		last = level
	}
	if a.FalseColor.RGBAAt(90, 36).R != 255 || a.FalseColor.RGBAAt(66, 36).G < 230 {
		t.Fatal("missing white and peak false colours")
	}
	// Independent GPU composite using the normal surface path.
	p.Views[0].Target = gfx.TargetSurface
	p.Frame++
	s.finish()
	raw := make([]byte, n*n*4)
	if err := r.dev.ReadTextureRegion(tex, n, n, raw); err != nil {
		t.Fatal(err)
	}
	var worst float32
	for i, v := range a.Nits {
		seen := scopeY(decodeHDR10(binary.LittleEndian.Uint32(raw[4*i:])).Vec3()) * 80
		worst = max(worst, mgl32.Abs(seen-v))
	}
	t.Logf("scene %.2f HUD %.2f composite %.2f nits, peak difference from PQ readback %.3f", a.ScenePeak, a.HUDPeak, a.CompositePeak, worst)
	if worst > 2 {
		t.Fatal("overlay differs from displayed values", worst)
	}
	p.Views[0].Target = gfx.TargetOffscreen
	p.Frame++
	s.finish()
	if r.views[0].outFormat != r.cfg.ColorFormat {
		t.Fatal("preview format leaked")
	}
	if _, err = r.RenderHDRScopes(p, 0); err == nil {
		t.Fatal("accepted invalid waveform")
	}
}
