package crowd

import (
	"slices"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/characters/presence"
	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/exact"
	nav "github.com/trogonengine/trogon/navigation"
	"github.com/trogonengine/trogon/worlds/terrain"
)

// joints remembers the entities of everybody's joints, which is only faster
// than to ask. A restored world has others.
//
//god3:world
type joints struct {
	epoch uint64
	of    [][]world.Entity
}

// draw puts the joints of everybody into the pose of the tick.
//
// It writes where the joints are in the world and nothing else. That is not
// part of the state: each tick has it anew from the walk and the script, so
// it may come out of mathematics that differ in the last bit from one
// processor to the next, as those of package anim do.
func (p *Plugin) draw(ctx *core.SystemCtx, w *core.World, s world.Store) {
	at, ok := w.Resource[*State]()
	known, has := w.Resource[*joints]()
	cast, plays := presence.Of(w)
	ground, stands := terrain.Of(w)
	if !ok || !has || !plays || !stands {
		return
	}
	if known.epoch != w.Epoch() || len(known.of) != len(at.Walkers) {
		*known = joints{epoch: w.Epoch(), of: make([][]world.Entity, len(at.Walkers))}
	}
	local, chars := world.Read[world.Transform](ctx, s), world.Read[presence.Character](ctx, s)
	global := world.Write[world.GlobalTransform](ctx, s)
	for i := range at.Walkers {
		e, ok := s.Lookup(PersonID(i))
		if !ok {
			continue
		}
		of := known.of[i]
		if len(of) == 0 || of[0].IsZero() {
			of = cast.Joints(PersonID(i), of[:0])
			if known.of[i] = of; len(of) == 0 || of[0].IsZero() {
				continue // they come at the end of the first tick
			}
		}
		p.pose = slices.Grow(p.pose[:0], len(of))[:len(of)]
		m := p.moment(at, ground, i, chars.Get(e), ctx.Time().TickRate)
		p.poser.Pose(p.pose, *local.Get(e), i%len(p.cfg.People.Presets), &m)
		for k, j := range of {
			if g := global.Get(j); g != nil {
				*g = p.pose[k]
			}
		}
	}
}

type heightSampler interface {
	Height(x, z float32) (float32, bool)
}

// moment is what the pose of a person follows from.
func (p *Plugin) moment(at *State, ground heightSampler, i int, ch *presence.Character, rate int) person.Moment {
	g, a := &at.Walkers[i], &at.Agents[i]
	m := person.Moment{
		Part: float32(g.Part), Walk: float32(g.Walk), Time: float32(at.Tick%36000)/float32(rate) + float32(i),
		Eyes: ch.Eyes, Head: ch.Head,
	}
	level := func(q nav.Point) float64 {
		x, z := p.places.world(q)
		y, _ := ground.Height(x, z)
		return float64(y)
	}
	feet, scale := level(a.Position), 1/size(i)
	sin, cos := exact.Sincos(g.Yaw)
	for k := range g.Feet {
		f := &g.Feet[k]
		x, z := f.At.X-a.Position.X, f.At.Z-a.Position.Z
		// The ground under the whole foot, rather than under one point.
		const wide = .13
		east := (level(nav.Point{X: f.At.X - wide, Z: f.At.Z}) - level(nav.Point{X: f.At.X + wide, Z: f.At.Z})) / (2 * wide)
		south := (level(nav.Point{X: f.At.X, Z: f.At.Z - wide}) - level(nav.Point{X: f.At.X, Z: f.At.Z + wide})) / (2 * wide)
		m.Soles[k] = person.Sole{
			X: float32((float64(x*cos) - float64(z*sin)) * scale), Z: float32((float64(x*sin) + float64(z*cos)) * scale),
			Yaw:    float32(turned(f.Yaw, g.Yaw)),
			Normal: mgl32.Vec3{float32(float64(east*cos) - float64(south*sin)), 1, float32(float64(east*sin) + float64(south*cos))},
			Part:   float32(g.part(k)),
		}
		// A tangent through the ankle can cut straight through a step.
		// Raise the sole until both contact points clear the actual surface.
		// Keep the walker's planted position and the simulation untouched.
		sole := &m.Soles[k]
		heel, ball := sole.Contacts(m.Walk)
		height := func(offset mgl32.Vec3) float64 {
			dx, dz := float64(offset[0])/scale, float64(offset[2])/scale
			q := nav.Point{
				X: f.At.X + float64(dx*cos) + float64(dz*sin),
				Z: f.At.Z - float64(dx*sin) + float64(dz*cos),
			}
			return float64((level(q)-feet)*scale) - float64(offset[1])
		}
		sole.Height = float32(max(height(heel), height(ball)))
	}
	if at.Scene.Act == ActSay && i == speaker {
		m.Gesture = p.line.Gesture(time.Duration(ch.Cursor) * time.Second / time.Duration(rate))
	}
	return m
}
