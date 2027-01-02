package scene2d

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/weather"
	"github.com/trogonengine/trogon/graphics/render"
)

var hdrFormats = []gfx.TextureFormat{gfx.FormatRGBA16Float, gfx.FormatRGB10A2Unorm}

func newHDRStage(t *testing.T, format gfx.TextureFormat, ui float32) *stage {
	t.Helper()
	r := newRendererWith(t, render.Config{ColorFormat: format, Display: render.Display{PaperWhite: 200, Peak: 1000, UI: ui}})
	p, err := Register(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	if err := p.Prewarm(format); err != nil {
		t.Fatal(err)
	}
	return &stage{t: t, r: r, p: p, w: 64, h: 64}
}

// A pipeline has the format of the texture that it draws into.
func TestGlowFormats(t *testing.T) {
	for _, s := range []glowStep{glowDown, glowUp} {
		if got := s.key(glowFormat).ColorFormat; got != glowFormat {
			t.Errorf("%s draws into %v with a pipeline for %v", s, glowFormat, got)
		}
	}
	for _, out := range hdrFormats {
		if got := glowOut.key(out).ColorFormat; got != canvasFormat {
			t.Errorf("the glow of an output of %v draws on the canvas with a pipeline for %v", out, got)
		}
	}
}

// White of a sprite or a tile has the UI luminance of an HDR display, and grey
// the part of it that its sRGB value says. A glow does not go beyond white.
func TestLuminance(t *testing.T) {
	for _, format := range hdrFormats {
		t.Run(format.String(), func(t *testing.T) {
			s := newHDRStage(t, format, 120)
			white := image.NewNRGBA(image.Rect(0, 0, 16, 16))
			for i := range white.Pix {
				white.Pix[i] = 255
			}
			sprite := func(v uint8, glow float32) *Scene {
				return &Scene{Camera: Camera{Scale: 1}, Sprites: []Sprite{{Rect: Rect{20, 20, 24, 24}, Color: color.NRGBA{v, v, v, 255}, Glow: glow}}}
			}
			for _, tt := range []struct {
				name  string
				scene *Scene
				nits  float32
			}{
				{"white", sprite(255, 0), 120},
				{"grey", sprite(188, 0), 60.4},
				{"glowing white", sprite(255, 3), 120},
				{"white tiles", &Scene{Camera: Camera{Scale: 4}, TileMaps: []TileMap{{Map: tileWorld(t), X: -2, Y: 9, Texture: s.sheet(white, false), Size: image.Pt(4, 4)}}}, 120},
			} {
				s.draw(tt.name, tt.scene, nil)
				img, err := s.r.(*render.Renderer).ReadLinearView(0)
				if err != nil {
					t.Fatal(err)
				}
				most := float32(0)
				for _, c := range img {
					most = max(most, c[0], c[1], c[2])
				}
				if got := img[32*64+32][0] * 80; abs(got-tt.nits) > .03*tt.nits || most*80 > 1.03*tt.nits {
					t.Errorf("%s: %v nits and at most %v, want %v", tt.name, got, most*80, tt.nits)
				}
			}
		})
	}
}

// A whole scene looks the same in HDR as in SDR: what is see-through, lit,
// glowing or added, also smoke over a fire that is brighter than white.
func TestHDRLooksAsSDR(t *testing.T) {
	scene := &Scene{Camera: Camera{Scale: 1}, Sprites: []Sprite{
		{Rect: Rect{0, 0, 64, 40}, Layer: -1, Color: color.NRGBA{120, 150, 200, 255}, Light: 1},
		{Rect: Rect{6, 6, 20, 20}, Color: color.NRGBA{250, 120, 20, 128}},
		{Rect: Rect{40, 10, 8, 8}, Color: color.NRGBA{40, 220, 90, 255}, Glow: 2},
	}}
	light := &Lighting{Ambient: mgl32.Vec3{.4, .4, .5}, Lights: []gfx.Light{{Position: mgl32.Vec3{20, 20, 8}, Color: mgl32.Vec3{1, .9, .7}, Intensity: 60, Range: 60}}}
	fire := gfx.FramePacket{Looks: []gfx.ParticleLook{{Blend: gfx.ParticleAdditive}, {}}, Billboards: []gfx.Billboard{
		{Position: mgl32.Vec3{0, 0, 0}, HalfSize: mgl32.Vec2{9, 9}, Color: mgl32.Vec4{1, .5, .1, 1}, Look: 1},
		{Position: mgl32.Vec3{3, 0, 0}, HalfSize: mgl32.Vec2{9, 9}, Color: mgl32.Vec4{1, .5, .1, 1}, Look: 1},
		{Position: mgl32.Vec3{-16, 0, 0}, HalfSize: mgl32.Vec2{7, 7}, Color: mgl32.Vec4{.2, .2, .2, .6}, Look: 2},
		{Position: mgl32.Vec3{2, 0, 0}, HalfSize: mgl32.Vec2{9, 9}, Color: mgl32.Vec4{1, .8, .6, 1}, Look: 1},
		{Position: mgl32.Vec3{2, 2, 0}, HalfSize: mgl32.Vec2{8, 8}, Color: mgl32.Vec4{.1, .1, .1, .6}, Look: 2, Layer: 1},
	}}
	draw := func(format gfx.TextureFormat) *image.NRGBA {
		s := newHDRStage(t, format, 200) // the paper white, which ReadView shows as 255
		s.p.Show(scene, light, Effects{Packet: &fire, X: 40, Y: 44, Layer: 3})
		if err := s.r.Render(&gfx.FramePacket{Frame: 1, Views: []gfx.View{{Width: 64, Height: 64, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, 1, .1)}}}); err != nil {
			t.Fatal(err)
		}
		img := image.NewNRGBA(image.Rect(0, 0, 64, 64))
		if err := s.r.(*render.Renderer).ReadView(0, img.Pix); err != nil {
			t.Fatal(err)
		}
		save(t, "look-"+format.String(), img)
		return img
	}
	want := draw(gfx.FormatRGBA8Unorm)
	for _, format := range hdrFormats {
		got, by := draw(format), 3
		if format == gfx.FormatRGB10A2Unorm {
			by = 6 // ten bits of PQ are coarser in dark colours
		}
		for i := range want.Pix {
			if i%4 == 3 {
				continue
			}
			if d := int(got.Pix[i]) - int(want.Pix[i]); max(d, -d) > by {
				x, y := i/4%64, i/256
				t.Fatalf("%v: pixel %d,%d is %v, in SDR %v", format, x, y, got.NRGBAAt(x, y), want.NRGBAAt(x, y))
			}
		}
	}
}

// The frame round the sprites stays as it is, also where it is brighter than
// their white. It shines through what is see-through and under what adds light.
func TestBrightFrameStays(t *testing.T) {
	for _, format := range hdrFormats {
		s := newHDRStage(t, format, 120)
		if err := s.r.(*render.Renderer).PrewarmBuiltins(); err != nil {
			t.Fatal(err)
		}
		read := func(scene *Scene, fx ...Effects) []mgl32.Vec4 {
			s.p.Show(scene, nil, fx...)
			s.frame++
			if err := s.r.Render(&gfx.FramePacket{Frame: s.frame, Views: []gfx.View{{Width: 64, Height: 64, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, 1, .1)}},
				Environment: gfx.Environment{Sky: weather.Sky{Zenith: mgl32.Vec3{1, 2, 9}, Horizon: mgl32.Vec3{40, 30, 9}, Ground: mgl32.Vec3{.1, .1, .1}}}}); err != nil {
				t.Fatal(err)
			}
			img, err := s.r.(*render.Renderer).ReadLinearView(0)
			if err != nil {
				t.Fatal(err)
			}
			return img
		}
		plain := read(&Scene{Camera: Camera{Scale: 1}})
		img := read(&Scene{Camera: Camera{Scale: 1}, Sprites: []Sprite{{Rect: Rect{0, 0, 8, 8}, Color: color.NRGBA{255, 255, 255, 255}}}})
		most := float32(0)
		for i, c := range img {
			if i%64 < 8 && i/64 < 8 {
				continue
			}
			for k := range 3 {
				most = max(most, plain[i][k]*80)
				if d := abs(c[k] - plain[i][k]); d > .02*plain[i][k]+.005 {
					t.Fatalf("%v: pixel %d,%d is %v, without the sprite %v", format, i%64, i/64, c, plain[i])
				}
			}
		}
		if most < 150 {
			t.Errorf("%v: the frame has only %v nits", format, most)
		}

		half := read(&Scene{Camera: Camera{Scale: 1}, Sprites: []Sprite{{Rect: Rect{0, 0, 64, 64}, Color: color.NRGBA{255, 255, 255, 128}}}})
		fire := gfx.FramePacket{Looks: []gfx.ParticleLook{{Blend: gfx.ParticleAdditive}}, Billboards: []gfx.Billboard{{HalfSize: mgl32.Vec2{40, 40}, Color: mgl32.Vec4{1, 1, 1, 1}, Look: 1}}}
		added := read(&Scene{Camera: Camera{Scale: 1}}, Effects{Packet: &fire, X: 32, Y: 32})
		const ui = 120. / 80
		for i, c := range plain {
			for k := range 3 {
				const a = 128. / 255
				was := 1.055*math.Pow(float64(c[k])/ui, 1/2.4) - .055
				want := ui * float32(math.Pow((a+(1-a)*was+.055)/1.055, 2.4))
				if was > .1 && abs(half[i][k]-want) > .03*want {
					t.Fatalf("%v: under half a white pixel %d,%d has %v, want %v", format, i%64, i/64, half[i][k], want)
				}
				if c[k] > ui && abs(added[i][k]-c[k]) > .02*c[k] || added[i][k] < .98*c[k]-.005 {
					t.Fatalf("%v: under a fire pixel %d,%d has %v, without it %v", format, i%64, i/64, added[i][k], c[k])
				}
			}
		}
	}
}
