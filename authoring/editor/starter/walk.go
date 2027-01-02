package starter

import (
	"math"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

const (
	turnSpeed = .003 // radians for each pixel of the mouse
	maxPitch  = 1.45
	stickTurn = 2.5 // radians a second
)

// walker moves the 3D player: an object with physics.character_body and
// map2d.movement, and a child with a camera. W A S D or the arrows walk, Space
// jumps, and the mouse turns: with the right button held, or once a click in
// the window has caught the pointer. On a controller the sticks walk and turn,
// and the bottom face button jumps.
type walker struct {
	g          *game
	pitch      float32
	set        bool // pitch comes from the scene first
	last       [2]float32
	held, lock bool
}

func (k *walker) build(a *core.App, g *game) error {
	k.g = g
	return a.MustResource[world.Systems]().AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{Name: "starter.walk", After: []string{"world.propagate"}, Before: []string{physics.SystemStep},
			ReadsRes: core.Types(core.T[*core.InputSnapshot]()),
			Reads:    core.Types(core.T[map2d.Movement](), core.T[world.Parent](), core.T[gfx.Camera]()),
			Writes:   core.Types(core.T[world.Transform](), core.T[physics.CharacterBody]())},
		Run: k.tick,
	})
}

func (k *walker) tick(ctx *core.SystemCtx, w *core.World, st world.Store) {
	if w != k.g.world {
		return
	}
	in := ctx.MustResource[*core.InputSnapshot]()
	player, eyes, ok := findPlayer(st)
	if !ok {
		return
	}
	if k.g.covered() {
		in = new(core.InputSnapshot) // a screen has the keys
	}
	transforms := world.Write[world.Transform](ctx, st)
	bodies := world.Write[physics.CharacterBody](ctx, st)
	tr, body := transforms.Get(player), bodies.Get(player)
	yaw := heading(tr.Rotation)
	dx, dy := k.turn(in)
	dx, dy = dx*turnSpeed, dy*turnSpeed
	rate := float32(stickTurn) / float32(ctx.Time().TickRate)
	dx, dy = dx+in.Axis(platform.PadRightX)*rate, dy+in.Axis(platform.PadRightY)*rate
	yaw -= dx
	tr.Rotation = mgl32.QuatRotate(yaw, mgl32.Vec3{0, 1, 0})
	if eyes != (world.Entity{}) {
		look := transforms.Get(eyes)
		if !k.set {
			f := look.Rotation.Rotate(mgl32.Vec3{0, 0, -1})
			k.pitch, k.set = float32(math.Asin(float64(max(-1, min(1, f[1]))))), true
		}
		k.pitch = max(-maxPitch, min(maxPitch, k.pitch-dy))
		look.Rotation = mgl32.QuatRotate(k.pitch, mgl32.Vec3{1, 0, 0})
	}

	m := map2d.GetMovement(st, player)
	down := func(keys ...platform.Key) (v float32) {
		for _, key := range keys {
			if in.Down(core.DeviceKeyboard, key) {
				v = 1
			}
		}
		return v
	}
	step := mgl32.Vec3{down(platform.KeyD, platform.KeyRight) - down(platform.KeyA, platform.KeyLeft) + in.Axis(platform.PadLeftX), 0,
		down(platform.KeyS, platform.KeyDown) - down(platform.KeyW, platform.KeyUp) + in.Axis(platform.PadLeftY)}
	if step.Len() > 1 {
		step = step.Normalize()
	}
	step = tr.Rotation.Rotate(step.Mul(m.Speed))
	fall := body.Velocity[1]
	if body.OnFloor {
		fall = 0
		if in.Pressed(core.DeviceKeyboard, platform.KeySpace) || in.Pressed(core.DeviceGamepad, platform.PadSouth) {
			fall = m.JumpSpeed
		}
	}
	fall = m.ApplyGravity(fall, 1/float32(ctx.Time().TickRate))
	body.Velocity = mgl32.Vec3{step[0], fall, step[2]}
}

// turn is how far the mouse asks to look around, in pixels.
func (k *walker) turn(in *core.InputSnapshot) (dx, dy float32) {
	for _, ev := range in.Events() {
		if ev.Kind == core.InputMotion && ev.Source == core.SourceAgent {
			return in.Motion()
		}
	}
	if k.g.lock != nil {
		if on := k.lock; !in.Focused() || in.Pressed(core.DeviceKeyboard, platform.KeyEscape) {
			k.lock = false
			if on {
				k.g.lock(false)
			}
		} else if !on && in.Pressed(core.DeviceMouse, platform.MouseLeft) {
			k.lock = true
			k.g.lock(true)
		}
		if k.lock {
			k.held = false
			return in.Motion()
		}
	}
	x, y := in.Pointer()
	held := in.Down(core.DeviceMouse, platform.MouseRight)
	if held && k.held {
		dx, dy = x-k.last[0], y-k.last[1]
	}
	k.held, k.last = held, [2]float32{x, y}
	return dx, dy
}

// findPlayer returns the first character body and the camera under it.
func findPlayer(st world.Store) (player, eyes world.Entity, ok bool) {
	for i := range st.Len() {
		if e := st.At(i); st.Has(e, physics.CharacterBodyComponentID) && st.Has(e, world.TransformComponentID) {
			player, ok = e, true
			break
		}
	}
	if !ok {
		return
	}
	id := st.ID(player)
	for i := range st.Len() {
		e := st.At(i)
		if p, child := st.Get(e, world.ParentComponentID).(*world.Parent); child && p.Entity == id && st.Has(e, gfx.CameraComponentID) {
			return player, e, true
		}
	}
	return
}

func heading(q mgl32.Quat) float32 {
	f := q.Rotate(mgl32.Vec3{0, 0, -1})
	return float32(math.Atan2(float64(-f[0]), float64(-f[2])))
}

// camera is what the first camera of the scene sees.
func camera(st world.Store, aspect float32) (gfx.View, bool) {
	for i := range st.Len() {
		e := st.At(i)
		c, ok := st.Get(e, gfx.CameraComponentID).(*gfx.Camera)
		if !ok {
			continue
		}
		pose, ok := world.WorldTransform(st, e)
		if !ok {
			continue
		}
		inv := pose.Rotation.Inverse()
		look, at := inv.Mat4(), inv.Rotate(pose.Position.Mul(-1))
		look[12], look[13], look[14] = at[0], at[1], at[2]
		return gfx.View{View: look, Proj: gfx.PerspectiveReverseZ(c.FovY, aspect, c.Near),
			Clear: gfx.Color{R: float64(c.Clear[0]), G: float64(c.Clear[1]), B: float64(c.Clear[2]), A: 1}}, true
	}
	return gfx.View{}, false
}
