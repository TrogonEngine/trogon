//go:build !nullbackend

package render

import (
	"bytes"
	"encoding/binary"
	"os"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestNativeSuperResolution(t *testing.T) {
	for _, name := range []string{"DLSS", "DLSSD", "DLSSG", "XESS", "METALFX"} {
		t.Run(name, func(t *testing.T) {
			path := os.Getenv("TROGON_" + name)
			if testing.Short() || path == "" {
				t.Skip("set TROGON_" + name + " to a trusted bridge")
			}
			release := func() {}
			if name == "XESS" || name == "DLSSG" {
				var err error
				prepare := PrepareXeSS
				if name == "DLSSG" {
					prepare = PrepareDLSSG
				}
				release, err = prepare(path)
				if err != nil {
					t.Fatal(err)
				}
				defer release()
			}
			const w, h = 640, 384
			s := newStage(t, w, h, Config{AntiAliasing: AATemporal, ResolutionScale: .5, DisableRayTracing: name != "DLSSD", NoBackgroundPrewarm: true})
			release()
			r, p := s.r, s.p
			caps := r.Caps()
			t.Log(caps.String())
			install := map[string]func(string) error{"DLSS": r.SetDLSS, "DLSSG": r.SetDLSSFrameGeneration, "DLSSD": r.SetDLSSRayReconstruction, "XESS": r.SetXeSS, "METALFX": r.SetMetalFX}[name]
			if err := install(path); err != nil {
				t.Fatal(err)
			}
			p.Environment.RayTracing = name == "DLSSD"
			p.Elapsed = 1.0 / 60
			p.Instances = []gfx.Instance{{MotionID: 1, Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{1, .04, .01, 1}), Transform: mgl32.Translate3D(-.8, 0, -4), Color: mgl32.Vec4{1, 1, 1, 1}}}
			if name == "DLSSD" {
				mat, err := r.CreateMaterial(&gfx.MaterialDesc{Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, .04, .01, 1}, Emissive: mgl32.Vec3{1, .04, .01}, Roughness: .4}})
				if err != nil {
					t.Fatal(err)
				}
				p.Instances[0].Material = mat
			}
			a := s.draw()
			if name == "DLSSG" && r.FrameGenerationUnavailable() {
				if a.NRGBAAt(250, 192).R < 190 {
					t.Fatal("lost real frame on decline")
				}
				state := r.fidelity.views[0].f.State
				for range 4 {
					p.Frame++
					if s.draw().NRGBAAt(250, 192).R < 190 || r.fidelity.views[0].f.State != state || state == 0 {
						t.Fatal("lost SR after decline")
					}
					if _, ok, err := r.InterpolateView(0); ok || err != nil {
						t.Fatal("stale midpoint", err)
					}
				}
				t.Log("NGX declined generation. The same SR context presented five real frames.")
				return
			}
			for range 8 {
				p.Frame++
				p.Instances[0].Transform[12] += .2
				if err := r.Render(p); err != nil {
					t.Fatal(err)
				}
			}
			b := s.read()
			if name == "DLSSG" {
				mid, ok, err := r.InterpolateView(0)
				if err != nil || !ok {
					t.Fatalf("midpoint: %v %v", ok, err)
				}
				data := make([]byte, w*h*4)
				if err := r.dev.ReadTextureRegion(mid, w, h, data); err != nil {
					t.Fatal(err)
				}
				if data[(w*192+390)*4] < 180 || bytes.Equal(data, b.Pix) {
					t.Fatal("missing interpolated object")
				}
			}
			if name == "DLSSD" {
				readGuides := func(label string) (out [3][8]byte) {
					t.Helper()
					x := r.fidelity.views[0]
					data := make([]byte, x.f.Width*x.f.Height*8)
					for i, id := range x.images[4:7] {
						if err := r.dev.ReadTextureRegion(id, x.f.Width, x.f.Height, data); err != nil {
							t.Fatal(err)
						}
						offset := 8 * (96*int(x.f.Width) + 195)
						out[i] = [8]byte(data[offset:])
						t.Logf("%s guide %d (half) %x", label, i, out[i])
					}
					return out
				}
				opaque := readGuides("opaque")
				for i, q := range opaque {
					first := binary.LittleEndian.Uint16(q[:])
					last := binary.LittleEndian.Uint16(q[6:])
					if (i == 0 && first != 0x3c00) || (i == 1 && (first < 0x2900 || first > 0x2a00)) || (i == 2 && (last < 0x3600 || last > 0x3700)) {
						t.Fatal("reconstruction guide", i)
					}
				}
				pane, err := r.CreateMaterial(&gfx.MaterialDesc{Alpha: gfx.AlphaBlend, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{0, 0, 1, .5}, Metallic: 1, Roughness: .85}})
				if err != nil {
					t.Fatal(err)
				}
				layer := p.Instances[0]
				layer.MotionID, layer.Material = 2, pane
				layer.Transform = mgl32.Translate3D(.52, 0, -2.6).Mul4(mgl32.Scale3D(.75, .75, .05))
				p.Instances = append(p.Instances, layer)
				for range 4 {
					p.Frame++
					s.draw()
				}
				for i, q := range readGuides("blended") {
					channel := binary.LittleEndian.Uint16(q[[]int{0, 4, 6}[i]:])
					if channel < 0x3700 || channel > 0x3980 {
						t.Fatal("missing transparent reconstruction guide", i)
					}
				}
				// Move along the same sightline, behind the opaque cube.
				// The first new frame must already have the original guides.
				p.Instances[1].Transform = mgl32.Translate3D(1.2, 0, -6).Mul4(mgl32.Scale3D(.75, .75, .05))
				p.Frame++
				s.draw()
				if readGuides("occluded") != opaque {
					t.Fatal("stale transparent reconstruction guide")
				}
				p.Instances = p.Instances[:1]
			}
			t.Log("start and end pixels", a.NRGBAAt(250, 192), b.NRGBAAt(390, 192))
			if a.NRGBAAt(250, 192).R < 190 || b.NRGBAAt(390, 192).R < 190 || bytes.Equal(a.Pix, b.Pix) || r.fidelity.views[0].f.Reset != 0 {
				t.Fatal("motion or reconstruction")
			}
			p.Frame++
			p.Views[0].Lens.Cut = true
			s.draw()
			if r.fidelity.views[0].f.Reset != 1 {
				t.Fatal("cut")
			}
			if name == "DLSSG" {
				if _, ok, err := r.InterpolateView(0); ok || err != nil {
					t.Fatal("interpolated cut", err)
				}
			}
			p.Views[0].Lens.Cut = false
			if err := r.SetResolutionScale(.75); err != nil {
				t.Fatal(err)
			}
			p.Frame++
			s.draw()
			if r.fidelity.views[0].f.Width != 480 {
				t.Fatal("resize")
			}
			if caps.Backend == gfx.BackendVulkan {
				// A second history on the same device, with different extent
				// and display range. Its red face should reach paper white.
				const format = gfx.FormatRGB10A2Unorm
				tex, err := r.dev.CreateTexture(&gfx.TextureDesc{Label: "HDR10 test", Width: 96, Height: 96, Format: format, Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc})
				if err != nil {
					t.Fatal(err)
				}
				defer r.Defer(tex.Resource())
				r.surf = hdrTestSurface{r.dev, tex, format}
				if err := r.PrewarmBuiltins(format); err != nil {
					t.Fatal(err)
				}
				v := p.Views[0]
				v.Target, v.Width, v.Height = gfx.TargetSurface, 96, 96
				v.Proj = gfx.PerspectiveReverseZ(1, 1, .1)
				p.Views = append(p.Views, v)
				p.Instances[0].Transform = mgl32.Translate3D(0, 0, -4)
				p.Frame++
				if err := r.Render(p); err != nil {
					t.Fatal(err)
				}
				pixels := make([]byte, 96*96*4)
				if err := r.dev.ReadTextureRegion(tex, 96, 96, pixels); err != nil {
					t.Fatal(err)
				}
				red := decodeHDR10(binary.LittleEndian.Uint32(pixels[4*(48*96+48):]))[0] * 80
				t.Log("second view, HDR10 red in nits", red)
				if mgl32.Abs(red-r.cfg.Display.PaperWhite) > 10 || r.fidelity.views[1].f.Reset != 1 || r.fidelity.views[0].f.Reset != 0 {
					t.Fatal("independent HDR view")
				}
				p.Views = p.Views[:1]
			}
			if err := r.SetTemporalAdapter(nil); err != nil {
				t.Fatal(err)
			}
			p.Frame++
			s.draw()
		})
	}
}
