//go:build !nullbackend

package render

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"math"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/gpu/fsr3"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

func TestFidelityFXNative(t *testing.T) {
	path := os.Getenv("TROGON_FSR3")
	if testing.Short() || path == "" {
		t.Skip("set TROGON_FSR3 to a trusted native provider")
	}
	const w, h = 320, 192
	s := newStage(t, w, h, Config{AntiAliasing: AATemporal, ResolutionScale: .5, DisableRayTracing: true, NoBackgroundPrewarm: true})
	r, p := s.r, s.p
	gen := os.Getenv("TROGON_FSR3_UPSCALE_ONLY") == ""
	caps := r.Caps()
	t.Log(caps.String(), "interpolation", gen)
	p.Elapsed = 1.0 / 60
	p.Instances = []gfx.Instance{{MotionID: 1, Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{1, .04, .01, 1}), Transform: mgl32.Translate3D(-.72, 0, -4), Color: mgl32.Vec4{1, 1, 1, 1}}}
	if !caps.Features.Has(gfx.FeatureNativeStorageRead) && !errors.Is(r.SetFSR3(path, true), gfx.ErrUnsupported) {
		t.Fatal("unsupported interpolation accepted")
	}
	if err := r.SetFSR3(path, gen); err != nil {
		t.Fatal(err)
	}
	base := s.draw()
	t.Log("first", base.NRGBAAt(128, 96))
	if _, ok, err := r.InterpolateView(0); ok || err != nil {
		t.Fatal("first frame", ok, err)
	}
	// A copy of either endpoint can have the right color but the wrong position.
	center := func(img []byte) float64 {
		var sum, mass float64
		for i := 0; i < len(img); i += 4 {
			weight := float64(max(0, int(img[i])-int(img[i+1])))
			sum += weight * float64(i/4%w)
			mass += weight
		}
		if mass < 10000 {
			t.Fatal("no visible subject")
		}
		return sum / mass
	}
	prev := center(base.Pix)
	var midError float64
	var times []time.Duration
	raw := make([]byte, w*h*4)
	for i := range 32 {
		p.Frame++
		p.Instances[0].Transform[12] += .045
		start := time.Now()
		pic := s.draw()
		if gen {
			id, ok, err := r.InterpolateView(0)
			if err != nil || !ok {
				t.Fatal("pair", i, ok, err)
			}
			if err = r.dev.ReadTextureRegion(id, w, h, raw); err != nil {
				t.Fatal(err)
			}
		}
		times = append(times, time.Since(start))
		now := center(pic.Pix)
		if gen && i >= 4 {
			midError += math.Abs(center(raw) - .5*(prev+now))
		}
		prev = now
		if i == 31 {
			px := pic.NRGBAAt(192, 96)
			k := 4 * (96*w + 192)
			t.Log("last", px)
			if gen {
				t.Log("midpoint", raw[k:k+4], "mean position error in pixels", midError/28)
			}
			if bytes.Equal(base.Pix, pic.Pix) || px.R < 210 || px.G > 95 || px.B >= px.G || gen && (raw[k] < 180 || bytes.Equal(raw, pic.Pix)) {
				t.Fatal("frozen, empty or wrong color")
			}
		}
	}
	if prev-center(base.Pix) < 55 || midError/28 >= .85 {
		t.Fatal("motion placement", prev, midError/28)
	}
	slices.Sort(times)
	t.Log("32 captured frames, wall p50/p95/p99", times[15], times[30], times[31])
	p.Views[0].Lens.Cut = true
	p.Frame++
	s.draw()
	if _, ok, err := r.InterpolateView(0); ok || err != nil || r.fidelity.views[0].f.Reset != 1 {
		t.Fatal("cut", ok, err)
	}
	p.Views[0].Lens.Cut = false
	if err := r.SetResolutionScale(.75); err != nil {
		t.Fatal(err)
	}
	p.Frame++
	s.draw()
	if _, ok, err := r.InterpolateView(0); ok || err != nil || r.fidelity.views[0].f.Width != 240 {
		t.Fatal("resize", ok, err)
	}
	// Submit without capture to exercise native descriptor reuse in flight.
	for range 12 {
		p.Frame++
		p.Instances[0].Transform[12] -= .03
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.SetTemporalAdapter(nil); err != nil {
		t.Fatal(err)
	}
	p.Frame++
	s.draw()
}

func TestFidelityFXHDR(t *testing.T) {
	provider := os.Getenv("TROGON_FSR3")
	if testing.Short() || provider == "" {
		t.Skip("set TROGON_FSR3 to a trusted native provider")
	}
	const format = gfx.FormatRGB10A2Unorm
	const n = 96
	s := newStage(t, n, n, Config{ColorFormat: format, Display: Display{200, 800, 120}, NoBackgroundPrewarm: true, AntiAliasing: AATemporal, ResolutionScale: .5, DisableRayTracing: true})
	r, p := s.r, s.p
	tex, err := r.dev.CreateTexture(&gfx.TextureDesc{Label: "HDR test", Width: n, Height: n, Format: format, Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc})
	if err != nil {
		t.Fatal(err)
	}
	defer r.Defer(tex.Resource())
	r.surf = hdrTestSurface{r.dev, tex, format}
	p.Views[0].Target = gfx.TargetSurface
	hud := image.NewRGBA(image.Rect(0, 0, 32, 10))
	for i := range hud.Pix {
		hud.Pix[i] = 255
	}
	if err = r.SetSurfaceHUD(hud, 1); err != nil {
		t.Fatal(err)
	}
	p.Elapsed = 1. / 60
	p.Instances = []gfx.Instance{{Mesh: s.mesh(shapes.CubeMesh()), Material: s.unlit(mgl32.Vec4{1, 4, 60, 1}), Transform: mgl32.Translate3D(0, 0, -3), Color: mgl32.Vec4{1, 1, 1, 1}}}
	gen := os.Getenv("TROGON_FSR3_UPSCALE_ONLY") == ""
	if err = r.SetFSR3(provider, gen); err != nil {
		t.Fatal(err)
	}
	raw := make([]byte, n*n*4)
	nits := func(y int) mgl32.Vec3 {
		return decodeHDR10(binary.LittleEndian.Uint32(raw[4*(y*n+n/2):])).Vec3().Mul(80)
	}
	for range 6 {
		p.Frame++
		s.finish()
	}
	if err = r.dev.ReadTextureRegion(tex, n, n, raw); err != nil {
		t.Fatal(err)
	}
	endpoint, ui := nits(42), nits(57)
	mid, ok, err := r.InterpolateView(0)
	if !ok || err != nil {
		t.Fatal("missing midpoint", err)
	}
	if err = r.dev.ReadTextureRegion(mid, n, n, raw); err != nil {
		t.Fatal(err)
	}
	middle := nits(42)
	t.Logf("optical flow %v, nits at endpoint %v midpoint %v UI %v", gen, endpoint, middle, ui)
	for _, c := range []mgl32.Vec3{endpoint, middle} {
		if !(within(c[0], 200, 15) && c[1] > 490 && c[1] < 650 && within(c[2], 800, 20)) {
			t.Fatal("lost HDR levels", c)
		}
	}
	for _, v := range ui {
		if !within(v, 120, 5) {
			t.Fatal("HUD luminance changed", ui)
		}
	}
}

// contextProbe counts the native contexts that a provider ends.
type contextProbe struct{ ended int }

func (c *contextProbe) Call(f *fsr3.Frame) error {
	if f.Command == 0 && f.State != 0 {
		f.State = 0
		c.ended++
	}
	return nil
}
func (*contextProbe) Close() error { return nil }

// The upscaler of a closed view goes with the view's targets.
func TestFidelityClosedView(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, dev)
	p := packet([]gfx.MeshID{0}, 0)
	p.Views = append(p.Views, p.Views[0])
	if err := r.Render(p); err != nil {
		t.Fatal(err)
	}
	probe := &contextProbe{}
	f := &fidelityProvider{r: r, lib: probe, views: make(map[int]*fidelityView)}
	var images [2]gfx.TextureID
	for i := range images {
		id, err := dev.CreateTexture(&gfx.TextureDesc{Label: "upscaled", Width: 8, Height: 8, Format: hdrFormat, Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc})
		if err != nil {
			t.Fatal(err)
		}
		images[i] = id
		f.views[i] = &fidelityView{f: fsr3.Frame{State: 1}, images: images[i : i+1]}
	}
	r.fidelity = f
	p.Views = p.Views[:1]
	for range idleViewFrames + 4 {
		if err := r.Render(p); err != nil {
			t.Fatal(err)
		}
	}
	if len(f.views) != 1 || f.views[0] == nil || probe.ended != 1 {
		t.Fatalf("%d views and %d ended contexts after the second view closed", len(f.views), probe.ended)
	}
	px := make([]byte, 8*8*8)
	if err := dev.ReadTextureRegion(images[0], 8, 8, px); err != nil {
		t.Error("the open view lost its image:", err)
	}
	if dev.ReadTextureRegion(images[1], 8, 8, px) == nil {
		t.Error("the image of the closed view is alive")
	}
}
