// Package sysreg is not a simulation package: only its FixedUpdate systems
// and what they reach are checked.
package sysreg

import (
	"time"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
)

type plugin struct {
	last  time.Time
	orbit gfx.Interpolated
	frame *gfx.Packet
}

func (p *plugin) Build(app *core.App) error {
	if err := app.AddSystem(core.FixedUpdate, core.System{
		Name: "sim.lit",
		Run: func(c *core.SystemCtx) {
			_ = time.Now() // want `simlint: time.Now reads the wall clock; .* \(in FixedUpdate system registered at sysreg.go:19\)`
			helper()
		},
	}); err != nil {
		return err
	}
	if err := app.AddSystem(core.FixedUpdate, core.System{Name: "sim.named", Run: step}); err != nil {
		return err
	}
	if err := app.AddSystem(core.FixedUpdate, core.System{Name: "sim.method", Run: p.tick}); err != nil {
		return err
	}
	if err := app.AddSystem(core.FixedUpdate, core.System{Name: "sim.move", Run: p.move}); err != nil {
		return err
	}
	sys := core.System{Name: "sim.var", Run: viaVar}
	if err := app.AddSystem(core.FixedUpdate, sys); err != nil {
		return err
	}
	// Other stages are presentation work: nothing here is checked.
	return app.AddSystem(core.Update, core.System{Name: "view", Run: func(*core.SystemCtx) {
		p.last = time.Now()
		_ = gfx.Last()
		go func() {}()
	}})
}

func helper() {
	for k := range map[int]bool{} { // want `simlint: range over a map`
		_ = k
	}
}

func step(c *core.SystemCtx) {
	_ = gfx.Last() // want `simlint: simulation code may not read gfx.Last, which is render or UI state`
}

func (p *plugin) move(c *core.SystemCtx) {
	p.orbit.Step(gfx.Pose{Scale: 1}) // the simulation owns its interpolation state
	_ = p.frame.Instances            // want `simlint: simulation code may not read gfx.Packet.Instances, which is render or UI state`
}

func (p *plugin) tick(c *core.SystemCtx) {
	p.last = time.Now() // want `simlint: time.Now reads the wall clock`
	_ = c.Time().Frame  // want `simlint: core.FrameTime.Frame is presentation data`
}

func viaVar(c *core.SystemCtx) {
	go helper() // want `simlint: go statement`
}

// unreached is never registered or called from a FixedUpdate system.
func unreached() {
	_ = time.Now()
	go func() {}()
}
