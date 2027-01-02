package worldui

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/testscene"
)

// The view the GPU tests draw: small, because the software backend is slow.
const viewW, viewH = 64, 48

var (
	background = color.RGBA{30, 40, 70, 255}
	colors     = map[string]color.RGBA{"a": {230, 60, 40, 255}, "b": {40, 200, 90, 255}}
)

// buttons are the two controls of a screen of 24 by 16 units.
var buttons = map[string]image.Rectangle{"a": image.Rect(2, 3, 10, 11), "b": image.Rect(14, 5, 22, 14)}

// show paints the screen at scale pixels per unit, each control flat in its
// colour: a texel belongs to a control when its centre is inside it.
func show(t *testing.T, pl *Panel, scale float64) {
	t.Helper()
	hit := func(x, y float64) string {
		for id, r := range buttons {
			if x >= float64(r.Min.X)*scale && x < float64(r.Max.X)*scale && y >= float64(r.Min.Y)*scale && y < float64(r.Max.Y)*scale {
				return id
			}
		}
		return ""
	}
	img := image.NewRGBA(image.Rect(0, 0, int(24*scale), int(16*scale)))
	for y := range img.Rect.Dy() {
		for x := range img.Rect.Dx() {
			c, ok := colors[hit(float64(x)+.5, float64(y)+.5)]
			if !ok {
				c = background
			}
			img.SetRGBA(x, y, c)
		}
	}
	if err := pl.Show(img, hit); err != nil {
		t.Fatal(err)
	}
}

// colorFor is what a pixel shows according to the hit test.
func colorFor(h Hit) color.NRGBA {
	c := background
	if h.Control != "" {
		c = colors[h.Control]
	}
	return color.NRGBA{c.R, c.G, c.B, c.A}
}

func view() gfx.View {
	return gfx.View{Width: viewW, Height: viewH,
		View:  mgl32.LookAtV(mgl32.Vec3{}, mgl32.Vec3{0, 0, -1}, mgl32.Vec3{0, 1, 0}),
		Proj:  gfx.PerspectiveReverseZ(mgl32.DegToRad(45), float32(viewW)/viewH, 0.1),
		Clear: gfx.Color{R: 0.02, G: 0.02, B: 0.02, A: 1}}
}

type fixture struct {
	t     *testing.T
	r     *render.Renderer
	pass  *Pass
	frame uint64
	cube  gfx.MeshID
	inst  []gfx.Instance
	lens  gfx.Lens
}

func newFixture(t *testing.T) *fixture { return newFixtureWith(t, render.Config{}) }

func newFixtureWith(t *testing.T, cfg render.Config) *fixture {
	r := newRenderer(t, cfg)
	p, err := Register(r)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	if err := r.PrewarmBuiltins(); err != nil {
		t.Fatal(err)
	}
	// The sRGB variant is what a window's swapchain format uses.
	if err := p.Prewarm(gfx.FormatRGBA8Unorm, gfx.FormatRGBA8UnormSRGB, gfx.FormatRGBA16Float, gfx.FormatRGB10A2Unorm); err != nil {
		t.Fatal(err)
	}
	cube, err := r.CreateMesh(shapes.CubeMesh())
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, r: r, pass: p, cube: cube}
}

func (f *fixture) draw() *image.NRGBA {
	f.t.Helper()
	f.frame++
	v := view()
	v.Lens = f.lens
	p := gfx.FramePacket{Frame: f.frame, Views: []gfx.View{v}, Instances: f.inst, Sun: testscene.Sun()}
	if err := f.r.Render(&p); err != nil {
		f.t.Fatal(err)
	}
	img := image.NewNRGBA(image.Rect(0, 0, viewW, viewH))
	if err := f.r.ReadView(0, img.Pix); err != nil {
		f.t.Fatal(err)
	}
	return img
}

// pick probes the scene depth under (x, y) in a drawn frame and picks
// there, as a game does on a press or release.
func (f *fixture) pick(x, y float32) Hit {
	f.t.Helper()
	f.pass.SetProbe(0, x, y)
	f.draw()
	d, err := f.pass.ProbeDepth()
	if err != nil {
		f.t.Fatal(err)
	}
	v := view()
	return f.pass.Pick(&v, x, y, d)
}

// ambiguous says a pixel's centre is too close to a texel or panel edge
// for float rounding on the GPU and here to agree on which side it is.
func ambiguous(pl *Panel, x, y int) bool {
	v := view()
	c, _ := pl.coords(&v, float32(x)+.5, float32(y)+.5)
	near := func(s float64) bool { return math.Abs(s-math.Round(s)) < 2e-3 }
	return near(c.u*float64(pl.w)) || near(c.v*float64(pl.h)) ||
		math.Abs(math.Abs(c.a)-1) < 1e-3 || math.Abs(math.Abs(c.b)-1) < 1e-3
}

// TestHitAreasMatchPixels draws the panel at several sizes, distances and
// angles and checks every pixel against the hit test: a pixel the pointer
// hits a control on shows that control's colour, a pixel on the panel
// outside the controls shows the background, and every other pixel is
// what the view shows without the panel.
func TestHitAreasMatchPixels(t *testing.T) {
	f := newFixture(t)
	pl := f.pass.NewPanel()
	under := f.draw()
	rot := func(deg float32, v mgl32.Vec3) mgl32.Vec3 {
		return mgl32.HomogRotate3DY(mgl32.DegToRad(deg)).Mul4x1(v.Vec4(0)).Vec3()
	}
	for _, c := range []struct {
		name              string
		scale             float64
		center, right, up mgl32.Vec3
	}{
		{"near", 1, mgl32.Vec3{0, 0, -3}, mgl32.Vec3{1.2, 0, 0}, mgl32.Vec3{0, .8, 0}},
		{"far", 1, mgl32.Vec3{.3, .2, -7}, mgl32.Vec3{1.2, 0, 0}, mgl32.Vec3{0, .8, 0}},
		{"angled-hidpi", 1.5, mgl32.Vec3{-.1, 0, -3}, rot(40, mgl32.Vec3{1.2, 0, 0}), mgl32.Vec3{0, .78, .15}},
		{"stretched", 2, mgl32.Vec3{0, -.2, -4}, mgl32.Vec3{1.8, 0, 0}, mgl32.Vec3{0, .5, 0}},
		{"overflow", 1, mgl32.Vec3{-.3, .1, -1.4}, mgl32.Vec3{1.2, 0, 0}, mgl32.Vec3{0, .8, 0}},
		{"back", 1, mgl32.Vec3{0, 0, -3}, mgl32.Vec3{-1.2, 0, 0}, mgl32.Vec3{0, .75, -.28}},
	} {
		show(t, pl, c.scale)
		pl.Center, pl.Right, pl.Up = c.center, c.right, c.up
		img := f.draw()
		save(t, c.name, img)
		v := view()
		bad, skipped, panel := 0, 0, 0
		count := map[string]int{}
		for y := range viewH {
			for x := range viewW {
				if ambiguous(pl, x, y) {
					skipped++
					continue
				}
				h := f.pass.Pick(&v, float32(x)+.5, float32(y)+.5, 0)
				want := under.NRGBAAt(x, y)
				if h.Panel != nil {
					want = colorFor(h)
					panel++
					count[h.Control]++
				}
				if got := img.NRGBAAt(x, y); got != want {
					if bad++; bad <= 5 {
						t.Errorf("%s: pixel %d,%d is %v, want %v (hit %+v)", c.name, x, y, got, want, h)
					}
				}
			}
		}
		if bad > 0 {
			t.Errorf("%s: %d pixels differ", c.name, bad)
		}
		t.Logf("%s: %d panel pixels, %d skipped, controls %v", c.name, panel, skipped, count)
		if count["a"] < 4 || count["b"] < 4 || skipped*10 > panel {
			t.Errorf("%s: %d panel pixels, %d skipped near edges, control pixels %v", c.name, panel, skipped, count)
		}
	}
	// Hidden, the panel draws nothing and nothing hits it.
	pl.Hidden = true
	if img := f.draw(); !bytes.Equal(img.Pix, under.Pix) {
		t.Error("hidden panel drawn")
	}
	v := view()
	if h := f.pass.Pick(&v, viewW/2, viewH/2, 0); h.Panel != nil {
		t.Errorf("hidden panel hit: %+v", h)
	}
}

// center returns a pixel well inside control id, by the hit test.
func center(t *testing.T, pass *Pass, id string) (float32, float32) {
	t.Helper()
	v := view()
	var sx, sy, n float32
	for y := range viewH {
		for x := range viewW {
			if h := pass.Pick(&v, float32(x)+.5, float32(y)+.5, 0); h.Control == id {
				sx, sy, n = sx+float32(x)+.5, sy+float32(y)+.5, n+1
			}
		}
	}
	if n == 0 {
		t.Fatalf("control %s not on screen", id)
	}
	return sx / n, sy / n
}

// TestActivateOnceAndOcclusion clicks the controls through the depth probe
// of drawn frames. A visible control activates exactly once per click; a
// control behind a cube is not drawn and does not activate.
func TestActivateOnceAndOcclusion(t *testing.T) {
	f := newFixture(t)
	pl := f.pass.NewPanel()
	show(t, pl, 1)
	pl.Center, pl.Right, pl.Up = mgl32.Vec3{0, 0, -3}, mgl32.Vec3{1.2, 0, 0}, mgl32.Vec3{0, .8, 0}
	ax, ay := center(t, f.pass, "a")
	bx, by := center(t, f.pass, "b")

	if _, err := f.pass.ProbeDepth(); err == nil {
		t.Error("depth read before a frame probed it")
	}
	// Nothing in front: the probe reads the cleared far depth.
	if h := f.pick(ax, ay); h.Control != "a" || h.Occluded {
		t.Fatalf("visible control: %+v", h)
	}

	var c Clicker
	var events []string
	click := func(press, release Hit, repeats int) {
		for range 1 + repeats {
			c.Press(press) // a held button's repeats change nothing
		}
		for range 1 + repeats {
			if id := c.Release(release); id != "" {
				events = append(events, id)
			}
		}
	}
	a, b := f.pick(ax, ay), f.pick(bx, by)
	click(a, a, 3)
	if len(events) != 1 || events[0] != "a" {
		t.Fatalf("one click on a: %v", events)
	}
	if p, id := c.Pressed(); p != nil || id != "" {
		t.Errorf("still pressed after release: %v", id)
	}
	click(a, b, 0) // dragged off before releasing
	off := f.pick(1, 1)
	click(off, a, 0) // pressed outside the panel
	if off.Panel != nil || len(events) != 1 {
		t.Fatalf("clicks that leave a control activated: %v (off %+v)", events, off)
	}
	c.Press(b)
	c.Cancel()
	if c.Release(b) != "" {
		t.Error("cancelled click activated")
	}
	click(b, b, 1)
	if len(events) != 2 || events[1] != "b" {
		t.Fatalf("one click on b: %v", events)
	}

	// A cube between the camera and b. Its front face is 1.25 m away.
	world := func(px, py float64) mgl32.Vec3 { // a panel texel to the world
		return pl.Center.Add(pl.Right.Mul(float32(px/12 - 1))).Add(pl.Up.Mul(float32(1 - py/8)))
	}
	target := world(18, 9.5).Mul(.5)
	cube := []gfx.Instance{{Mesh: f.cube, Color: mgl32.Vec4{.9, .9, .2, 1},
		Transform: mgl32.Translate3D(target[0], target[1], target[2]).Mul4(mgl32.Scale3D(.25, .25, .25))}}
	pl.Hidden = true
	empty := f.draw()
	f.inst = cube
	cubeOnly := f.draw()
	pl.Hidden = false
	img := f.draw()
	save(t, "occluded", img)

	v := view()
	bad, hidden := 0, map[string]int{}
	for y := range viewH {
		for x := range viewW {
			if ambiguous(pl, x, y) {
				continue
			}
			h := f.pass.Pick(&v, float32(x)+.5, float32(y)+.5, 0)
			got := img.NRGBAAt(x, y)
			switch {
			case h.Panel == nil:
				if got != cubeOnly.NRGBAAt(x, y) {
					bad++
				}
			case got == colorFor(h):
			case got == cubeOnly.NRGBAAt(x, y) && got != empty.NRGBAAt(x, y):
				hidden[h.Control]++ // the cube is drawn over the panel
			default:
				bad++
				if bad <= 5 {
					t.Errorf("pixel %d,%d is %v, want panel %v or cube %v", x, y, got, colorFor(h), cubeOnly.NRGBAAt(x, y))
				}
			}
		}
	}
	t.Logf("hidden %v", hidden)
	if bad > 0 || hidden["b"] == 0 || hidden["a"] != 0 {
		t.Errorf("occluded drawing: %d bad pixels, hidden %v", bad, hidden)
	}

	hb := f.pick(bx, by)
	d, err := f.pass.ProbeDepth()
	if err != nil {
		t.Fatal(err)
	}
	// Reverse-Z with an infinite far plane: depth is near / distance.
	if want := float32(.1 / (-target[2] - .25)); math.Abs(float64(d-want)) > 1e-5 {
		t.Errorf("probed depth %v, want %v", d, want)
	}
	if hb.Panel != pl || !hb.Occluded || hb.Control != "" || hb.Depth >= d {
		t.Errorf("occluded control: %+v", hb)
	}
	click(hb, hb, 2)
	ha := f.pick(ax, ay)
	click(ha, ha, 2)
	if len(events) != 3 || events[2] != "a" {
		t.Errorf("after occlusion: %v, want only a third click on a", events)
	}
}

// White of a panel has the UI luminance of an HDR display, and grey the part of
// it that its sRGB value says.
func TestPanelLuminance(t *testing.T) {
	for _, format := range []gfx.TextureFormat{gfx.FormatRGBA16Float, gfx.FormatRGB10A2Unorm} {
		t.Run(format.String(), func(t *testing.T) {
			f := newFixtureWith(t, render.Config{ColorFormat: format, Display: render.Display{PaperWhite: 200, Peak: 1000, UI: 120}})
			pl := f.pass.NewPanel()
			pl.Center, pl.Right, pl.Up = mgl32.Vec3{0, 0, -1}, mgl32.Vec3{2, 0, 0}, mgl32.Vec3{0, 2, 0}
			for value, nits := range map[uint8]float32{255: 120, 188: 60.4} {
				img := image.NewRGBA(image.Rect(0, 0, 1, 1))
				img.SetRGBA(0, 0, color.RGBA{value, value, value, 255})
				if err := pl.Show(img, nil); err != nil {
					t.Fatal(err)
				}
				f.draw()
				view, err := f.r.ReadLinearView(0)
				if err != nil {
					t.Fatal(err)
				}
				got := view[viewH/2*viewW+viewW/2].Mul(80)
				for c := range 3 {
					if mgl32.Abs(got[c]-nits) > .03*nits {
						t.Fatalf("a panel of %d has %v nits, want %v", value, got, nits)
					}
				}
			}
		})
	}
}

// Temporal anti-aliasing moves the camera by a part of a pixel in each frame.
// A panel is drawn after it, so it must stand still, alone and close to a wall
// that is seen at a flat angle. The pixels that show it are those that the
// pointer hits.
func TestPanelStandsStill(t *testing.T) {
	f := newFixtureWith(t, render.Config{AntiAliasing: render.AATemporal})
	pl := f.pass.NewPanel()
	show(t, pl, 1)
	// The wall's face goes away from the camera at 8 degrees.
	turn := mgl32.HomogRotate3DY(mgl32.DegToRad(82))
	face := mgl32.Vec3{-.6, 0, -3}
	normal := turn.Mul4x1(mgl32.Vec4{0, 0, 1, 0}).Vec3()
	wall := mgl32.Translate3D(face[0], face[1], face[2]).Mul4(turn).Mul4(mgl32.Translate3D(0, 0, -.1)).Mul4(mgl32.Scale3D(1.5, 1.5, .1))
	for _, tt := range []struct {
		name              string
		center, right, up mgl32.Vec3
		scene             []gfx.Instance
	}{
		{"alone", mgl32.Vec3{.02, .01, -3}, mgl32.Vec3{1.1, .1, 0}, mgl32.Vec3{-.1, .73, 0}, nil},
		{"on a wall", face.Add(normal.Mul(.01)), turn.Mul4x1(mgl32.Vec4{1.2, 0, 0, 0}).Vec3(), mgl32.Vec3{0, .7, 0},
			[]gfx.Instance{{Mesh: f.cube, Transform: wall, Color: mgl32.Vec4{1, 1, 1, 1}}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pl.Center, pl.Right, pl.Up, f.inst = tt.center, tt.right, tt.up, tt.scene
			f.draw()
			v := view()
			for frame := range 9 {
				img := f.draw()
				if frame == 0 {
					save(t, tt.name, img)
				}
				n := 0
				for y := range viewH {
					for x := range viewW {
						h := f.pass.Pick(&v, float32(x)+.5, float32(y)+.5, 0)
						if h.Panel == nil || ambiguous(pl, x, y) {
							continue
						}
						n++
						if got, want := img.NRGBAAt(x, y), colorFor(h); got != want {
							t.Fatalf("frame %d: pixel %d,%d is %v, want %v", frame, x, y, got, want)
						}
					}
				}
				if n < 60 {
					t.Fatalf("the panel has only %d pixels", n)
				}
			}
		})
	}
}

func TestShowAndKeys(t *testing.T) {
	for format, want := range map[gfx.TextureFormat]uint32{gfx.FormatRGBA8Unorm: 0, gfx.FormatBGRA8UnormSRGB: 1, gfx.FormatRGBA16Float: 1, gfx.FormatRGB10A2Unorm: 1} {
		if got := PanelKey(format).Features; got != want {
			t.Errorf("features of %v are %d, want LINEAR_OUT for sRGB and HDR outputs only", format, got)
		}
	}
	f := newFixture(t)
	pl := f.pass.NewPanel()
	if err := pl.Show(nil, nil); err == nil {
		t.Error("nil image accepted")
	}
	if err := pl.Show(image.NewRGBA(image.Rectangle{}), nil); err == nil {
		t.Error("empty image accepted")
	}
	v := view()
	pl.Center, pl.Right, pl.Up = mgl32.Vec3{0, 0, -3}, mgl32.Vec3{1.2, 0, 0}, mgl32.Vec3{0, .8, 0}
	if h := f.pass.Pick(&v, viewW/2, viewH/2, 0); h.Panel != nil {
		t.Error("panel hit before it was shown")
	}
	show(t, pl, 1)
	if h := f.pass.Pick(&v, viewW/2, viewH/2, 0); h.Panel != pl {
		t.Errorf("shown panel not hit: %+v", h)
	}
	// A picture without controls still takes the pointer.
	picture := image.NewRGBA(image.Rect(0, 0, 24, 16))
	draw.Draw(picture, picture.Rect, image.NewUniform(background), image.Point{}, draw.Src)
	if err := pl.Show(picture, nil); err != nil {
		t.Fatal(err)
	}
	if h := f.pass.Pick(&v, viewW/2, viewH/2, 0); h.Panel != pl || h.Control != "" {
		t.Errorf("a picture: %+v", h)
	}
	show(t, pl, 1)
	// Between the camera and the near plane: clipped and not hit.
	pl.Center = mgl32.Vec3{0, 0, -.05}
	if h := f.pass.Pick(&v, viewW/2, viewH/2, 0); h.Panel != nil {
		t.Errorf("near-clipped panel hit: %+v", h)
	}
	// Behind the camera: not hit.
	pl.Center = mgl32.Vec3{0, 0, 3}
	if h := f.pass.Pick(&v, viewW/2, viewH/2, 0); h.Panel != nil {
		t.Errorf("panel behind the camera hit: %+v", h)
	}
	// A nearer panel covers a farther one, in drawing and in picking.
	pl.Center = mgl32.Vec3{0, 0, -3}
	front := f.pass.NewPanel()
	show(t, front, 2) // a larger image: Show makes a new texture
	show(t, front, 1) // and back
	front.Center, front.Right, front.Up = mgl32.Vec3{.3, 0, -2}, mgl32.Vec3{.4, 0, 0}, mgl32.Vec3{0, .3, 0}
	img := f.draw()
	x, y := center(t, f.pass, "b")
	if h := f.pass.Pick(&v, x, y, 0); h.Panel != front || h.Control == "" || img.NRGBAAt(int(x), int(y)) != colorFor(h) {
		t.Errorf("front panel: %+v, pixel %v", h, img.NRGBAAt(int(x), int(y)))
	}
	if h := f.pass.Pick(&v, 12, viewH/2, 0); h.Panel != pl {
		t.Errorf("back panel beside the front one: %+v", h)
	}
	front.Close()

	// The probe records only while set, and only for a view drawn.
	f.pass.SetProbe(1, 0, 0)
	f.draw()
	if _, err := f.pass.ProbeDepth(); err == nil {
		t.Error("depth of a view not drawn")
	}
	f.pass.SetProbe(0, 0, 0)
	f.draw()
	if d, err := f.pass.ProbeDepth(); err != nil || d != 0 {
		t.Errorf("depth of an empty pixel: %v, %v", d, err)
	}
	f.pass.ClearProbe()
	if _, err := f.pass.ProbeDepth(); err == nil {
		t.Error("depth after ClearProbe")
	}
	if f.pass.Name() != "worldui" || !f.pass.OwnTargets() {
		t.Error("pass name or targets")
	}
	if _, err := Register(f.r); err == nil {
		t.Error("registered the same shaders twice")
	}

	pl.Close()
	pl.Close()
	if len(f.pass.panels) != 0 || pl.Show(image.NewRGBA(image.Rect(0, 0, 24, 16)), nil) == nil {
		t.Error("closed panel still in the pass or accepts images")
	}
	f.draw() // the closed panel is not drawn
}

// The panel that the pointer hits is the one that shows, also where the centre
// of the panel behind is nearer. It is the nearer one, unless they cut through
// each other or lie in one plane.
func TestFrontPanelShows(t *testing.T) {
	f := newFixture(t)
	type at struct{ center, right, up mgl32.Vec3 }
	red, green := color.RGBA{200, 0, 0, 255}, color.RGBA{0, 200, 0, 255}
	wall := at{mgl32.Vec3{-1, 0, -6}, mgl32.Vec3{0, 0, -5}, mgl32.Vec3{0, 1, 0}}
	through := at{mgl32.Vec3{-1, 0, -4}, mgl32.Vec3{0, 0, -5}, mgl32.Vec3{0, 1, 0}} // past the camera
	sign := at{mgl32.Vec3{-.8, 0, -8}, mgl32.Vec3{0, 0, -1}, mgl32.Vec3{0, .5, 0}}
	flat := at{mgl32.Vec3{0, 0, -3}, mgl32.Vec3{1, 0, 0}, mgl32.Vec3{0, 1, 0}}
	for _, tt := range []struct {
		name        string
		first, then at
		nearer      bool
	}{
		{"a sign before a long wall", sign, wall, true},
		{"a sign before a wall beside the camera", sign, through, true},
		{"a small one in a corner of a tilted one", at{mgl32.Vec3{.5, .5, -3.3}, mgl32.Vec3{.1, 0, 0}, mgl32.Vec3{0, .1, 0}},
			at{mgl32.Vec3{0, 0, -3}, mgl32.Vec3{1, 0, -1}, mgl32.Vec3{0, 1, 0}}, true},
		{"both in one place", flat, flat, false},
		{"side by side on one tilted plane", at{mgl32.Vec3{-.3, 0, -3.15}, mgl32.Vec3{.6, 0, -.3}, mgl32.Vec3{0, .7, 0}},
			at{mgl32.Vec3{.3, .1, -3.45}, mgl32.Vec3{.6, 0, -.3}, mgl32.Vec3{0, .7, 0}}, false},
		{"cut through each other", at{mgl32.Vec3{0, 0, -3}, mgl32.Vec3{1, 0, -.5}, mgl32.Vec3{0, .8, 0}},
			at{mgl32.Vec3{.1, 0, -3}, mgl32.Vec3{1, 0, .5}, mgl32.Vec3{0, .8, 0}}, false},
	} {
		for _, swap := range []bool{false, true} {
			var pl [2]*Panel
			for i, p := range [2]at{tt.first, tt.then} {
				if swap {
					p = [2]at{tt.then, tt.first}[i]
				}
				pl[i] = f.pass.NewPanel()
				pl[i].Center, pl[i].Right, pl[i].Up = p.center, p.right, p.up
				img := image.NewRGBA(image.Rect(0, 0, 1, 1))
				img.SetRGBA(0, 0, [2]color.RGBA{red, green}[i])
				if err := pl[i].Show(img, nil); err != nil {
					t.Fatal(err)
				}
			}
			img, v, both := f.draw(), view(), 0
			save(t, tt.name, img)
			for y := range viewH {
				for x := range viewW {
					px, py := float32(x)+.5, float32(y)+.5
					h := f.pass.Pick(&v, px, py, 0)
					if h.Panel == nil || ambiguous(pl[0], x, y) || ambiguous(pl[1], x, y) {
						continue
					}
					a, onA := pl[0].coords(&v, px, py)
					b, onB := pl[1].coords(&v, px, py)
					if onA && onB {
						both++
						if tt.nearer && h.Depth < max(a.depth, b.depth) {
							t.Fatalf("%s, swapped %v: the farther panel is hit at %d,%d", tt.name, swap, x, y)
						}
					}
					want := color.NRGBA(red)
					if h.Panel == pl[1] {
						want = color.NRGBA(green)
					}
					if got := img.NRGBAAt(x, y); got != want {
						t.Fatalf("%s, swapped %v: pixel %d,%d is %v, but the pointer hits the one of %v", tt.name, swap, x, y, got, want)
					}
				}
			}
			if both < 4 {
				t.Errorf("%s: the panels share only %d pixels", tt.name, both)
			}
			pl[0].Close()
			pl[1].Close()
		}
	}
}

// Panels that cover each other in a ring have no right order, but all of them
// are drawn. Sorting takes no memory once it has some.
func TestOrderOfMany(t *testing.T) {
	var ring []*Panel
	for k := range 3 {
		a := float64(k) * 2 * math.Pi / 3
		c, s := float32(math.Cos(a)), float32(math.Sin(a))
		// Each bar rises along its length, over the start of the next.
		ring = append(ring, &Panel{Center: mgl32.Vec3{.5 * c, .5 * s, -4}, Right: mgl32.Vec3{-1.2 * s, 1.2 * c, .5}, Up: mgl32.Vec3{.15 * c, .15 * s, 0}})
	}
	var s sorter
	v := view()
	got := append([]*Panel(nil), ring...)
	s.backToFront(got, &v)
	n := 0
	for i := range 3 {
		for _, c := range s.covers[i*3 : i*3+3] {
			if c {
				n++
			}
		}
		if !slices.Contains(got, ring[i]) {
			t.Errorf("bar %d is lost", i)
		}
	}
	if n != 3 {
		t.Errorf("%d bars cover another, want a ring of 3", n)
	}
	if n := testing.AllocsPerRun(20, func() { s.backToFront(got, &v) }); n != 0 {
		t.Errorf("sorting allocates %v times", n)
	}
}

func newRenderer(t *testing.T, cfg render.Config) *render.Renderer {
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

// save writes img when TROGON_WORLDUI_OUT names a directory.
func save(t *testing.T, name string, img *image.NRGBA) {
	dir := os.Getenv("TROGON_WORLDUI_OUT")
	if dir == "" {
		return
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Log(err)
		return
	}
	if err := os.WriteFile(filepath.Join(dir, name+".png"), b.Bytes(), 0o644); err != nil {
		t.Log(err)
	}
}

// Skin diffusion draws the scene with a border that the output does not
// have. The panel, what covers it and the probe stay where they are.
func TestPanelSkinDiffusion(t *testing.T) {
	f := newFixtureWith(t, render.Config{DisableRayTracing: true, AntiAliasing: render.AAOff})
	pl := f.pass.NewPanel()
	show(t, pl, 1)
	pl.Center, pl.Right, pl.Up = mgl32.Vec3{0, 0, -3}, mgl32.Vec3{1.2, 0, 0}, mgl32.Vec3{0, .8, 0}
	f.inst = []gfx.Instance{{Mesh: f.cube, Color: mgl32.Vec4{1, 1, 1, 1},
		Transform: mgl32.Translate3D(.5, .3, -2).Mul4(mgl32.Scale3D(.2, .2, .2))}}
	plain := f.draw()
	f.lens.SkinDiffusion = true
	skin := f.draw()
	save(t, "skin", skin)
	moved := 0
	for i := range plain.Pix {
		if d := int(plain.Pix[i]) - int(skin.Pix[i]); d < -2 || d > 2 {
			moved++
		}
	}
	if moved != 0 {
		t.Errorf("%d values of the image differ", moved)
	}
	hidden := 0
	for y := 18; y < viewH; y += 16 {
		for x := 6; x < viewW; x += 12 {
			f.lens.SkinDiffusion = false
			want := f.pick(float32(x), float32(y))
			f.lens.SkinDiffusion = true
			if got := f.pick(float32(x), float32(y)); got.Occluded != want.Occluded || got.Control != want.Control {
				t.Errorf("at %d, %d: %+v, want %+v", x, y, got, want)
			}
			if want.Occluded {
				hidden++
			}
		}
	}
	if hidden == 0 {
		t.Error("the cube hides no probed point")
	}
}

// The first view that a frame encodes is often not view 0: a camera picture
// comes before the view that shows it, and a collapsed view is left out.
func TestViewZeroNotFirst(t *testing.T) {
	f := newFixture(t)
	feed, err := f.r.CreateViewTexture("feed", 32, 32)
	if err != nil {
		t.Fatal(err)
	}
	pl := f.pass.NewPanel()
	pl.Center, pl.Right, pl.Up = mgl32.Vec3{0, 0, -2}, mgl32.Vec3{.5, 0, 0}, mgl32.Vec3{0, .3, 0}
	show(t, pl, 1)
	camera, collapsed := view(), view()
	camera.Width, camera.Height, camera.Target, camera.Texture = 32, 32, gfx.TargetTexture, feed
	collapsed.Width, collapsed.Height = 0, 0
	for name, views := range map[string][]gfx.View{"texture view": {view(), camera}, "collapsed view": {collapsed, view()}} {
		t.Run(name, func(t *testing.T) {
			f.pass.SetProbe(len(views)-1, 5, 5)
			for range 2 {
				if err := f.r.Render(&gfx.FramePacket{Views: views}); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := f.pass.ProbeDepth(); err != nil {
				t.Error(err)
			}
		})
	}
}

// The clear part of a panel, such as a rounded corner, lets the pointer
// through to the button that shows behind it.
func TestClearTexelsLetThrough(t *testing.T) {
	f := newFixture(t)
	red, green := color.RGBA{255, 0, 0, 255}, color.RGBA{0, 255, 0, 255}
	add := func(z float32, c color.RGBA, columns int, id string) *Panel {
		pl := f.pass.NewPanel()
		pl.Center, pl.Right, pl.Up = mgl32.Vec3{0, 0, z}, mgl32.Vec3{.4, 0, 0}, mgl32.Vec3{0, .3, 0}
		img := image.NewRGBA(image.Rect(0, 0, 10, 10))
		for y := range 10 {
			for x := range columns {
				img.SetRGBA(x, y, c)
			}
		}
		if err := pl.Show(img, func(_, _ float64) string { return id }); err != nil {
			t.Fatal(err)
		}
		return pl
	}
	back, front := add(-2, red, 10, "back"), add(-1.9, green, 5, "front")
	img := f.draw()
	for _, tt := range []struct {
		x       int
		panel   *Panel
		control string
		color   color.RGBA
	}{{viewW/2 - 4, front, "front", green}, {viewW/2 + 4, back, "back", red}} {
		if h := f.pick(float32(tt.x), viewH/2); h.Panel != tt.panel || h.Control != tt.control || img.At(tt.x, viewH/2) != color.Color(color.NRGBA(tt.color)) {
			t.Errorf("pixel %d is %v, and the pointer hits %q", tt.x, img.At(tt.x, viewH/2), h.Control)
		}
	}
	back.Hidden = true
	if h := f.pick(viewW/2+4, viewH/2); h.Panel != nil {
		t.Errorf("the pointer hits %q where nothing shows", h.Control)
	}
}
