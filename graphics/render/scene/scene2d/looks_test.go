package scene2d

import (
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/map2d"
	"github.com/trogonengine/trogon/graphics/render"
)

// stage draws scenes of one size and reads them back.
type stage struct {
	t     testing.TB
	r     gfx.Renderer
	p     *Pass
	w, h  int
	frame uint64
}

func newStage(t testing.TB, w, h int) *stage {
	t.Helper()
	r := newRenderer(t)
	p, err := Register(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return &stage{t: t, r: r, p: p, w: w, h: h}
}

func (s *stage) draw(name string, sc *Scene, l *Lighting) *image.NRGBA {
	s.t.Helper()
	s.p.Show(sc, l)
	s.frame++
	if err := s.r.Render(&gfx.FramePacket{Frame: s.frame, Views: []gfx.View{{Width: uint32(s.w), Height: uint32(s.h),
		View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, 2, .1)}}}); err != nil {
		s.t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, s.w, s.h))
	if err := s.r.(*render.Renderer).ReadView(0, img.Pix); err != nil {
		s.t.Fatal(err)
	}
	if dir := os.Getenv("TROGON_SCENE2D_OUT"); dir != "" {
		f, err := os.Create(filepath.Join(dir, name+".png"))
		if err != nil {
			s.t.Fatal(err)
		}
		defer f.Close()
		if err := png.Encode(f, img); err != nil {
			s.t.Fatal(err)
		}
	}
	return img
}

// sheet uploads a tileset, or a normal map with linear set.
func (s *stage) sheet(img *image.NRGBA, linear bool) gfx.TextureID {
	s.t.Helper()
	format := gfx.FormatRGBA8UnormSRGB
	if linear {
		format = gfx.FormatRGBA8Unorm
	}
	b := img.Bounds()
	id, err := s.r.(*render.Renderer).UploadTexture(&gfx.TextureData{Label: "sheet", Width: uint32(b.Dx()), Height: uint32(b.Dy()), Format: format, Mips: [][]byte{img.Pix}})
	if err != nil {
		s.t.Fatal(err)
	}
	return id
}

func tilesOf(w, h int, tiles ...func(x, y int) color.NRGBA) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, w*len(tiles), h))
	for i, f := range tiles {
		for y := range h {
			for x := range w {
				img.SetNRGBA(i*w+x, y, f(x, y))
			}
		}
	}
	return img
}

func flat(c color.NRGBA) func(x, y int) color.NRGBA {
	return func(int, int) color.NRGBA { return c }
}

func TestLitTiles(t *testing.T) {
	s := newStage(t, 64, 32)
	grey := color.NRGBA{200, 200, 200, 255}
	tex := s.sheet(tilesOf(8, 8, flat(grey), flat(color.NRGBA{100, 200, 100, 255})), false)
	m, err := map2d.New(8, 4, 8, map2d.Sheet{Tile: [2]int{8, 8}})
	if err != nil {
		t.Fatal(err)
	}
	for i := range m.Edit(0) {
		m.Edit(0)[i] = 0
	}
	m.AddLayer("Walls")
	m.Layers[1].Solid = true
	m.Set(1, map2d.Point{X: 3, Y: 1}, 1)
	m.Set(1, map2d.Point{X: 3, Y: 2}, 1)
	sc := Scene{Camera: Camera{Scale: 1}, TileMaps: []TileMap{{Map: m, Y: 32, Texture: tex, Size: image.Pt(16, 8)}}}
	tm := &sc.TileMaps[0]
	lamp := &Lighting{Unit: 8, Lights: []gfx.Light{{Shadows: true, Position: mgl32.Vec3{10, 16, 5}, Color: mgl32.Vec3{1, 1, 1}, Intensity: 1.2, Range: 20}}}
	if got := s.draw("tiles-unlit", &sc, lamp).NRGBAAt(40, 16); got != grey {
		t.Errorf("a map without Light is %v", got)
	}
	tm.Light, tm.Height = 1, 3
	img := s.draw("tiles-lit", &sc, lamp)
	near, far, shadow, wall := img.NRGBAAt(12, 16).R, img.NRGBAAt(10, 30).R, img.NRGBAAt(36, 16).R, img.NRGBAAt(26, 16).G
	if near < far+30 || far == 0 || shadow != 0 || wall == 0 {
		t.Errorf("near %d, far %d, shadow %d, on the wall %d", near, far, shadow, wall)
	}
	// A lamp with a size leaves neither full light nor full shadow at the
	// shadow's edge, and changes little elsewhere.
	hard := img
	lamp.Lights[0].Radius = 1
	img = s.draw("tiles-soft", &sc, lamp)
	if a, b := int(img.NRGBAAt(4, 4).R), int(hard.NRGBAAt(4, 4).R); a < b-6 || a > b+6 {
		t.Errorf("soft light changes an open place from %d to %d", b, a)
	}
	steps := map[uint8]bool{}
	for y := range 32 {
		steps[img.NRGBAAt(40, y).R] = true
	}
	hardSteps := map[uint8]bool{}
	for y := range 32 {
		hardSteps[hard.NRGBAAt(40, y).R] = true
	}
	if len(steps) < len(hardSteps)+2 {
		t.Errorf("the soft edge has %d values, the hard one %d", len(steps), len(hardSteps))
	}
	// A normal map turned to the lamp is brighter than one turned away.
	lamp.Lights[0].Radius, tm.Height = 0, 0
	tm.Normal = s.sheet(tilesOf(8, 8, flat(color.NRGBA{40, 128, 220, 255}), flat(color.NRGBA{216, 128, 220, 255})), true)
	img = s.draw("tiles-normal", &sc, lamp)
	if left, right := img.NRGBAAt(26, 16).B, img.NRGBAAt(42, 16).R; right == 0 || left != 0 && left > right+60 {
		t.Errorf("normals: turned away %d, turned to the lamp %d", left, right)
	}
	// The grade reaches tiles too.
	tm.Light, tm.Normal, sc.Grade.Saturation = 0, 0, -1
	if c := s.draw("tiles-grade", &sc, nil).NRGBAAt(26, 16); c.R < c.G-1 || c.G < c.B-1 || c.R != c.B {
		t.Errorf("without colour: %v", c)
	}
}

func TestGlow(t *testing.T) {
	s := newStage(t, 96, 64)
	sc := Scene{Camera: Camera{Scale: 1}, Sprites: []Sprite{
		{Rect: Rect{0, 0, 96, 64}, Layer: -1, Color: color.NRGBA{10, 10, 20, 255}},
		{Rect: Rect{44, 28, 8, 8}, Color: color.NRGBA{255, 60, 40, 255}},
	}}
	plain := s.draw("glow-off", &sc, nil)
	sc.Sprites[1].Glow = 3
	img := s.draw("glow", &sc, nil)
	at := func(m *image.NRGBA, x, y int) int { return int(m.NRGBAAt(x, y).R) }
	if near, far := at(img, 40, 32)-at(plain, 40, 32), at(img, 20, 32)-at(plain, 20, 32); near < 40 || far >= near || far < 1 {
		t.Errorf("glow beside the lamp %d, farther %d", near, far)
	}
	if a, b := at(img, 41, 32), at(img, 54, 32); a-b > 12 || b-a > 12 {
		t.Errorf("the glow leans: %d and %d", a, b)
	}
	// What covers the lamp hides its glow.
	sc.Sprites = append(sc.Sprites, Sprite{Rect: Rect{36, 20, 24, 24}, Layer: 1, Color: color.NRGBA{10, 10, 20, 255}})
	if got := at(s.draw("glow-covered", &sc, nil), 48, 32); got > 12 {
		t.Errorf("a covered lamp shows %d", got)
	}
	s.p.Set(nil)
	if s.p.glow == nil {
		t.Error("no pictures were made")
	}
}

func TestOtherGrids(t *testing.T) {
	s := newStage(t, 128, 96)
	// A diamond with a block on it, half as high as wide and twice so.
	diamond := func(c color.NRGBA) func(x, y int) color.NRGBA {
		return func(x, y int) color.NRGBA {
			if abs(float32(x)-7.5)+2*abs(float32(y-8)-3.5) > 8 {
				return color.NRGBA{}
			}
			return c
		}
	}
	red, blue := color.NRGBA{200, 40, 40, 255}, color.NRGBA{40, 40, 200, 255}
	tex := s.sheet(tilesOf(16, 16, diamond(red), flat(blue)), false)
	m, err := map2d.New(4, 4, 16, map2d.Sheet{Tile: [2]int{16, 16}})
	if err != nil {
		t.Fatal(err)
	}
	for i := range m.Edit(0) {
		m.Edit(0)[i] = 0
	}
	for _, g := range []map2d.Grid{map2d.Isometric, map2d.Hexagonal} {
		m.Grid = g
		m.Set(0, map2d.Point{X: 1, Y: 1}, 0)
		m.Set(0, map2d.Point{X: 2, Y: 2}, 1)
		m.Touch()
		sc := Scene{Camera: Camera{Scale: 1}, TileMaps: []TileMap{{Map: m, X: 20, Y: 80, Texture: tex, Size: image.Pt(32, 16)}}}
		img := s.draw([]string{"", "isometric", "hexagonal"}[g], &sc, nil)
		pixel := func(p map2d.Point, up float32) color.NRGBA {
			c := m.Centre(p)
			return img.NRGBAAt(int(20+c[0]), int(80-c[1]-up))
		}
		lift := float32(0)
		if g == map2d.Hexagonal {
			lift = -5 // the diamond is at the foot of its picture
		}
		for y := range 4 {
			for x := range 4 {
				p := map2d.Point{X: x, Y: y}
				if p == (map2d.Point{X: 2, Y: 2}) {
					continue
				}
				if c := pixel(p, lift); c != red && !(c == blue && y >= 2) {
					t.Errorf("grid %d: cell %v is %v", g, p, c)
				}
			}
		}
		// The tall tile covers the row behind it and not the one before.
		if c := pixel(map2d.Point{X: 2, Y: 2}, 6); c != blue {
			t.Errorf("grid %d: the tall tile is %v", g, c)
		}
	}
	// Off the screen nothing is drawn.
	sc := Scene{Camera: Camera{Scale: 1}, TileMaps: []TileMap{{Map: m, X: 200, Y: 80, Texture: tex, Size: image.Pt(32, 16)}}}
	s.draw("off", &sc, nil)
	if n := s.p.draws[0].count; n != 0 {
		t.Errorf("%d tiles off the screen", n)
	}
}

// TestLookPicture draws a larger scene for people to look at.
func TestLookPicture(t *testing.T) {
	if os.Getenv("TROGON_SCENE2D_OUT") == "" {
		t.Skip("set TROGON_SCENE2D_OUT to a folder")
	}
	s := newStage(t, 960, 540)
	noise := func(x, y, k int) uint8 { return uint8((x*7919 ^ y*104729 ^ k*31337 ^ x*y*17) % 14) }
	brick := func(x, y int) color.NRGBA {
		v := noise(x, y, 1)
		if y%8 == 7 || (x+y/8*8)%16 == 15 {
			return color.NRGBA{70 + v, 60 + v, 66 + v, 255}
		}
		return color.NRGBA{150 + v, 120 + v, 110 + v, 255}
	}
	floor := func(x, y int) color.NRGBA {
		v := noise(x/2, y/2, 2)
		if x == 0 || y == 0 {
			return color.NRGBA{80 + v, 84 + v, 96 + v, 255}
		}
		return color.NRGBA{120 + v, 126 + v, 140 + v, 255}
	}
	bump := func(f func(x, y int) color.NRGBA) func(x, y int) color.NRGBA {
		h := func(x, y int) float32 { return float32(f((x+16)%16, (y+16)%16).R) / 40 }
		return func(x, y int) color.NRGBA {
			n := mgl32.Vec3{h(x-1, y) - h(x+1, y), h(x, y-1) - h(x, y+1), 2}.Normalize()
			c := func(v float32) uint8 { return uint8(v*127 + 128) }
			return color.NRGBA{c(n[0]), c(n[1]), c(n[2]), 255}
		}
	}
	tex, normal := s.sheet(tilesOf(16, 16, floor, brick), false), s.sheet(tilesOf(16, 16, bump(floor), bump(brick)), true)
	m, err := map2d.New(30, 17, 1, map2d.Sheet{Tile: [2]int{16, 16}})
	if err != nil {
		t.Fatal(err)
	}
	for i := range m.Edit(0) {
		m.Edit(0)[i] = 0
	}
	m.AddLayer("Walls")
	m.Layers[1].Solid = true
	for x := range 30 {
		for y := range 17 {
			if x == 0 || y == 0 || x == 29 || y == 16 || x == 14 && y > 6 || y == 7 && x > 20 || x%7 == 3 && y%6 == 4 {
				m.Set(1, map2d.Point{X: x, Y: y}, 1)
			}
		}
	}
	sc := Scene{Camera: Camera{Scale: 32}, TileMaps: []TileMap{{Map: m, Y: 17, Texture: tex, Normal: normal, Size: image.Pt(32, 16), Light: 1, Shine: .1, Height: .7, Layer: -1}}}
	light := &Lighting{Ambient: mgl32.Vec3{.05, .06, .1}}
	for _, l := range []struct {
		x, y float32
		c    color.NRGBA
	}{{7.5, 5.5, color.NRGBA{255, 170, 70, 255}}, {20, 4, color.NRGBA{80, 190, 255, 255}}, {24.5, 13.5, color.NRGBA{255, 70, 160, 255}}} {
		sc.Sprites = append(sc.Sprites, Sprite{Rect: Rect{l.x - .25, l.y - .25, .5, .5}, Color: l.c, Glow: 3})
		light.Lights = append(light.Lights, gfx.Light{Shadows: true, Position: mgl32.Vec3{l.x, l.y, 1.2}, Intensity: 5, Range: 14, Radius: .35,
			Color: mgl32.Vec3{float32(math.Pow(float64(l.c.R)/255, 2.2)), float32(math.Pow(float64(l.c.G)/255, 2.2)), float32(math.Pow(float64(l.c.B)/255, 2.2))}})
	}
	s.draw("look", &sc, light)
	// The same cave as it looked without the new light.
	sc.TileMaps[0].Light, sc.TileMaps[0].Height = 0, 0
	for i := range sc.Sprites {
		sc.Sprites[i].Glow = 0
	}
	s.draw("look-before", &sc, light)
}
