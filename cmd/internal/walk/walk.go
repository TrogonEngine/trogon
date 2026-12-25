// Package walk is a small third-person game on the engine's test scene: a
// character you walk, run and jump around with the keyboard or a controller,
// on mesh and box colliders, followed by a camera you turn.
// cmd/window runs it with -walk; its integration tests drive it with
// injected input.
//
// Controls:
//
//	W A S D           move, relative to the camera
//	Shift             run
//	Space             jump
//	Q E, Left Right   turn the camera
//	Up Down           tilt the camera
//	mouse drag        turn and tilt the camera (either button)
//	Tab               mouse look: lock the pointer and turn without a button
//	wheel             zoom
//	R                 back to the start
//
// On a controller the left stick moves, the right one turns the camera, the
// bottom face button jumps, the right trigger runs, the d-pad zooms and View
// (Create on PlayStation) goes back to the start.
//
// The level is the test scene (its floor, cubes and sphere collide through
// mesh colliders on the meshes they draw), plus stairs up to one cube and
// a ramp up to another, both box colliders. From the cube tops the
// floating cubes are a jump away.
//
// All of it runs in FixedUpdate on the play world [WorldName]: the
// controls before physics.step, the camera and the character's visuals
// after it. The scene renderer blends each entity from its pose at the
// end of the previous tick to the current one, so motion stays smooth on
// a display faster than the tick rate (60 Hz). Respawning with R moves the
// character with world.Store.Teleport, so it does not sweep back.
package walk

import (
	"fmt"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/render/testscene"
)

// WorldName is the play world the game creates and runs in.
const WorldName = "play:walk"

// Start is where the character's feet are at the start.
var Start = mgl32.Vec3{-7.5, 0.05, 5} // in front of the clear lane past the cubes

// Tuning.
const (
	walkSpeed  = 5   // m/s
	runSpeed   = 8   // m/s
	groundAcc  = 50  // m/s², towards the wished speed
	airAcc     = 12  // m/s²
	gravity    = 20  // m/s²
	jumpSpeed  = 8   // m/s: about 1.6 m high
	graceTicks = 6   // a jump counts this many ticks after leaving a floor, or before landing
	turnSpeed  = 2.5 // rad/s, keys and stick
	zoomSpeed  = 6   // m/s, d-pad
	mouseTurn  = 0.005
	fallLimit  = -20 // m: below this the character goes back to the start

	charLayer = 1 << 1 // the character's layer; the camera's cast ignores it
)

// Plugin is the game. It needs the world store, physics and the scene
// renderer (for the gfx components); the asset registry serves the test
// scene's meshes, as cmd/window and the tests set it up.
type Plugin struct {
	core.BasePlugin

	char, body, visor, cam world.Entity

	// Simulation state, written in FixedUpdate.
	yaw, pitch, dist float32 // the camera's orbit round the character
	facing           float32 // the character's heading, radians about +Y
	sinceFloor       int     // ticks since the character was last on a floor
	sinceJump        int     // ticks since Space was pressed
	jumps            uint64
	looking          bool // mouse look is on (Tab)
}

// New returns the game.
func New() *Plugin {
	return &Plugin{yaw: -math.Pi / 2, pitch: 0.35, dist: 6, facing: math.Pi / 2, sinceFloor: graceTicks + 1, sinceJump: graceTicks + 1}
}

// ID implements [core.Plugin].
func (*Plugin) ID() string { return "example.walk" }

// Requires implements [core.Plugin].
func (*Plugin) Requires() []core.Capability {
	return []core.Capability{world.Capability, physics.Capability, gfx.CapRenderer}
}

// Jumps returns how many jumps the character has made.
func (p *Plugin) Jumps() uint64 { return p.jumps }

// Character returns the character's entity in [WorldName].
func (p *Plugin) Character() world.Entity { return p.char }

// Build adds the systems.
func (p *Plugin) Build(app *core.App) error {
	systems, ok := app.Resource[world.Systems]()
	if !ok {
		return fmt.Errorf("walk: no world.Systems resource")
	}
	if err := systems.AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{
			Name:     "example.walk.control",
			After:    []string{"world.propagate"},
			Before:   []string{physics.SystemStep},
			ReadsRes: core.Types(core.T[*core.InputSnapshot]()),
			Writes:   core.Types(core.T[physics.CharacterBody](), core.T[world.Transform]()),
		},
		Run: p.control,
	}); err != nil {
		return err
	}
	// Mouse look locks the pointer, so motion does not stop at the
	// window's edge. A presentation step: it follows the simulation's
	// state, once per frame.
	if err := app.AddSystem(core.Update, core.System{
		Name:     "example.walk.pointer",
		ReadsRes: core.Types(core.T[platform.Window]()),
		Run: func(ctx *core.SystemCtx) {
			if win, ok := ctx.Resource[platform.Window](); ok {
				win.SetPointerLocked(p.looking)
			}
		},
	}); err != nil {
		return err
	}
	return systems.AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{
			Name:   "example.walk.follow",
			After:  []string{physics.SystemStep},
			Before: []string{"world.flush"},
			Reads:  core.Types(core.T[physics.CharacterBody]()),
			Writes: core.Types(core.T[world.Transform](), core.T[world.GlobalTransform]()),
			// The camera casts through the world's physics.Space, which
			// no system declares; its queries share scratch.
			Alone: true,
		},
		Run: p.follow,
	})
}

// Init creates the play world and builds the level in it.
func (p *Plugin) Init(app *core.App) error {
	w, err := app.CreateWorld(core.WorldConfig{Name: WorldName, Mode: core.WorldPlay})
	if err != nil {
		return err
	}
	s, ok := world.StoreOf(w)
	if !ok {
		return fmt.Errorf("walk: world %q has no store", WorldName)
	}
	return p.level(s)
}

func id(n int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("0193a000-0000-7000-8000-%012x", 0x2000+n))
}

// level spawns the test scene with colliders, the stairs, the ramp, the
// character and its visuals.
func (p *Plugin) level(s world.Store) error {
	if err := testscene.Spawn(s); err != nil {
		return err
	}
	// The scene's objects collide as the meshes they draw.
	for i := range testscene.Placements() {
		e, ok := s.Lookup(testscene.EntityID(i))
		if !ok {
			return fmt.Errorf("walk: no placement %d", i)
		}
		// Read the mesh before Add: adding a component moves the entity's
		// components, so a pointer taken before it is stale after.
		mesh := s.Get(e, gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Mesh
		c, err := s.Add(e, physics.ColliderComponentID)
		if err != nil {
			return err
		}
		c.(*physics.Collider).Shape = physics.ShapeMesh
		c.(*physics.Collider).Mesh = mesh
	}
	if sun, ok := s.Lookup(testscene.EntityID(-2)); ok {
		s.Get(sun, gfx.SunComponentID).(*gfx.Sun).Shadows = true
	}
	cam, ok := s.Lookup(testscene.EntityID(-1))
	if !ok {
		return fmt.Errorf("walk: no camera")
	}
	p.cam = cam

	cube := testscene.MeshGUID(testscene.ShapeCube).UUID()
	n := 0
	// box spawns a box collider drawn as the scene's cube (which spans -1
	// to 1, so the scale is the half size).
	box := func(center, half mgl32.Vec3, rot mgl32.Quat, color mgl32.Vec4) error {
		n++
		e, err := spawn(s, id(n), world.Transform{Position: center, Rotation: rot, Scale: half})
		if err != nil {
			return err
		}
		if err := addMesh(s, e, cube, color); err != nil {
			return err
		}
		c, err := s.Add(e, physics.ColliderComponentID)
		if err != nil {
			return err
		}
		c.(*physics.Collider).HalfExtents = mgl32.Vec3{1, 1, 1}
		return nil
	}
	// Stairs up to the grounded cube at (-5.5, -1.1), whose top is at 1.4
	// and whose -X face is at -6.2: six 0.233 m steps, 0.4 m deep.
	for i := range 6 {
		top := 1.4 * float32(i+1) / 6
		if err := box(mgl32.Vec3{-8.6 + 0.4*float32(i) + 0.2, top / 2, -1.1}, mgl32.Vec3{0.2, top / 2, 0.7},
			mgl32.QuatIdent(), mgl32.Vec4{0.8, 0.75, 0.6, 1}); err != nil {
			return err
		}
	}
	// A 27 degree ramp from the floor's edge up to the grounded cube at
	// (5.5, -3.3), whose +X face is at 6.2.
	lo, hi := mgl32.Vec3{9, 0, -3.3}, mgl32.Vec3{6.2, 1.4, -3.3}
	along := lo.Sub(hi)
	angle := float32(math.Atan2(float64(along[1]), float64(along[0])))
	rot := mgl32.QuatRotate(angle, mgl32.Vec3{0, 0, 1})
	up := rot.Rotate(mgl32.Vec3{0, 1, 0})
	if err := box(hi.Add(lo).Mul(0.5).Sub(up.Mul(0.1)), mgl32.Vec3{along.Len() / 2, 0.1, 0.7}, rot,
		mgl32.Vec4{0.6, 0.75, 0.8, 1}); err != nil {
		return err
	}

	// The character, and its visuals: a body and a visor that shows where
	// it faces. They are separate roots, placed after each physics step.
	char, err := spawn(s, id(100), world.Transform{Position: Start, Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}})
	if err != nil {
		return err
	}
	b, err := s.Add(char, physics.CharacterBodyComponentID)
	if err != nil {
		return err
	}
	b.(*physics.CharacterBody).Layer = charLayer
	p.char = char
	if p.body, err = spawn(s, id(101), world.IdentityTransform()); err != nil {
		return err
	}
	if err := addMesh(s, p.body, testscene.MeshGUID(testscene.ShapeSphere).UUID(), mgl32.Vec4{1, 0.5, 0.1, 1}); err != nil {
		return err
	}
	if p.visor, err = spawn(s, id(102), world.IdentityTransform()); err != nil {
		return err
	}
	return addMesh(s, p.visor, cube, mgl32.Vec4{0.1, 0.12, 0.2, 1})
}

func spawn(s world.Store, id uuid.UUID, tr world.Transform) (world.Entity, error) {
	e, err := s.Spawn(id)
	if err != nil {
		return e, err
	}
	t, err := s.Add(e, world.TransformComponentID)
	if err != nil {
		return e, err
	}
	*t.(*world.Transform) = tr
	return e, nil
}

func addMesh(s world.Store, e world.Entity, mesh uuid.UUID, color mgl32.Vec4) error {
	m, err := s.Add(e, gfx.MeshInstanceComponentID)
	if err != nil {
		return err
	}
	*m.(*gfx.MeshInstance) = gfx.MeshInstance{Mesh: mesh, Color: color}
	return nil
}

func key(in *core.InputSnapshot, keys ...platform.Key) float32 {
	for _, k := range keys {
		if in.Down(core.DeviceKeyboard, k) {
			return 1
		}
	}
	return 0
}

func button(in *core.InputSnapshot, code uint16) float32 {
	if in.Down(core.DeviceGamepad, code) {
		return 1
	}
	return 0
}

// control turns the camera and sets the character's velocity from the
// input, before physics moves it.
func (p *Plugin) control(ctx *core.SystemCtx, w *core.World, s world.Store) {
	if w.Name() != WorldName {
		return
	}
	in := ctx.MustResource[*core.InputSnapshot]()
	b := world.Write[physics.CharacterBody](ctx, s).Get(p.char)
	t := world.Write[world.Transform](ctx, s).Get(p.char)
	if b == nil || t == nil {
		return
	}
	dt := 1 / float32(max(ctx.Time().TickRate, 1))

	// The camera.
	p.yaw += float32(float32(key(in, platform.KeyQ, platform.KeyLeft)-key(in, platform.KeyE, platform.KeyRight)) * float32(turnSpeed*dt))
	p.pitch += float32(float32(key(in, platform.KeyUp)-key(in, platform.KeyDown)) * float32(turnSpeed*dt))
	p.yaw -= float32(in.Axis(platform.PadRightX) * float32(turnSpeed*dt))
	p.pitch += float32(in.Axis(platform.PadRightY) * float32(turnSpeed*dt))
	if in.Pressed(core.DeviceKeyboard, platform.KeyTab) {
		p.looking = !p.looking
	}
	if p.looking || in.Down(core.DeviceMouse, platform.MouseLeft) || in.Down(core.DeviceMouse, platform.MouseRight) {
		dx, dy := in.Motion()
		p.yaw -= float32(dx * mouseTurn)
		p.pitch += float32(dy * mouseTurn)
	}
	p.pitch = min(max(p.pitch, -0.2), 1.3)
	_, wheel := in.Scroll()
	zoom := button(in, platform.PadUp) - button(in, platform.PadDown)
	p.dist = min(max(p.dist-float32(wheel*0.5)-float32(zoom*float32(zoomSpeed*dt)), 2.5), 14)

	if in.Pressed(core.DeviceKeyboard, platform.KeyR) || in.Pressed(core.DeviceGamepad, platform.PadBack) || t.Position[1] < fallLimit {
		t.Position, b.Velocity = Start, mgl32.Vec3{}
		for _, e := range [...]world.Entity{p.char, p.body, p.visor, p.cam} {
			_ = s.Teleport(e) // a jump: draw it there, not sweeping back
		}
		return
	}

	// The wished horizontal velocity, relative to the camera: it looks
	// along -(sin yaw, cos yaw) on the ground.
	sy, cy := float32(math.Sin(float64(p.yaw))), float32(math.Cos(float64(p.yaw)))
	fwd := key(in, platform.KeyW) - key(in, platform.KeyS) - in.Axis(platform.PadLeftY)
	side := key(in, platform.KeyD) - key(in, platform.KeyA) + in.Axis(platform.PadLeftX)
	wx := float32(-sy*fwd) + float32(-cy*side)
	wz := float32(-cy*fwd) + float32(sy*side)
	speed := float32(walkSpeed)
	if in.Down(core.DeviceKeyboard, platform.KeyLeftShift) || in.Down(core.DeviceKeyboard, platform.KeyRightShift) || in.Down(core.DeviceGamepad, platform.PadRT) {
		speed = runSpeed
	}
	if l := float32(math.Sqrt(float64(float32(wx*wx) + float32(wz*wz)))); l > 0 {
		speed *= min(l, 1) // half a stick walks at half the speed
		wx, wz = float32(wx/l)*speed, float32(wz/l)*speed
	}
	acc := float32(airAcc)
	if b.OnFloor {
		acc = groundAcc
	}
	b.Velocity[0] = approach(b.Velocity[0], wx, float32(acc*dt))
	b.Velocity[2] = approach(b.Velocity[2], wz, float32(acc*dt))

	// Gravity and jumping, with a little grace on both sides of a floor.
	if b.OnFloor {
		p.sinceFloor = 0
	} else {
		p.sinceFloor++
	}
	if in.Pressed(core.DeviceKeyboard, platform.KeySpace) || in.Pressed(core.DeviceGamepad, platform.PadSouth) {
		p.sinceJump = 0
	} else {
		p.sinceJump++
	}
	b.Velocity[1] -= float32(gravity * dt)
	if p.sinceJump <= graceTicks && p.sinceFloor <= graceTicks {
		b.Velocity[1] = jumpSpeed
		p.sinceJump, p.sinceFloor = graceTicks+1, graceTicks+1
		p.jumps++
	}
}

func approach(v, target, step float32) float32 {
	if v < target {
		return min(v+step, target)
	}
	return max(v-step, target)
}

// follow turns the character towards where it moves, places its visuals
// on it and the camera behind it, after physics moved it.
func (p *Plugin) follow(ctx *core.SystemCtx, w *core.World, s world.Store) {
	if w.Name() != WorldName {
		return
	}
	bodies := world.Read[physics.CharacterBody](ctx, s)
	locals := world.Write[world.Transform](ctx, s)
	globals := world.Write[world.GlobalTransform](ctx, s)
	b, t := bodies.Get(p.char), locals.Get(p.char)
	if b == nil || t == nil {
		return
	}
	dt := 1 / float32(max(ctx.Time().TickRate, 1))
	pos := t.Position

	// Face the way it moves, turning at most 12 rad/s.
	if vx, vz := b.Velocity[0], b.Velocity[2]; float32(vx*vx)+float32(vz*vz) > 0.25 {
		want := float32(math.Atan2(float64(vx), float64(vz)))
		d := float32(math.Remainder(float64(want-p.facing), 2*math.Pi))
		step := float32(12 * dt)
		p.facing += min(max(d, -step), step)
	}
	face := mgl32.QuatRotate(p.facing, mgl32.Vec3{0, 1, 0})
	t.Rotation = face
	place := func(e world.Entity, tr world.Transform) {
		if l := locals.Get(e); l != nil {
			*l = tr
		}
		if g := globals.Get(e); g != nil {
			*g = world.GlobalTransform{Position: tr.Position, Rotation: tr.Rotation, Scale: tr.Scale}
		}
	}
	if g := globals.Get(p.char); g != nil {
		g.Rotation = face
	}
	// The body: the sphere mesh, radius 1, squashed to the capsule's size.
	place(p.body, world.Transform{Position: pos.Add(mgl32.Vec3{0, 0.9, 0}), Rotation: face, Scale: mgl32.Vec3{0.32, 0.9, 0.32}})
	place(p.visor, world.Transform{Position: pos.Add(face.Rotate(mgl32.Vec3{0, 1.45, 0.27})), Rotation: face,
		Scale: mgl32.Vec3{0.16, 0.06, 0.06}})

	// The camera orbits a point above the feet, pulled in when the level
	// is in the way.
	target := pos.Add(mgl32.Vec3{0, 1.5, 0})
	sp, cp := float32(math.Sin(float64(p.pitch))), float32(math.Cos(float64(p.pitch)))
	sy, cy := float32(math.Sin(float64(p.yaw))), float32(math.Cos(float64(p.yaw)))
	dir := mgl32.Vec3{float32(cp * sy), sp, float32(cp * cy)}
	dist := p.dist
	if space, ok := physics.SpaceOf(w); ok {
		if h, hit := space.SphereCast(target, 0.25, dir, p.dist, physics.AllLayers&^charLayer); hit {
			dist = max(h.Distance-0.05, 0.3)
		}
	}
	eye := target.Add(dir.Mul(dist))
	rot := mgl32.QuatRotate(p.yaw, mgl32.Vec3{0, 1, 0}).Mul(mgl32.QuatRotate(-p.pitch, mgl32.Vec3{1, 0, 0}))
	place(p.cam, world.Transform{Position: eye, Rotation: rot, Scale: mgl32.Vec3{1, 1, 1}})
}
