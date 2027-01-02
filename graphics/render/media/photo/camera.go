package photo

import (
	"fmt"
	"math"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// Options are for one visit to the photo mode.
type Options struct {
	// Subject is what the camera stays near, such as the player, in world
	// space. nil is where the camera is.
	Subject *mgl32.Vec3
	// MaxDistance is how far from the subject the camera can go, in metres.
	// 0 means 10. A camera that starts further away can go as far as that.
	MaxDistance float32
	// Speed is in metres per second. 0 means 3.
	Speed float32
	// Space makes the camera stop at colliders on Layers and slide along
	// them. nil lets it pass through everything. Leave out the player's
	// layer. Layers 0 means all.
	Space  physics.Space
	Layers uint32
	// Radius is the camera's size for that. 0 means 0.2.
	Radius float32
}

// Controls are what the player does in a frame.
type Controls struct {
	// Right, Up and Forward go from -1 to 1. Up is the world's.
	Right, Up, Forward float32
	// Yaw turns to the right, Pitch up and Roll clockwise, in radians.
	Yaw, Pitch, Roll float32
	// Zoom narrows the field of view, in radians.
	Zoom float32
}

// Settings are what a photo mode's panel can show and change.
type Settings struct {
	Speed float32 // metres per second, from 0.1 to 100
	FOV   float32 // vertical, in radians, from 0.1 to 2.4
	Roll  float32 // clockwise, in radians, from -π to π
	// FStop and FocusDistance are the depth of field, as in [gfx.Lens]: a
	// smaller FStop blurs more. Both start as the game's, and 0 is sharp
	// everywhere.
	FStop, FocusDistance float32
}

const (
	maxPitch       = math.Pi/2 - .01
	minFOV, maxFOV = .1, 2.4
	skin           = .01 // the gap that is kept to a collider
)

type camera struct {
	Options
	Settings
	subject    mgl32.Vec3
	pos        mgl32.Vec3
	yaw, pitch float32
}

func newCamera(v *gfx.View, o Options) (*camera, error) {
	if v.Proj[11] != -1 || !(v.Proj[5] > 0) {
		return nil, ErrNoView
	}
	for _, x := range []*float32{&o.MaxDistance, &o.Speed, &o.Radius} {
		if !(*x >= 0) || math.IsInf(float64(*x), 0) {
			return nil, fmt.Errorf("photo: invalid options %+v", o)
		}
	}
	c := &camera{Options: o}
	pose := v.View.Inv()
	right, up, back := pose.Col(0).Vec3(), pose.Col(1).Vec3(), pose.Col(2).Vec3()
	c.pos = pose.Col(3).Vec3()
	c.pitch = float32(math.Asin(float64(mgl32.Clamp(-back[1], -1, 1))))
	c.yaw = float32(math.Atan2(float64(-back[0]), float64(back[2])))
	level := c.basis(0)
	c.Roll = float32(math.Atan2(float64(-right.Dot(level.Col(1))), float64(up.Dot(level.Col(1)))))
	c.FOV = float32(2 * math.Atan(1/float64(v.Proj[5])))
	c.FStop, c.FocusDistance = v.Lens.FStop, v.Lens.FocusDistance
	if c.Settings.Speed = o.Speed; o.Speed == 0 {
		c.Settings.Speed = 3
	}
	if c.MaxDistance == 0 {
		c.MaxDistance = 10
	}
	if c.Radius == 0 {
		c.Radius = .2
	}
	if c.Layers == 0 {
		c.Layers = physics.AllLayers
	}
	if c.subject = c.pos; o.Subject != nil {
		c.subject = *o.Subject
	}
	c.MaxDistance = max(c.MaxDistance, c.pos.Sub(c.subject).Len())
	if !(c.pos.Sub(c.subject).Len() < math.MaxFloat32) {
		return nil, fmt.Errorf("photo: invalid subject %v", c.subject)
	}
	return c, nil
}

// basis is the camera's rotation: right, up and back.
func (c *camera) basis(roll float32) mgl32.Mat3 {
	return mgl32.Rotate3DY(-c.yaw).Mul3(mgl32.Rotate3DX(c.pitch)).Mul3(mgl32.Rotate3DZ(-roll))
}

func (c *camera) apply(v *gfx.View) {
	b := c.basis(c.Roll)
	v.View = b.Transpose().Mat4().Mul4(mgl32.Translate3D(-c.pos[0], -c.pos[1], -c.pos[2]))
	f := float32(1 / math.Tan(float64(c.FOV)/2))
	v.Proj[0] *= f / v.Proj[5]
	v.Proj[5] = f
	v.Lens.FStop, v.Lens.FocusDistance = c.FStop, c.FocusDistance
	v.Lens.MotionBlur = 0 // nothing moves but the camera
}

func (c *camera) move(in Controls, dt time.Duration) {
	c.yaw = wrap(c.yaw + finite(in.Yaw))
	c.pitch = mgl32.Clamp(c.pitch+finite(in.Pitch), -maxPitch, maxPitch)
	c.Roll = wrap(c.Roll + finite(in.Roll))
	c.FOV = mgl32.Clamp(c.FOV-finite(in.Zoom), minFOV, maxFOV)

	b := c.basis(0)
	dir := b.Col(0).Mul(finite(in.Right)).Add(b.Col(2).Mul(-finite(in.Forward))).Add(mgl32.Vec3{0, finite(in.Up), 0})
	if l := dir.Len(); l > 1 {
		dir = dir.Mul(1 / l)
	}
	step := dir.Mul(c.Settings.Speed * float32(min(dt, time.Second/4).Seconds()))
	if step.Len() == 0 {
		return
	}
	to := c.within(c.pos.Add(step))
	if c.Space == nil {
		c.pos = to
		return
	}
	// Both ends of a step are in the limit, so all of it is. A slide along a
	// wall can end outside and is then left out.
	step = to.Sub(c.pos)
	for range 3 {
		at, normal, blocked := c.sweep(step)
		if at.Sub(c.subject).Len() > c.MaxDistance*1.0001 {
			return
		}
		step = step.Sub(at.Sub(c.pos))
		c.pos = at
		if !blocked {
			return
		}
		step = step.Sub(normal.Mul(step.Dot(normal)))
	}
}

// sweep returns how far the camera gets along step and what stops it.
func (c *camera) sweep(step mgl32.Vec3) (at, normal mgl32.Vec3, blocked bool) {
	l := step.Len()
	if l < 1e-5 {
		return c.pos, mgl32.Vec3{}, false
	}
	dir := step.Mul(1 / l)
	hit, ok := c.Space.SphereCast(c.pos, c.Radius, dir, l+skin, c.Layers)
	if !ok || hit.Distance == 0 && c.inside() {
		return c.pos.Add(step), mgl32.Vec3{}, false
	}
	return c.pos.Add(dir.Mul(mgl32.Clamp(hit.Distance-skin, 0, l))), hit.Normal, true
}

// inside reports whether the camera is in a collider, as a game's own camera
// can be. It may then move freely until it is out.
func (c *camera) inside() bool {
	return len(c.Space.OverlapSphere(c.pos, c.Radius-skin/2, physics.Filter{Mask: c.Layers}, nil)) > 0
}

func (c *camera) within(p mgl32.Vec3) mgl32.Vec3 {
	d := p.Sub(c.subject)
	if l := d.Len(); l > c.MaxDistance {
		return c.subject.Add(d.Mul(c.MaxDistance / l))
	}
	return p
}

// Move moves the camera by what the player did in a frame of length dt.
// Outside the photo mode it does nothing.
func (p *Plugin) Move(in Controls, dt time.Duration) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cam == nil || in == (Controls{}) {
		return
	}
	p.cam.move(in, dt)
	p.packets.Invalidate()
}

// Settings returns the camera's settings, or none outside the photo mode.
func (p *Plugin) Settings() Settings {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cam == nil {
		return Settings{}
	}
	return p.cam.Settings
}

// Set changes the camera's settings. They are limited to their ranges.
func (p *Plugin) Set(s Settings) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.cam == nil {
		return
	}
	p.cam.Settings = Settings{
		Speed: mgl32.Clamp(finite(s.Speed), .1, 100), FOV: mgl32.Clamp(finite(s.FOV), minFOV, maxFOV), Roll: wrap(finite(s.Roll)),
		FStop: max(finite(s.FStop), 0), FocusDistance: max(finite(s.FocusDistance), 0),
	}
	p.packets.Invalidate()
}

func finite(v float32) float32 {
	if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
		return 0
	}
	return v
}

func wrap(a float32) float32 { return float32(math.Remainder(float64(a), 2*math.Pi)) }
