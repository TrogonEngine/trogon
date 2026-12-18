//go:build !nullbackend

package main

import (
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"time"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/render"
	"github.com/trogonengine/render/wgpu"
	"github.com/trogonengine/render/window"
)

const agentOnly = false

func display(g *game, slot, screenshot string, seconds time.Duration) error {
	if screenshot != "" {
		img, err := capture(g, 1280, 720)
		if err != nil {
			return err
		}
		f, err := os.OpenFile(screenshot, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0644)
		if err != nil {
			return err
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			return err
		}
		return f.Close()
	}
	win := window.New(window.Config{Title: "Pineford  /  Trogon Engine", Width: 1280, Height: 720, MaxFPS: 60})
	p := &plugin{g: g, slot: slot}
	app := core.NewApp(win, wgpu.NewPlugin(wgpu.Config{}), render.NewPlugin(config()), p)
	if seconds > 0 {
		timer := time.AfterFunc(seconds, app.RequestQuit)
		defer timer.Stop()
	}
	return win.Drive(context.Background(), app)
}

func config() render.Config { return render.Config{ShadowSize: 1024, Cascades: 2, ProbeSize: 16} }

// capture uses the same frame builder and HUD as the window.
func capture(g *game, w, h uint32) (*image.NRGBA, error) {
	backend := gfx.Backend(os.Getenv("GOD3_GFX_BACKEND"))
	dev, err := wgpu.Open(wgpu.Config{Backend: backend})
	if err != nil {
		return nil, err
	}
	defer dev.Close()
	r, err := render.New(dev, config())
	if err != nil {
		return nil, err
	}
	defer r.Close()
	v, err := newView(r, g)
	if err != nil {
		return nil, err
	}
	defer v.hud.Close()
	if err := r.PrewarmBuiltins(); err != nil {
		return nil, err
	}
	if err := v.hud.Prewarm(gfx.FormatRGBA8Unorm); err != nil {
		return nil, err
	}
	p := gfx.FramePacket{Frame: 1}
	v.frame(g, &p, w, h, gfx.TargetOffscreen, 0)
	if err := r.Render(&p); err != nil {
		return nil, err
	}
	img := image.NewNRGBA(image.Rect(0, 0, int(w), int(h)))
	if err := r.ReadView(0, img.Pix); err != nil {
		return nil, err
	}
	return img, nil
}

type plugin struct {
	core.BasePlugin
	g    *game
	slot string
	view *view
}

func (*plugin) ID() string { return "example.village" }
func (*plugin) Requires() []core.Capability {
	return []core.Capability{gfx.CapRenderer, platform.CapWindow}
}
func (p *plugin) Init(app *core.App) error {
	r := app.MustResource[gfx.Renderer]()
	v, err := newView(r, p.g)
	if err != nil {
		return err
	}
	p.view = v
	if dev, ok := app.MustResource[gfx.Device]().(gfx.SurfaceDevice); ok {
		if rr, ok := r.(*render.Renderer); ok {
			if err := rr.PrewarmBuiltins(dev.SurfaceFormat()); err != nil {
				return err
			}
		}
		return v.hud.Prewarm(dev.SurfaceFormat(), gfx.FormatRGBA8Unorm)
	}
	return nil
}
func (p *plugin) Shutdown(*core.App) error {
	if p.view != nil {
		p.view.hud.Close()
	}
	return nil
}

func (p *plugin) Build(app *core.App) error {
	if err := app.AddSystem(core.FixedUpdate, core.System{
		Name:     "village.play",
		ReadsRes: core.Types(core.T[*core.InputSnapshot]()),
		Run:      func(ctx *core.SystemCtx) { p.input(ctx.MustResource[*core.InputSnapshot](), app.RequestQuit) },
	}); err != nil {
		return err
	}
	return app.AddSystem(core.PostUpdate, core.System{
		Name:      "village.frame",
		ReadsRes:  core.Types(core.T[platform.Window]()),
		WritesRes: core.Types(core.T[*gfx.Packets](), core.T[gfx.Renderer]()),
		Before:    []string{render.SystemPublish},
		Run: func(ctx *core.SystemCtx) {
			pk := ctx.MustResource[*gfx.Packets]()
			pk.Invalidate()
			if !pk.Extract(ctx.Time()) {
				return
			}
			w, h := ctx.MustResource[platform.Window]().FramebufferSize()
			if w <= 0 || h <= 0 {
				return
			}
			p.view.frame(p.g, pk.Back(), uint32(w), uint32(h), gfx.TargetSurface, ctx.Time().Alpha)
		},
	})
}
func (p *plugin) input(in *core.InputSnapshot, quit func()) {
	if !in.Focused() {
		return
	}
	press := func(k platform.Key) bool { return in.Pressed(core.DeviceKeyboard, uint16(k)) }
	held := func(k platform.Key) bool { return in.Down(core.DeviceKeyboard, uint16(k)) || press(k) }
	g := p.g
	if press(platform.KeyEscape) {
		quit()
		return
	}
	if press(platform.KeyF1 + 8) {
		if err := g.load(p.slot); err != nil {
			fmt.Fprintln(os.Stderr, err)
			g.say("Cannot load this slot")
		} else {
			g.say("Loaded")
		}
		return
	}
	var dx, dz int32
	switch {
	case held(platform.KeyW) || held(platform.KeyUp):
		dz = -1
	case held(platform.KeyS) || held(platform.KeyDown):
		dz = 1
	case held(platform.KeyA) || held(platform.KeyLeft):
		dx = -1
	case held(platform.KeyD) || held(platform.KeyRight):
		dx = 1
	}
	g.tick(dx, dz)
	if press(platform.KeyTab) && g.options.PersistentDrops {
		g.selected = (g.selected + 1) % len(tools)
	}
	if press(platform.KeyG) {
		g.drop()
	}
	if press(platform.KeyF) {
		g.pickup()
	}
	if press(platform.KeyQ) && g.options.Errands {
		if err := g.offer(); err != nil {
			g.say(err.Error())
		}
	} else if press(platform.KeyX) && g.options.Errands {
		if err := g.decide(false); err != nil {
			g.say(err.Error())
		}
	} else if press(platform.KeyE) {
		g.talk()
	}
	if press(platform.KeyT) {
		g.wait()
	}
	if press(platform.KeyH) {
		g.warnNearby()
	}
	if press(platform.KeyB) {
		g.alarm()
	}
	if press(platform.KeyF1 + 4) {
		if err := g.save(p.slot); err != nil {
			fmt.Fprintln(os.Stderr, err)
			g.say("Cannot save this slot")
		} else {
			g.say("Saved")
		}
	}
}
