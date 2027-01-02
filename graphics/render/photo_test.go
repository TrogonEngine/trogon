package render

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render/backend/null"
	"github.com/trogonengine/trogon/graphics/render/backend/wgpu"
	"github.com/trogonengine/trogon/graphics/render/loading"
	"github.com/trogonengine/trogon/graphics/render/media/photo"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
)

const photoSize = 96

// photoGame has a window on a real device, a red block, a blue one to the
// right of the picture, and a green bar as its interface.
type photoGame struct {
	bright bool
	core.BasePlugin
	dev    gfx.Device
	window gfx.TextureID
	blocks []gfx.Instance
}

type greenBar struct{}

func (greenBar) Name() string     { return "test.bar" }
func (greenBar) OwnTargets() bool { return true }
func (greenBar) Encode(ctx *gfx.PassContext) error {
	ctx.Cmds.BeginPass(gfx.RenderPassDesc{Color: gfx.ColorAttachment{Target: ctx.Color, Load: gfx.LoadClear, Clear: gfx.Color{G: 1, A: 1}}})
	ctx.Cmds.EndPass()
	return nil
}

func (*photoGame) ID() string                  { return "photo.game" }
func (*photoGame) Requires() []core.Capability { return []core.Capability{gfx.CapRenderer} }

func (g *photoGame) Build(app *core.App) error {
	return app.AddSystem(core.PostUpdate, core.System{Name: "photo.game", Before: []string{SystemPublish}, WritesRes: core.Types(core.T[*gfx.Packets]()), Run: func(ctx *core.SystemCtx) {
		packets := ctx.MustResource[*gfx.Packets]()
		if !packets.Extract(ctx.Time()) {
			return
		}
		back := packets.Back()
		back.Environment = gfx.Environment{NoBloom: true, NoAO: true, NoContactShadows: true}
		back.Views = append(back.Views, gfx.View{Target: gfx.TargetSurface, View: mgl32.Ident4(), Proj: gfx.PerspectiveReverseZ(1, 1, .1)})
		back.Instances = append(back.Instances, g.blocks...)
	}})
}

func (g *photoGame) Init(app *core.App) error {
	r := app.MustResource[gfx.Renderer]()
	mesh, err := r.CreateMesh(shapes.CubeMesh())
	if err != nil {
		return err
	}
	white, err := r.CreateMaterial(&gfx.MaterialDesc{Label: "unlit", Features: []string{"UNLIT"}, Params: gfx.MaterialParams{BaseColor: mgl32.Vec4{1, 1, 1, 1}, Roughness: 1}})
	if err != nil {
		return err
	}
	for x, c := range map[float32]mgl32.Vec4{0: {.8, .02, .02, 1}, 6: {.02, .02, .8, 1}} {
		if g.bright && x == 0 {
			c = mgl32.Vec4{1, 4, 60, 1}
		}
		g.blocks = append(g.blocks, gfx.Instance{Mesh: mesh, Material: white, Color: c, Transform: mgl32.Translate3D(x, 0, -5)})
	}
	return errors.Join(r.RegisterPass(gfx.PassUI, greenBar{}), r.(*Renderer).PrewarmBuiltins(gfx.FormatRGBA8Unorm))
}

type photoDevice struct {
	core.BasePlugin
	dev gfx.Device
}

func (photoDevice) ID() string                  { return "photo.device" }
func (photoDevice) Provides() []core.Capability { return []core.Capability{gfx.CapDevice} }
func (d photoDevice) Init(app *core.App) error {
	app.SetResource(d.dev)
	return nil
}

// A picture in the photo mode is the free camera's, without the interface,
// while the window goes on showing it. A plain screenshot has the interface.
func TestPhotoModeOnARealDevice(t *testing.T) {
	sideBySide(t)
	for name, cfg := range map[string]Config{"every frame": {}, "on change": {RedrawOnChange: true}} {
		t.Run(name, func(t *testing.T) {
			backend := gfx.Backend(os.Getenv("GOD3_GFX_BACKEND"))
			if backend == "" {
				backend = gfx.BackendSoftware
			}
			dev, err := wgpu.Open(wgpu.Config{Backend: backend})
			if err != nil {
				t.Fatal(err)
			}
			defer dev.Close()
			window, err := dev.CreateTexture(&gfx.TextureDesc{Label: "window", Width: photoSize, Height: photoSize, Format: gfx.FormatRGBA8Unorm,
				Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc})
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = dev.Release(window.Resource()) }()
			cfg.AntiAliasing, cfg.DisableRayTracing, cfg.Logger, cfg.ShadowSize, cfg.ProbeSize = AAOff, true, quietLogger(), 256, 16
			var got []photo.Result
			pics := photo.NewPlugin(photo.Config{Name: "Test", Dir: t.TempDir(), Saved: func(r photo.Result) { got = append(got, r) }})
			rp := NewPlugin(cfg)
			app := core.NewApp(photoDevice{dev: hdrTestSurface{dev, window, gfx.FormatRGBA8Unorm}}, rp, &photoGame{}, pics)
			if err := app.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := errors.Join(app.Shutdown(), rp.Err()); err != nil {
					t.Error(err)
				}
			}()
			frame := func() {
				t.Helper()
				if err := app.FrameUpdate(time.Second / 60); err != nil {
					t.Fatal(err)
				}
				// As the window does it.
				if rp.Renderer().NeedsFrame(app.MustResource[*gfx.Packets]()) {
					if err := errors.Join(app.FrameDraw(), rp.Err()); err != nil {
						t.Fatal(err)
					}
				}
			}
			shown := func() *image.NRGBA {
				t.Helper()
				img := image.NewNRGBA(image.Rect(0, 0, photoSize, photoSize))
				if err := gfx.ReadPixelsRegion(dev, window, gfx.FormatRGBA8Unorm, photoSize, photoSize, img.Pix); err != nil {
					t.Fatal(err)
				}
				return img
			}
			shoot := func() image.Image {
				t.Helper()
				if err := pics.Screenshot(); err != nil {
					t.Fatal(err)
				}
				n := len(got)
				for end := time.Now().Add(20 * time.Second); len(got) == n && time.Now().Before(end); time.Sleep(time.Millisecond) {
					frame()
				}
				if len(got) == n || got[n].Err != nil {
					t.Fatalf("no picture: %v", got)
				}
				f, err := os.Open(got[n].Path)
				if err != nil {
					t.Fatal(err)
				}
				defer f.Close()
				img, err := png.Decode(f)
				if err != nil {
					t.Fatal(err)
				}
				return img
			}
			middle := func(what string, img image.Image, want int) {
				t.Helper()
				r, g, b, _ := img.At(photoSize/2, photoSize/2).RGBA()
				c := [3]uint32{r >> 8, g >> 8, b >> 8}
				for i, v := range c {
					if (v > 180) != (i == want) || i != want && v > 90 {
						t.Errorf("%s has %v in the middle", what, c)
						return
					}
				}
			}
			for range 2000 {
				frame()
				if !rp.Renderer().lastIncomp {
					break
				}
				waitSettled(t, rp.Renderer().Pipelines())
			}
			before := shown()
			middle("the window", before, 1)
			middle("a screenshot", shoot(), 1)

			if err := pics.Enter(photo.Options{Speed: 6}); err != nil {
				t.Fatal(err)
			}
			frame()
			middle("the window in the photo mode", shown(), 0)
			for range 60 {
				pics.Move(photo.Controls{Right: 1}, time.Second/60)
				frame()
			}
			middle("the window after a move", shown(), 2)
			pics.ShowUI(true)
			frame()
			middle("the window with its panel", shown(), 1)
			picture := shoot()
			middle("the photo", picture, 2)
			if path := os.Getenv("PHOTO_OUT"); path != "" {
				if f, err := os.Create(path); err == nil {
					_ = png.Encode(f, picture)
					f.Close()
				}
			}
			frame()
			middle("the panel after the photo", shown(), 1)

			pics.Leave()
			for range 3 {
				frame()
			}
			if after := shown(); string(after.Pix) != string(before.Pix) {
				t.Error("the game's picture is not the same after the photo mode")
			}
			if r := rp.Renderer(); r.keepViews || r.hideUI {
				t.Error("the renderer is still set up for the photo mode")
			}
		})
	}
}

// A window that draws on change must draw for the photo mode, a screenshot and
// a loading screen while the scene rests, and rest again after them.
func TestStillSceneDrawsForPlugins(t *testing.T) {
	dev := null.New(null.Config{SurfaceWidth: photoSize, SurfaceHeight: photoSize})
	var got []photo.Result
	pics := photo.NewPlugin(photo.Config{Name: "Test", Dir: t.TempDir(), Saved: func(r photo.Result) { got = append(got, r) }})
	wait := loading.NewPlugin(loading.Config{Manual: true, Logger: quietLogger()})
	rp := NewPlugin(Config{RedrawOnChange: true, AntiAliasing: AAOff, Logger: quietLogger(), DisableRayTracing: true})
	app := core.NewApp(photoDevice{dev: dev}, rp, &photoGame{}, pics, wait)
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	if err := rp.Renderer().PrewarmBuiltins(gfx.FormatBGRA8Unorm); err != nil {
		t.Fatal(err)
	}
	packets := app.MustResource[*gfx.Packets]()
	draws := func(n int) (drawn int) {
		t.Helper()
		for range n {
			if err := app.FrameUpdate(time.Second / 60); err != nil {
				t.Fatal(err)
			}
			if rp.Renderer().NeedsFrame(packets) {
				drawn++
				if err := errors.Join(app.FrameDraw(), rp.Err()); err != nil {
					t.Fatal(err)
				}
			}
		}
		return drawn
	}
	rest := func() {
		t.Helper()
		for end := time.Now().Add(20 * time.Second); draws(5) != 0; time.Sleep(time.Millisecond) {
			if time.Now().After(end) {
				t.Fatal("the window never rests")
			}
		}
	}
	shoot := func() {
		t.Helper()
		if err := pics.Screenshot(); err != nil {
			t.Fatal(err)
		}
		n := len(got)
		for end := time.Now().Add(20 * time.Second); len(got) == n; time.Sleep(time.Millisecond) {
			if draws(1); time.Now().After(end) {
				t.Fatal("no picture")
			}
		}
		if got[n].Err != nil {
			t.Fatal(got[n].Err)
		}
	}
	rest()
	shoot()
	rest()
	if rp.Renderer().keepViews {
		t.Error("the window is still read back")
	}
	if err := pics.Enter(photo.Options{Speed: 6}); err != nil {
		t.Fatal(err)
	}
	if draws(1) != 1 || !rp.Renderer().hideUI {
		t.Error("the photo mode does not hide the interface")
	}
	rest()
	for range 3 {
		pics.Move(photo.Controls{Right: 1}, time.Second/60)
		if draws(1) != 1 {
			t.Fatal("a move is not drawn")
		}
	}
	rest()
	pics.ShowUI(true)
	rest()
	shoot()
	rest()
	if rp.Renderer().hideUI {
		t.Error("the panel did not come back after the picture")
	}
	pics.Leave()
	if draws(1) != 1 {
		t.Error("the game's view did not come back")
	}
	rest()
	wait.Start()
	draws(10)
	if _, on := wait.Status(); on {
		t.Error("the loading never ends")
	}
}

// A window's picture can be read only while it is kept, and is the same as on
// the window.
func TestKeepViews(t *testing.T) {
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
	s.patches(mgl32.Vec3{.5, .15, .1}, mgl32.Vec3{.1, .3, .5})
	if err := s.r.PrewarmBuiltins(format); err != nil {
		t.Fatal(err)
	}
	hud := image.NewRGBA(image.Rect(0, 0, 40, 12))
	for i := range hud.Pix {
		hud.Pix[i] = 255
	}
	if err := s.r.SetSurfaceHUD(hud, 1); err != nil {
		t.Fatal(err)
	}
	render := func() *image.NRGBA {
		t.Helper()
		s.finish()
		img := image.NewNRGBA(image.Rect(0, 0, 96, 96))
		if err := gfx.ReadPixelsRegion(s.r.dev, tex, format, 96, 96, img.Pix); err != nil {
			t.Fatal(err)
		}
		return img
	}
	plain := render()
	if err := s.r.ReadView(0, make([]byte, 96*96*4)); !errors.Is(err, gfx.ErrUnsupported) || s.r.views[0].copy != 0 {
		t.Errorf("reading a window that is not kept: %v", err)
	}
	s.r.KeepViews(true)
	if kept := render(); string(kept.Pix) != string(plain.Pix) || string(s.read().Pix) != string(plain.Pix) {
		t.Error("the kept picture is another one")
	}
	if w, h := s.r.ViewSize(0); w != 96 || h != 96 {
		t.Errorf("%d by %d", w, h)
	}
	s.r.HideUI(true)
	if string(render().Pix) == string(plain.Pix) {
		t.Error("the HUD is still there")
	}
	s.r.HideUI(false)
	s.r.KeepViews(false)
	if string(render().Pix) != string(plain.Pix) {
		t.Error("the picture changed")
	}
	if s.r.views[0].copy != 0 {
		t.Error("the texture is still there")
	}
}

func TestPhotoModeHDR(t *testing.T) {
	if os.Getenv("GOD3_GFX_BACKEND") != "vulkan" {
		t.Skip("requires Vulkan")
	}
	for _, format := range []gfx.TextureFormat{gfx.FormatRGB10A2Unorm, hdrFormat} {
		t.Run(format.String(), func(t *testing.T) {
			dev, err := wgpu.Open(wgpu.Config{Backend: gfx.BackendVulkan})
			if err != nil {
				t.Fatal(err)
			}
			defer dev.Close()
			window, err := dev.CreateTexture(&gfx.TextureDesc{Label: "HDR photo", Width: photoSize, Height: photoSize, Format: format, Usage: gfx.TextureRenderTarget | gfx.TextureCopySrc})
			if err != nil {
				t.Fatal(err)
			}
			defer dev.Release(window.Resource())
			cfg := Config{Display: Display{200, 800, 120}, ColorFormat: format, AntiAliasing: AAOff, DisableRayTracing: true, NoBackgroundPrewarm: true, Logger: quietLogger(), ShadowSize: 256, ProbeSize: 16}
			rp := NewPlugin(cfg)
			var got []photo.Result
			pics := photo.NewPlugin(photo.Config{HDR10: true, Dir: t.TempDir(), Saved: func(r photo.Result) { got = append(got, r) }})
			app := core.NewApp(photoDevice{dev: hdrTestSurface{dev, window, format}}, rp, &photoGame{bright: true}, pics)
			if err = app.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() {
				if err := errors.Join(app.Shutdown(), rp.Err()); err != nil {
					t.Error(err)
				}
			}()
			frame := func() {
				t.Helper()
				if err := errors.Join(app.FrameUpdate(time.Second/60), app.FrameDraw(), rp.Err()); err != nil {
					t.Fatal(err)
				}
			}
			frame()
			for range 10 {
				if !rp.Renderer().lastIncomp {
					break
				}
				waitSettled(t, rp.Renderer().Pipelines())
				frame()
			}
			if err = pics.Enter(photo.Options{}); err != nil {
				t.Fatal(err)
			}
			frame()
			if err = pics.Screenshot(); err != nil {
				t.Fatal(err)
			}
			for end := time.Now().Add(20 * time.Second); len(got) == 0 && time.Now().Before(end); time.Sleep(time.Millisecond) {
				frame()
			}
			if len(got) != 1 || got[0].Err != nil {
				t.Fatalf("capture failed: %v", got)
			}
			raw, err := os.ReadFile(got[0].Path)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Contains(raw, []byte("cICP\x09\x10\x00\x01")) {
				t.Fatal("missing PQ metadata")
			}
			img, err := png.Decode(bytes.NewReader(raw))
			if err != nil {
				t.Fatal(err)
			}
			a, b, c, _ := img.At(48, 48).RGBA()
			rgb := decodeHDR10(a>>6 | (b>>6)<<10 | (c>>6)<<20).Vec3().Mul(80)
			t.Logf("decoded PNG nits %v", rgb)
			if !within(rgb[0], 200, 10) || rgb[1] < 490 || !within(rgb[2], 800, 10) {
				t.Fatal("HDR highlight lost")
			}
		})
	}
}
