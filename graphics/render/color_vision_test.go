package render

import (
	"bytes"
	"image"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
)

func (s *stage) see(v ColorVision) {
	s.t.Helper()
	if err := s.r.SetColorVision(v); err != nil {
		s.t.Fatal(err)
	}
}

// Off is not a filter that does nothing: no view has a second texture or a
// second pass, and the pictures are the same bytes as before it was ever on.
func TestColorVisionOff(t *testing.T) {
	for name, cfg := range lookModes() {
		t.Run(name, func(t *testing.T) {
			sideBySide(t)
			cfg.DisableRayTracing = true
			s := newStage(t, 48, 48, cfg)
			s.patches(mgl32.Vec3{.8, .1, .1}, mgl32.Vec3{.1, .6, .2}, mgl32.Vec3{.4, .4, .4})
			s.p.Views[0].Lens.Cut = true
			before := s.draw()
			s.see(ColorVision{Simulate: Deuteranopia, Severity: 1})
			if on := s.draw(); bytes.Equal(before.Pix, on.Pix) {
				t.Fatal("the filter does nothing")
			}
			for _, off := range []ColorVision{{}, {Correct: Protanopia}, {Simulate: Tritanopia}} {
				s.see(off)
				if after := s.draw(); !bytes.Equal(before.Pix, after.Pix) {
					t.Fatalf("%+v changes the picture", off)
				}
				if s.r.views[0].copy != 0 {
					t.Fatalf("%+v keeps a texture", off)
				}
			}
		})
	}
}

// The filter is exactly its matrix on the picture's light, in every output
// format, and greys stay.
func TestColorVisionFilter(t *testing.T) {
	sideBySide(t)
	red, green, grey := mgl32.Vec3{.5, .15, .1}, mgl32.Vec3{.15, .3, .2}, mgl32.Vec3{.3, .3, .3}
	for _, format := range []gfx.TextureFormat{gfx.FormatRGBA8Unorm, gfx.FormatRGBA8UnormSRGB, hdrFormat, gfx.FormatRGB10A2Unorm} {
		t.Run(format.String(), func(t *testing.T) {
			s := newStage(t, 60, 20, Config{AntiAliasing: AAOff, DisableRayTracing: true, ColorFormat: format})
			s.patches(red, green, grey)
			light := func() (c [3]mgl32.Vec3) {
				img := s.draw()
				for i := range c {
					if format == hdrFormat || format == gfx.FormatRGB10A2Unorm {
						px, err := s.r.ReadLinearView(0)
						if err != nil {
							t.Fatal(err)
						}
						c[i] = px[10*60+10+20*i].Vec3()
						continue
					}
					c[i] = fromSRGB(rgbOf(img.NRGBAAt(10+20*i, 10)))
				}
				return c
			}
			plain := light()
			for _, v := range []ColorVision{
				{Simulate: Protanopia, Severity: 1}, {Simulate: Deuteranopia, Severity: .5}, {Simulate: Tritanopia, Severity: 1},
				{Correct: Protanopia, Strength: 1}, {Correct: Deuteranopia, Strength: .5}, {Correct: Tritanopia, Strength: 1},
				{Correct: Deuteranopia, Strength: 1, Simulate: Deuteranopia, Severity: 1},
			} {
				s.see(v)
				for i, got := range light() {
					want := v.matrix().Mul3x1(plain[i])
					for j := range want {
						if format == gfx.FormatRGBA8Unorm || format == gfx.FormatRGBA8UnormSRGB {
							want[j] = max(want[j], 0)
						}
						// A step of 8 bits is up to .009 of linear light here.
						if d := mgl32.Abs(got[j] - want[j]); d > .012 {
							t.Errorf("%+v: patch %d is %v, want %v", v, i, got, want)
							break
						}
					}
				}
			}
		})
	}
}

func fromSRGB(c mgl32.Vec3) mgl32.Vec3 {
	for i := range c {
		lo, hi := float32(0), float32(1)
		for range 30 {
			mid := (lo + hi) / 2
			if toSRGB(mgl32.Vec3{mid})[0] < c[i] {
				lo = mid
			} else {
				hi = mid
			}
		}
		c[i] = lo
	}
	return c
}

// Two colours that one kind of eye cannot tell apart are further from each
// other for that eye after the correction, and more so with more strength.
func TestColorVisionHelps(t *testing.T) {
	for kind, pair := range map[ColorBlindness][2]mgl32.Vec3{
		Protanopia:   {{.47, .32, .37}, {.05, .41, .36}},
		Deuteranopia: {{.97, .11, .11}, {.44, .38, .10}},
		Tritanopia:   {{.48, .58, .79}, {.42, .72, .26}},
	} {
		apart := func(strength float32) float32 {
			m := ColorVision{Correct: kind, Strength: strength, Simulate: kind, Severity: 1}.matrix()
			return toSRGB(m.Mul3x1(pair[0])).Sub(toSRGB(m.Mul3x1(pair[1]))).Len()
		}
		if none, half, full := apart(0), apart(.5), apart(1); half <= none || full <= half || full < 3*none {
			t.Errorf("kind %d: %g apart without correction, %g with half and %g with all of it", kind, none, half, full)
		}
		for _, v := range []ColorVision{{Correct: kind, Strength: 1}, {Simulate: kind, Severity: 1}} {
			if g := v.matrix().Mul3x1(mgl32.Vec3{.5, .5, .5}); g.Sub(mgl32.Vec3{.5, .5, .5}).Len() > 1e-5 {
				t.Errorf("%+v turns grey into %v", v, g)
			}
		}
	}
}

// solidUI draws the way a game's screens do: after tone mapping.
type solidUI struct{ color gfx.Color }

func (solidUI) Name() string     { return "test.ui" }
func (solidUI) OwnTargets() bool { return true }
func (u solidUI) Encode(ctx *gfx.PassContext) error {
	ctx.Cmds.BeginPass(gfx.RenderPassDesc{Color: gfx.ColorAttachment{Target: ctx.Color, Load: gfx.LoadClear, Clear: u.color}})
	ctx.Cmds.EndPass()
	return nil
}

// A window's picture is filtered too, with the game's screens in it.
func TestColorVisionCoversTheWindow(t *testing.T) {
	sideBySide(t)
	s := newStage(t, 96, 96, Config{AntiAliasing: AAOff, DisableRayTracing: true})
	const format = gfx.FormatRGBA8Unorm
	tex, err := s.r.dev.CreateTexture(&gfx.TextureDesc{Label: "window", Width: 96, Height: 96, Format: format, Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc})
	if err != nil {
		t.Fatal(err)
	}
	defer s.r.Defer(tex.Resource())
	s.r.surf = hdrTestSurface{s.r.dev, tex, format}
	s.p.Views[0].Target = gfx.TargetSurface
	s.patches(mgl32.Vec3{.5, .15, .1})
	window := func() mgl32.Vec3 {
		t.Helper()
		s.finish()
		img := image.NewNRGBA(image.Rect(0, 0, 96, 96))
		if err := gfx.ReadPixelsRegion(s.r.dev, tex, format, 96, 96, img.Pix); err != nil {
			t.Fatal(err)
		}
		return fromSRGB(rgbOf(img.NRGBAAt(48, 48)))
	}
	v := ColorVision{Simulate: Protanopia, Severity: 1}
	check := func(what string) {
		t.Helper()
		s.see(ColorVision{})
		want := v.matrix().Mul3x1(window())
		s.see(v)
		if got := window(); got.Sub(want).Len() > .02 {
			t.Errorf("%s is %v, want %v", what, got, want)
		}
	}
	check("the scene")
	s.see(ColorVision{})
	if err := s.r.RegisterPass(gfx.PassUI, solidUI{gfx.Color{R: .8, G: .2, B: .1, A: 1}}); err != nil {
		t.Fatal(err)
	}
	check("the interface")
}

func TestColorVisionErrors(t *testing.T) {
	r, dev := newRenderer(t, null.Config{}, Config{})
	defer closeAll(t, r, dev)
	for _, v := range []ColorVision{{Correct: 9}, {Simulate: 9}, {Strength: 1.1}, {Severity: -1}, {Severity: mgl32.NaN}} {
		if r.SetColorVision(v) == nil {
			t.Errorf("%+v is accepted", v)
		}
	}
	good := ColorVision{Correct: Tritanopia, Strength: .5}
	if err := r.SetColorVision(good); err != nil || r.ColorVision() != good {
		t.Fatal(err)
	}
}
