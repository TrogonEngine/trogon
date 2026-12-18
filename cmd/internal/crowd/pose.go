package crowd

import (
	"slices"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/characters/presence"
	"github.com/trogonengine/core"
	"github.com/trogonengine/core/contracts/world"
	"github.com/trogonengine/core/exact"
	nav "github.com/trogonengine/navigation"
	"github.com/trogonengine/trogon/cmd/internal/crowd/person"
	"github.com/trogonengine/worlds/terrain"
)

// joints remembers the entities of everybody's joints, which is only faster
// than to ask. A restored world has others.
//
//god3:world
type joints struct {
	epoch uint64
	of    [People][]world.Entity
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
	if known.epoch != w.Epoch() {
		*known = joints{epoch: w.Epoch()}
	}
	local, chars := world.Read[world.Transform](ctx, s), world.Read[presence.Character](ctx, s)
	global := world.Write[world.GlobalTransform](ctx, s)
	for i := range People {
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

// moment is what the pose of a person follows from.
func (p *Plugin) moment(at *State, ground *terrain.Map, i int, ch *presence.Character, rate int) person.Moment {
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
			Height: float32((level(f.At) - feet) * scale),
			Normal: mgl32.Vec3{float32(float64(east*cos) - float64(south*sin)), 1, float32(float64(east*sin) + float64(south*cos))},
			Part:   float32(g.part(k)),
		}
	}
	if at.Scene.Act == ActSay && i == speaker {
		m.Gesture = p.line.Gesture(time.Duration(ch.Cursor) * time.Second / time.Duration(rate))
	}
	return m
}
