// Command livego is an ordinary core.Plugin played in Studio's viewport.
// Steer with A/D or the arrows. Hold Space or the mouse button to climb.
package main

import (
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"log"
	"math"

	"github.com/trogonengine/trogon/authoring/editor/preview"
	"github.com/trogonengine/trogon/content/plugin/livego"
	"github.com/trogonengine/trogon/examples/livego/rules"
	"github.com/trogonengine/trogon/examples/livego/state"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func main() {
	check := func(m state.Motion) error {
		if !(m.X >= 0 && m.X <= 1 && m.Y >= 0 && m.Y <= 1 && math.Abs(m.VY) <= .1) {
			return errors.New("flight left the play area")
		}
		return nil
	}
	steer, err := livego.Bind("live.steer", rules.Steer, check)
	if err != nil {
		log.Fatal(err)
	}
	lift, err := livego.Bind("live.lift", rules.Lift, check)
	if err != nil {
		log.Fatal(err)
	}
	ship := &flight{motion: state.Motion{X: .35, Y: .45}, steer: steer, lift: lift}
	app := core.NewApp(ship)
	workers, err := livego.Attach(app, steer, lift)
	if err != nil {
		log.Fatal(err)
	}
	// Keep the simulation across a whole-game rebuild. Plugins and
	// native workers belong to the new process and stay out of the data.
	type checkpoint struct {
		Motion state.Motion
		Ticks  int
	}
	handoff := preview.StateTransfer{
		Schema: "flight.motion-and-ticks",
		Capture: func() ([]byte, error) {
			return json.Marshal(checkpoint{ship.motion, ship.ticks})
		},
		Restore: func(data []byte) error {
			var next checkpoint
			if err := json.Unmarshal(data, &next); err != nil {
				return err
			}
			if err := check(next.Motion); err != nil {
				return err
			}
			if next.Ticks < 0 {
				return errors.New("invalid flight clock")
			}
			ship.motion, ship.ticks = next.Motion, next.Ticks
			return nil
		},
	}
	if err := preview.RunWithState(app, ship.paint, handoff, workers...); err != nil {
		log.Fatal(err)
	}
}

type flight struct {
	core.BasePlugin
	motion      state.Motion
	steer, lift *livego.Function[state.Motion]
	problem     error
	ticks       int
}

func (*flight) ID() string { return "live.flight" }
func (f *flight) Build(app *core.App) error {
	return app.AddSystem(core.FixedUpdate, core.System{
		Name: "live.fly", ReadsRes: core.Types(core.T[*core.InputSnapshot]()),
		Run: func(ctx *core.SystemCtx) {
			keys := ctx.MustResource[*core.InputSnapshot]()
			f.motion.Left = keys.Down(core.DeviceKeyboard, platform.KeyLeft) || keys.Down(core.DeviceKeyboard, platform.KeyA)
			f.motion.Right = keys.Down(core.DeviceKeyboard, platform.KeyRight) || keys.Down(core.DeviceKeyboard, platform.KeyD)
			f.motion.Climb = keys.Down(core.DeviceKeyboard, platform.KeySpace) || keys.Down(core.DeviceMouse, platform.MouseLeft)
			f.motion, f.problem = f.steer.Step(ctx.Context(), f.motion)
			if f.problem == nil {
				f.motion, f.problem = f.lift.Step(ctx.Context(), f.motion)
			}
			f.ticks++
		},
	})
}

// A moving field of stars makes a reset of the host clock visible.
func (f *flight) paint(dst *image.RGBA) error {
	if f.problem != nil {
		return f.problem
	}
	w, h := dst.Rect.Dx(), dst.Rect.Dy()
	u := max(1, min(w, h)/180)
	box := func(x, y, width, height int, c color.RGBA) {
		draw.Draw(dst, image.Rect(x, y, x+width, y+height), image.NewUniform(c), image.Point{}, draw.Src)
	}
	box(0, 0, w, h, color.RGBA{15, 23, 42, 255})
	for i := range 70 {
		x := w - ((i*197+f.ticks*(1+i%3))*u)%(w+4*u)
		box(x, i*83*u%h, u*(1+i%3), u, color.RGBA{130, 157, 205, 255})
	}
	x, y := int(f.motion.X*float64(w)), int(f.motion.Y*float64(h))
	box(x-13*u, y-u, 9*u, 3*u, color.RGBA{255, 135, 81, 255})
	for i := -7; i <= 7; i++ {
		box(x-7*u, y+i*u, (16-2*max(i, -i))*u, u, color.RGBA{226, 240, 249, 255})
	}
	box(x-2*u, y-2*u, 4*u, 4*u, color.RGBA{3, 145, 210, 255})
	return nil
}
