package scene2d

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
)

// The view the GPU tests draw: small, because the software backend is slow.
const viewW, viewH = 96, 64

func TestFit(t *testing.T) {
	for _, c := range []struct {
		integer bool
		want    Camera
	}{
		{true, Camera{Scale: 2, OffsetX: 8, OffsetY: 8}},
		{false, Camera{Scale: 2.4, OffsetX: 0, OffsetY: 3.2}},
	} {
		got := Fit(SampleWidth, SampleHeight, viewW, viewH, c.integer)
		if got.Scale != c.want.Scale || abs(got.OffsetX-c.want.OffsetX) > 1e-4 || abs(got.OffsetY-c.want.OffsetY) > 1e-4 {
			t.Errorf("integer %v: got %+v, want %+v", c.integer, got, c.want)
		}
	}
	if got := Fit(SampleWidth, SampleHeight, 20, 10, true); got.Scale != 1 {
		t.Errorf("integer scale below 1: %+v", got)
	}
	// Touching sprites touch on screen at a fractional scale: the shared
	// edge rounds once.
	cam := Camera{Scale: 2.4, OffsetY: 3.2}
	a, b := cam.Pixels(Rect{0, 0, 3, 1}), cam.Pixels(Rect{3, 0, 3, 1})
	if a.Max.X != b.Min.X || a.Dx() != 7 || b.Dx() != 7 {
		t.Errorf("shared edge: %v %v", a, b)
	}
}

func TestKey(t *testing.T) {
	if Key(gfx.FormatRGBA8Unorm).Features != 0 || Key(gfx.FormatBGRA8UnormSRGB).Features != 1 {
		t.Error("LINEAR_OUT must be set exactly for sRGB outputs")
	}
}

func TestHitAndOrder(t *testing.T) {
	s := Scene{Width: SampleWidth, Height: SampleHeight, Sprites: SampleSprites()}
	s.Fit(viewW, viewH, true)
	at := func(x, y float32) string { // world point to the sprite hit there
		t.Helper()
		if i := s.Hit(s.Camera.OffsetX+x*s.Camera.Scale, s.Camera.OffsetY+y*s.Camera.Scale); i >= 0 {
			return s.Sprites[i].Name
		}
		return ""
	}
	for _, c := range []struct {
		x, y float32
		want string
	}{
		{5, 6, "red"}, {12, 10, "green"}, // green is later in the same layer
		{8, 12, "red"}, {8, 17, "blue"}, // blue is a layer below
		{25, 15, ""}, {1, 1, "frame-top"}, {31, 5, "marker"},
	} {
		if got := at(c.x+.25, c.y+.25); got != c.want {
			t.Errorf("hit at %v,%v: %q, want %q", c.x, c.y, got, c.want)
		}
	}
	// Order: by layer, then by index.
	names := []string{}
	for _, i := range s.Order() {
		names = append(names, s.Sprites[i].Name)
	}
	if want := "frame-top frame-bottom blue red green marker"; strings.Join(names, " ") != want {
		t.Errorf("order %q, want %q", strings.Join(names, " "), want)
	}
	// A press raises the sprite over the movable ones, not over the marker.
	press := func(x, y float32) {
		s.Apply(core.InputEvent{Kind: core.InputPointer, X: s.Camera.OffsetX + x*s.Camera.Scale, Y: s.Camera.OffsetY + y*s.Camera.Scale})
		s.Apply(core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse})
		s.Apply(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceMouse})
	}
	press(8.5, 17.5)
	if at(8.25, 12.25) != "blue" || at(12.25, 13.25) != "blue" {
		t.Errorf("blue not raised: layer %d", s.Sprites[4].Layer)
	}
	blue := s.Sprites[4]
	press(8.5, 17.5) // already on top: no change
	if s.Sprites[4] != blue {
		t.Errorf("raised again: %+v", s.Sprites[4])
	}
	// However often, and where the next layer is a fixed sprite's.
	s.Sprites[5].Layer, s.Sprites[5].Rect = 1, Rect{11, 10, 2, 2}
	for i := range 6 {
		for _, c := range []struct {
			x, y float32
			want string
		}{{5, 6, "red"}, {18, 15, "green"}} {
			press(c.x, c.y)
			if at(13.5, 9.5) != c.want || at(12, 11) != "marker" {
				t.Fatalf("press %d on %s: %s is on top of the others, and %s of the marker", i, c.want, at(13.5, 9.5), at(12, 11))
			}
		}
	}
	press(1, 1) // fixed: neither raised nor dragged
	if s.Sprites[0].Layer != -1 || s.Dragging() != -1 {
		t.Error("fixed sprite picked")
	}
	press(36, 22.5) // nothing movable there
	if s.Dragging() != -1 {
		t.Error("drag without a sprite")
	}
}

// A game may change the sprites during a drag, as when it takes a coin that
// the player holds.
func TestDragWhileSpritesChange(t *testing.T) {
	start := func(name string) *Scene {
		s := &Scene{Camera: Camera{Scale: 1}, Sprites: []Sprite{{Name: "ground", Rect: Rect{0, 0, 4, 4}, Fixed: true},
			{Name: name, Rect: Rect{10, 10, 10, 10}}, {Name: "wall", Rect: Rect{40, 40, 4, 4}, Fixed: true}}}
		s.Apply(core.InputEvent{Kind: core.InputPointer, X: 15, Y: 15})
		s.Apply(core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse})
		if s.Dragging() != 1 {
			t.Fatalf("dragging %d", s.Dragging())
		}
		return s
	}
	move := func(s *Scene) { s.Apply(core.InputEvent{Kind: core.InputPointer, X: 20, Y: 15}) }

	s := start("")
	s.Sprites = s.Sprites[:1]
	if move(s); s.Dragging() != -1 || s.Sprites[0].Rect.X != 0 {
		t.Errorf("the held sprite is gone: dragging %d, %+v", s.Dragging(), s.Sprites)
	}
	s = start("coin")
	s.Sprites = append(s.Sprites[:1], s.Sprites[2])
	if move(s); s.Dragging() != -1 || s.Sprites[1].Rect.X != 40 {
		t.Errorf("another one is in its place: dragging %d, %+v", s.Dragging(), s.Sprites)
	}
	s = start("coin")
	s.Sprites = s.Sprites[1:]
	if move(s); s.Dragging() != 0 || s.Sprites[0].Rect.X != 15 || s.Sprites[1].Rect.X != 40 {
		t.Errorf("an earlier one is gone: dragging %d, %+v", s.Dragging(), s.Sprites)
	}
	// Without names the game says where the sprite is now.
	s = start("")
	s.Sprites = s.Sprites[1:]
	s.SetDragging(0)
	if move(s); s.Dragging() != 0 || s.Sprites[0].Rect.X != 15 {
		t.Errorf("told of the new place: dragging %d, %+v", s.Dragging(), s.Sprites)
	}
	if s.SetDragging(-1); s.Dragging() != -1 {
		t.Error("the drag did not end")
	}
	if s.SetDragging(0); s.Dragging() != -1 {
		t.Error("a drag began without a press")
	}
}

// TestSample draws the sample on the software backend and checks every
// pixel against the hit test: a pixel a sprite is hit on shows exactly
// that sprite's colour, and every other pixel is what the view shows
// without the overlay. It covers integer and fractional scaling, draw
// order, a drag driven by input events, and the overlay on the 3D scene.
func TestSample(t *testing.T) {
	r := newRenderer(t)
	s, err := NewSample(r)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Pass.Close()
	if err := r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	// The sRGB variant is what a window's swapchain format uses.
	if err := s.Pass.Prewarm(gfx.FormatRGBA8Unorm, gfx.FormatRGBA8UnormSRGB); err != nil {
		t.Fatal(err)
	}
	var frame uint64
	draw := func(overlay bool) *image.NRGBA {
		t.Helper()
		var p gfx.FramePacket
		frame++
		p.Frame = frame
		s.Frame(&p, viewW, viewH, gfx.TargetOffscreen)
		if !overlay {
			s.Pass.Set(nil)
		}
		if err := r.Render(&p); err != nil {
			t.Fatal(err)
		}
		img := image.NewNRGBA(image.Rect(0, 0, viewW, viewH))
		if err := r.ReadView(0, img.Pix); err != nil {
			t.Fatal(err)
		}
		return img
	}
	check := func(name string, img, under *image.NRGBA) {
		t.Helper()
		bad := 0
		for y := range viewH {
			for x := range viewW {
				want := under.NRGBAAt(x, y)
				if i := s.Scene.Hit(float32(x)+.5, float32(y)+.5); i >= 0 {
					want = s.Scene.Sprites[i].Color
				}
				if got := img.NRGBAAt(x, y); got != want {
					if bad++; bad <= 5 {
						t.Errorf("%s: pixel %d,%d is %v, want %v", name, x, y, got, want)
					}
				}
			}
		}
		if bad > 0 {
			t.Errorf("%s: %d pixels differ", name, bad)
		}
		save(t, name, img)
	}

	// Integer scaling: every world unit is two pixels.
	s.Integer = true
	under := draw(false)
	check("integer", draw(true), under)
	for _, sp := range s.Scene.Sprites {
		if r := s.Scene.Camera.Pixels(sp.Rect); r.Dx() != int(2*sp.Rect.W) || r.Dy() != int(2*sp.Rect.H) {
			t.Errorf("integer: %s is %v", sp.Name, r)
		}
	}

	// A drag from the same events a window delivers: press on blue (under
	// red), move 8 by 6 pixels, release. Blue comes to the top and moves
	// by exactly the pointer's motion.
	blue := &s.Scene.Sprites[4]
	before := s.Scene.Camera.Pixels(blue.Rect)
	x, y := float32(before.Min.X)+1.5, float32(before.Max.Y)-1.5
	s.Apply(
		core.InputEvent{Kind: core.InputPointer, X: x, Y: y},
		core.InputEvent{Kind: core.InputPress, Device: core.DeviceMouse},
		core.InputEvent{Kind: core.InputPointer, X: x + 3, Y: y + 1},
		core.InputEvent{Kind: core.InputPointer, X: x + 8, Y: y + 6},
		core.InputEvent{Kind: core.InputRelease, Device: core.DeviceMouse},
		core.InputEvent{Kind: core.InputPointer, X: 0, Y: 0},
	)
	if got := s.Scene.Camera.Pixels(blue.Rect); got != before.Add(image.Pt(8, 6)) {
		t.Errorf("drag: blue at %v, want %v", got, before.Add(image.Pt(8, 6)))
	}
	dragged := draw(true)
	check("drag", dragged, under)
	if c := dragged.NRGBAAt(before.Min.X+9, before.Min.Y+7); c != blue.Color {
		t.Errorf("drag: blue not over green: %v", c)
	}

	// Fractional scaling fills the width: 2.4 pixels a unit.
	s.Integer = false
	under = draw(false)
	check("fractional", draw(true), under)
	if s.Scene.Camera.Scale != 2.4 {
		t.Errorf("fractional scale %v", s.Scene.Camera.Scale)
	}

	// Over the 3D scene: sprite pixels are exact and the 3D scene shows
	// round them, the same as without the overlay.
	s.Over3D = true
	under = draw(false)
	check("over3d", draw(true), under)
	if distinct(under) < 50 {
		t.Errorf("over3d: the 3D scene drew only %d colours", distinct(under))
	}
}

func newRenderer(t testing.TB) *render.Renderer { return newRendererWith(t, render.Config{}) }

func newRendererWith(t testing.TB, cfg render.Config) *render.Renderer {
	t.Helper()
	backend := gfx.Backend(os.Getenv("GOD3_GFX_BACKEND"))
	if backend == "" {
		backend = gfx.BackendSoftware
	}
	dev, err := wgpu.Open(wgpu.Config{Backend: backend})
	if err != nil {
		t.Fatal(err)
	}
	cfg.ShadowSize, cfg.ProbeSize, cfg.TargetBucket = 64, 16, 32
	cfg.Logger = slog.New(slog.NewTextHandler(new(bytes.Buffer), nil))
	r, err := render.New(dev, cfg)
	if err != nil {
		dev.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Error(err)
		}
		if err := dev.Close(); err != nil {
			t.Error(err)
		}
	})
	return r
}

// save writes img when TROGON_SCENE2D_OUT names a directory.
func save(t *testing.T, name string, img *image.NRGBA) {
	dir := os.Getenv("TROGON_SCENE2D_OUT")
	if dir == "" {
		return
	}
	if err := writePNG(filepath.Join(dir, name+".png"), img); err != nil {
		t.Log(err)
	}
}

func distinct(img *image.NRGBA) int {
	seen := map[color.NRGBA]bool{}
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			seen[img.NRGBAAt(x, y)] = true
		}
	}
	return len(seen)
}

func writePNG(name string, img image.Image) error {
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return err
	}
	return os.WriteFile(name, b.Bytes(), 0o644)
}

// The first view that a frame encodes is often not view 0: a camera picture
// comes before the view that shows it, and a collapsed view is left out.
func TestViewZeroNotFirst(t *testing.T) {
	view := func(w, h uint32) gfx.View {
		return gfx.View{Width: w, Height: h, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, 1, .1)}
	}
	t.Run("texture view", func(t *testing.T) {
		s := newStage(t, 64, 64)
		feed, err := s.r.(*render.Renderer).CreateViewTexture("feed", 32, 32)
		if err != nil {
			t.Fatal(err)
		}
		camera := view(0, 0)
		camera.Target, camera.Texture = gfx.TargetTexture, feed
		for range 3 {
			s.p.Show(&Scene{Camera: Camera{Scale: 1}, Sprites: []Sprite{{Rect: Rect{0, 0, 32, 32}, Color: yellow}}}, nil)
			if err := s.r.Render(&gfx.FramePacket{Views: []gfx.View{view(64, 64), camera}}); err != nil {
				t.Fatal(err)
			}
		}
	})
	t.Run("collapsed view", func(t *testing.T) {
		s := newStage(t, 64, 64)
		white := image.NewNRGBA(image.Rect(0, 0, 16, 16))
		for i := range white.Pix {
			white.Pix[i] = 255
		}
		sc := &Scene{Camera: Camera{Scale: 4}, Sprites: []Sprite{{Rect: Rect{0, 0, 4, 4}, Layer: 1, Color: tileRGB[0], Light: 1}},
			TileMaps: []TileMap{{Map: tileWorld(t), X: -2, Y: 9, Texture: s.sheet(white, false), Size: image.Pt(4, 4)}}}
		img, most := image.NewNRGBA(image.Rect(0, 0, 64, 64)), 0
		for i, light := range []float32{.1, .7, .7, .7, .7, .7, .7, .7} {
			s.p.Show(sc, &Lighting{Ambient: mgl32.Vec3{light, light, light}})
			if err := s.r.Render(&gfx.FramePacket{Views: []gfx.View{view(0, 0), view(64, 64)}}); err != nil {
				t.Fatal(err)
			}
			if err := s.r.ReadView(1, img.Pix); err != nil {
				t.Fatal(err)
			}
			if c := img.NRGBAAt(8, 8); (c.R > 200) != (i > 0) {
				t.Errorf("frame %d: the sprite is %v under a light of %v", i, c, light)
			}
			if i == 0 {
				most = s.p.tileBuf.cap
			}
		}
		if s.p.tileBuf.cap != most {
			t.Errorf("the tile buffer grew from %d to %d tiles", most, s.p.tileBuf.cap)
		}
	})
}
