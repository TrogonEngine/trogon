package main

import (
	"context"
	"errors"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/gfx"
	"github.com/trogonengine/core/contracts/platform"
	"github.com/trogonengine/render"
	"github.com/trogonengine/render/wgpu"
	"github.com/trogonengine/render/window"
)

type player struct {
	core.BasePlugin
	*scene
	err   error
	demo  bool
	start uint64
}

func (*player) ID() string { return "spillway" }
func (*player) Requires() []core.Capability {
	return []core.Capability{gfx.CapRenderer, platform.CapWindow}
}

func (p *player) Init(app *core.App) error {
	p.r = app.MustResource[gfx.Renderer]().(*render.Renderer)
	if err := p.build(); err != nil {
		return err
	}
	format := app.MustResource[gfx.Device]().(gfx.SurfaceDevice).SurfaceFormat()
	if err := p.r.PrewarmBuiltins(format); err != nil {
		return err
	}
	return p.r.PrewarmMaterials()
}

func (p *player) Build(app *core.App) error {
	if err := app.AddSystem(core.FixedUpdate, core.System{Name: "spillway.advance", Alone: true,
		ReadsRes: core.Types(core.T[*core.InputSnapshot]()), WritesRes: core.Types(core.T[gfx.Renderer]()),
		Run: func(ctx *core.SystemCtx) {
			if p.err != nil {
				return
			}
			in := ctx.MustResource[*core.InputSnapshot]()
			if in.Pressed(core.DeviceKeyboard, uint16(platform.KeyEscape)) {
				app.RequestQuit()
				return
			}
			if in.Pressed(core.DeviceKeyboard, uint16(platform.KeySpace)) || p.demo && p.sim.tick-p.start == 60 {
				p.err = p.sim.launch()
			}
			if in.Pressed(core.DeviceKeyboard, uint16(platform.KeyY)) {
				p.year += .25
			}
			if in.Down(core.DeviceKeyboard, uint16(platform.KeyLeft)) {
				p.yaw = max(-.53, p.yaw-.012)
			}
			if in.Down(core.DeviceKeyboard, uint16(platform.KeyRight)) {
				p.yaw = min(.53, p.yaw+.012)
			}
			if p.err == nil {
				p.err = p.advance()
			}
			if p.err != nil || p.demo && p.sim.tick-p.start >= 180 {
				app.RequestQuit()
			}
		}}); err != nil {
		return err
	}
	return app.AddSystem(core.PostUpdate, core.System{Name: "spillway.extract", Before: []string{render.SystemPublish}, Alone: true,
		ReadsRes: core.Types(core.T[platform.Window]()), WritesRes: core.Types(core.T[gfx.Renderer](), core.T[*gfx.Packets]()),
		Run: func(ctx *core.SystemCtx) {
			packets := ctx.MustResource[*gfx.Packets]()
			w, h := ctx.MustResource[platform.Window]().FramebufferSize()
			if p.err == nil && w > 0 && h > 0 && packets.Extract(ctx.Time()) {
				packet := packets.Back()
				packet.Tick = p.sim.tick
				p.err = p.frame(packet, uint32(w), uint32(h), gfx.TargetSurface)
				if p.err != nil {
					app.RequestQuit()
				}
			}
		}})
}

func play(s *scene, cfg render.Config, width int, demo bool) error {
	win := window.New(window.Config{Title: "Spillway   /   Space breaks the gate   /   Left and Right orbit   /   Y changes season", Width: width, Height: width * 9 / 16})
	draw := render.NewPlugin(cfg)
	p := &player{scene: s, demo: demo, start: s.sim.tick}
	app := core.NewApp(win, wgpu.NewPlugin(wgpu.Config{}), draw, p)
	return errors.Join(win.Drive(context.Background(), app), draw.Err(), p.err)
}
