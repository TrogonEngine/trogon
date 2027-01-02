package main

import (
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/graphics/render"
)

type player struct {
	core.BasePlugin
	scene
	options options
	elapsed int
	err     error
}

func (*player) ID() string { return "dunes" }
func (*player) Requires() []core.Capability {
	return []core.Capability{gfx.CapRenderer, platform.CapWindow}
}
func (p *player) Init(app *core.App) error {
	r := app.MustResource[gfx.Renderer]().(*render.Renderer)
	if err := p.build(r, p.options); err != nil {
		return err
	}
	format := app.MustResource[gfx.Device]().(gfx.SurfaceDevice).SurfaceFormat()
	if err := r.PrewarmBuiltins(format); err != nil {
		return err
	}
	return r.PrewarmMaterials()
}

func (p *player) Shutdown(*core.App) error {
	if p.sand != nil {
		return p.sand.Close()
	}
	return nil
}

func (p *player) bindControls(app *core.App) error {
	return app.AddSystem(core.FixedUpdate, core.System{Name: "dunes.advance", ReadsRes: core.Types(core.T[*core.InputSnapshot]()), Run: func(ctx *core.SystemCtx) {
		input := ctx.MustResource[*core.InputSnapshot]()
		pressed := func(key platform.Key) bool { return input.Pressed(core.DeviceKeyboard, uint16(key)) }
		p.elapsed++
		if pressed(platform.KeyEscape) || p.options.demo && p.elapsed >= 8*core.DefaultTickRate {
			app.RequestQuit()
			return
		}
		if pressed(platform.KeySpace) {
			p.paused = !p.paused
		}
		if pressed(platform.KeyG) {
			p.noRays = !p.noRays
		}
		if pressed(platform.KeyC) {
			p.glide = !p.glide
		}
		if pressed(platform.KeyP) {
			p.noSand = !p.noSand
		}
		if pressed(platform.KeyW) {
			p.wind.storm = !p.wind.storm
		}
		if pressed(platform.KeyR) {
			p.reset(p.options)
			return
		}
		if input.Down(core.DeviceKeyboard, uint16(platform.KeyLeft)) {
			p.yaw = max(-.44, p.yaw-.006)
		}
		if input.Down(core.DeviceKeyboard, uint16(platform.KeyRight)) {
			p.yaw = min(.44, p.yaw+.006)
		}
		if input.Down(core.DeviceKeyboard, uint16(platform.KeyUp)) {
			p.lift = min(4, p.lift+.035)
		}
		if input.Down(core.DeviceKeyboard, uint16(platform.KeyDown)) {
			p.lift = max(-2.35, p.lift-.035)
		}
		if !p.paused {
			p.advance()
		}
	}})
}

func (p *player) Build(app *core.App) error {
	if err := p.bindControls(app); err != nil {
		return err
	}
	return app.AddSystem(core.PostUpdate, core.System{Name: "dunes.extract", Before: []string{render.SystemPublish}, Alone: true,
		ReadsRes: core.Types(core.T[platform.Window]()), WritesRes: core.Types(core.T[gfx.Renderer](), core.T[*gfx.Packets]()), Run: func(ctx *core.SystemCtx) {
			packets := ctx.MustResource[*gfx.Packets]()
			w, h := ctx.MustResource[platform.Window]().FramebufferSize()
			if w > 0 && h > 0 && p.err == nil && packets.Extract(ctx.Time()) {
				p.err = p.frame(packets.Back(), uint32(w), uint32(h), gfx.TargetSurface)
				if p.err != nil {
					app.RequestQuit()
				}
			}
		}})
}
