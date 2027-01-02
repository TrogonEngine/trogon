package presence

import (
	"errors"
	"fmt"
	"maps"
	"math"
	"uuid"

	anim "github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/simulation/physics/ragdoll"
)

// SystemAnimate is the FixedUpdate system that puts the joints of every
// character whose rig has clips into the pose of the tick, after
// world.propagate. It writes where they are in the world, and where the
// parts attached to them are, and nothing else: that is not state, and
// each tick has it anew from the components. What a [ragdoll.Ragdoll] has of
// a joint it leaves to it. It is there only when a rig
// has Motion and the Config is not Still.
const SystemAnimate = "characters.animate"

// Gait is a clip that a character plays at a speed.
type Gait struct {
	Clip string
	// Speed, in metres per second, is the one at which the clip plays at
	// its own pace.
	Speed float32
}

// The gait of a rig without one: the clips with these names that it has.
var defaultGait = []Gait{{"idle", 0}, {"walk", 1.4}, {"run", 3.5}}

// defaultFade is how long a motion fades in and out whose clip has no Fade
// of its own, in clip ticks.
const defaultFade = 12

// motion is the clips of a rig, ready to play.
type motion struct {
	rig   *anim.Rig
	gait  []gaitClip // slowest first
	clips map[core.Text]uint16
}

type gaitClip struct {
	clip         uint16
	speed, ticks float64 // ticks is the clip's length
}

// newMotion checks the clips of a rig. It is nil for a rig without any.
func newMotion(in *Rig) (*motion, error) {
	if in.Motion == nil {
		if in.Gait != nil {
			return nil, errors.New("it has a gait and no motion")
		}
		return nil, nil
	}
	r := in.Motion
	if err := r.Validate(); err != nil {
		return nil, fmt.Errorf("motion: %w", err)
	}
	if len(r.Joints) != len(in.Joints) {
		return nil, fmt.Errorf("motion has %d joints and the skeleton %d", len(r.Joints), len(in.Joints))
	}
	for i, j := range r.Joints {
		if j.Parent != in.Joints[i].Parent {
			return nil, fmt.Errorf("motion joint %d has parent %d, and joint %q %d", i, j.Parent, in.Joints[i].Name, in.Joints[i].Parent)
		}
	}
	m := &motion{rig: r, clips: map[core.Text]uint16{}}
	for i, c := range r.Clips {
		name, err := label(c.Name)
		if err != nil {
			return nil, fmt.Errorf("motion clip %d %q: %w", i, c.Name, err)
		}
		if _, ok := m.clips[name]; !ok {
			m.clips[name] = uint16(i)
		}
	}
	gait := in.Gait
	if gait == nil {
		for _, g := range defaultGait {
			if _, ok := m.clips[core.MustText(g.Clip)]; ok {
				gait = append(gait, g)
			}
		}
		if gait == nil {
			gait = []Gait{{Clip: r.Clips[0].Name}}
		}
	}
	for i, g := range gait {
		name, err := core.NewText(g.Clip)
		c, ok := m.clips[name]
		switch {
		case err != nil || !ok:
			return nil, fmt.Errorf("gait %d: motion has no clip %q", i, g.Clip)
		case !(g.Speed >= 0) || !finite(g.Speed):
			return nil, fmt.Errorf("gait %d %q: speed %v", i, g.Clip, g.Speed)
		case i > 0 && !(g.Speed > gait[i-1].Speed):
			return nil, fmt.Errorf("gait %d %q is not faster than the one before", i, g.Clip)
		}
		m.gait = append(m.gait, gaitClip{c, float64(g.Speed), float64(r.Clips[c].Duration)})
	}
	return m, nil
}

// at is where a speed falls in the gait: between clip k and the next, w of
// the way, and how much faster than its own pace the slowest or fastest
// clip plays beyond the gait's speeds.
func (m *motion) at(speed float32) (k int, w, pace float64) {
	s, g := float64(speed), m.gait
	if !(s > 0) || !finite(speed) {
		s = 0
	}
	for k+1 < len(g) && s > g[k+1].speed {
		k++
	}
	switch {
	case s < g[k].speed:
		return k, 0, s / g[k].speed
	case k == len(g)-1:
		if g[k].speed > 0 {
			return k, 0, s / g[k].speed
		}
		return k, 0, 1
	}
	return k, (s - g[k].speed) / (g[k+1].speed - g[k].speed), 1
}

// step is how far one tick takes a clip, in 16.16 clip ticks of 1/60 s.
func step(rate int) uint64 { return 60 * anim.One / uint64(rate) }

// advance moves the gait and the motion of a character on by a tick.
func (m *motion) advance(ch *Character, rate int) {
	k, w, pace := m.at(ch.Speed)
	cycle := m.gait[k].ticks
	if w > 0 {
		cycle += float64(w * (m.gait[k+1].ticks - cycle))
	}
	// The part of a turn of the cycle in a tick, in 2⁻³² of one. Whole
	// turns are left out, so that no speed is too large to convert.
	turn := float64(60*pace) / float64(float64(rate)*cycle)
	turn -= math.Floor(turn)
	ch.Stride = (ch.Stride + uint64(float64(turn*(1<<32)))) % (1 << 32)

	if ch.Again || ch.Moving != ch.Motion {
		m.leave(ch)
		ch.Moving, ch.Moved, ch.Again = ch.Motion, 0, false
	} else if c, ok := m.clips[ch.Moving]; ok {
		ch.Moved = m.next(c, ch.Moved, rate)
	} else {
		ch.Moved = 0
	}
	if c, ok := m.clips[ch.Left]; ok {
		if left := min(ch.Fading, m.shown(c, ch.LeftAt)); left > step(rate) {
			ch.LeftAt, ch.Fading = m.next(c, ch.LeftAt, rate), left-step(rate)
			return
		}
	}
	ch.Left, ch.LeftAt, ch.Fading = 0, 0, 0
}

// leave lets the motion that plays fade out from where it is. There is room
// for one, so of two that go the one that shows more stays.
func (m *motion) leave(ch *Character) {
	c, ok := m.clips[ch.Moving]
	if !ok {
		return
	}
	n := m.shown(c, ch.Moved)
	if l, ok := m.clips[ch.Left]; ok && n*m.fade(l) <= min(ch.Fading, m.shown(l, ch.LeftAt))*m.fade(c) {
		return
	}
	ch.Left, ch.LeftAt, ch.Fading = ch.Moving, ch.Moved, n
}

// fade is how long a clip fades in and out, in 16.16 clip ticks.
func (m *motion) fade(clip uint16) uint64 {
	if f := m.rig.Clips[clip].Fade; f > 0 {
		return uint64(f) * anim.One
	}
	return defaultFade * anim.One
}

// next is where a motion is a tick after at. One that loops goes back by
// whole loops, but only to where it has faded in.
func (m *motion) next(clip uint16, at uint64, rate int) uint64 {
	c := &m.rig.Clips[clip]
	end := uint64(c.Duration) * anim.One
	if !c.Loop {
		return min(min(at, end)+step(rate), end)
	}
	in := (m.fade(clip) + end - 1) / end * end
	if at += step(rate); at >= in+end {
		at = in + at%end
	}
	return at
}

// shown is how much of its fade a motion has at a place: all of it between
// the fade in and the fade out.
func (m *motion) shown(clip uint16, at uint64) uint64 {
	c := &m.rig.Clips[clip]
	n := min(at, m.fade(clip))
	if end := uint64(c.Duration) * anim.One; !c.Loop {
		n = min(n, end-min(at, end))
	}
	return n
}

// done reports whether a character's motion has played to its end, or it
// has none. One that loops never ends.
func (m *motion) done(ch *Character) bool {
	c, ok := m.clips[ch.Motion]
	if !ok {
		return true
	}
	clip := &m.rig.Clips[c]
	return !ch.Again && ch.Moving == ch.Motion && !clip.Loop && ch.Moved >= uint64(clip.Duration)*anim.One
}

// unknown returns the motion a character asks for if there is none of that
// name, and else 0.
func (m *motion) unknown(ch *Character) core.Text {
	if _, ok := m.clips[ch.Motion]; ok {
		return 0
	}
	return ch.Motion
}

// err says what is wrong with the motion a character asks for.
func (m *motion) err(ch *Character) error {
	if name := m.unknown(ch); name != 0 {
		return fmt.Errorf("unknown motion %q", name)
	}
	return nil
}

// pose writes the pose of a character to dst, with other as scratch.
func (m *motion) pose(dst, other anim.Pose, ch *Character) {
	k, w, _ := m.at(ch.Speed)
	part := float64(ch.Stride) / (1 << 32)
	sample := func(p anim.Pose, g gaitClip) {
		m.rig.SampleClip(p, g.clip, uint64(part*g.ticks*float64(anim.One)))
	}
	sample(dst, m.gait[k])
	if w > 0 {
		sample(other, m.gait[k+1])
		dst.Blend(other, float32(w), nil)
	}
	over := func(name core.Text, at, most uint64) {
		c, ok := m.clips[name]
		if !ok {
			return
		}
		if n := min(most, m.shown(c, at)); n > 0 {
			if clip := &m.rig.Clips[c]; clip.Loop {
				at %= uint64(clip.Duration) * anim.One
			}
			m.rig.SampleClip(other, c, at)
			dst.Blend(other, float32(float64(n)/float64(m.fade(c))), nil)
		}
	}
	over(ch.Left, ch.LeftAt, ch.Fading)
	over(ch.Moving, ch.Moved, math.MaxUint64)
}

// animator is SystemAnimate. What it holds is scratch, so that a tick
// allocates nothing once the characters are known.
type animator struct {
	p     *Plugin
	pose  anim.Pose
	other anim.Pose
	at    []world.GlobalTransform
	known map[uuid.UUID]*animated
	epoch uint64
	tick  uint64

	store    world.Store                                               //god3:borrowed
	chars    world.View[Character, *Character]                         //god3:borrowed
	local    world.View[world.Transform, *world.Transform]             //god3:borrowed
	global   world.View[world.GlobalTransform, *world.GlobalTransform] //god3:borrowed
	dolls    world.View[ragdoll.Ragdoll, *ragdoll.Ragdoll]             //god3:borrowed
	links    world.View[ragdoll.Link, *ragdoll.Link]                   //god3:borrowed
	falls    bool                                                      // the world has dolls and links
	withChar []core.ComponentID
	visit    func(world.Entity) bool
}

// animated remembers the pieces of a character, which is only faster than
// to ask.
type animated struct {
	pre          *preset
	joints, part []world.Entity
	seen         uint64
}

func (a *animator) init(p *Plugin) {
	a.p, a.known = p, map[uuid.UUID]*animated{}
	a.withChar = []core.ComponentID{CharacterComponentID}
	a.visit = a.animate
}

func (a *animator) run(ctx *core.SystemCtx, w *core.World, s world.Store) {
	if w.Epoch() != a.epoch {
		a.epoch = w.Epoch()
		clear(a.known)
	}
	a.tick++
	a.store, a.chars = s, world.Read[Character](ctx, s)
	a.local, a.global = world.Read[world.Transform](ctx, s), world.Write[world.GlobalTransform](ctx, s)
	if _, a.falls = ragdoll.Of(w); a.falls {
		a.dolls, a.links = world.Read[ragdoll.Ragdoll](ctx, s), world.Read[ragdoll.Link](ctx, s)
	}
	s.Each(a.withChar, a.visit)
	if len(a.known) > 64 {
		maps.DeleteFunc(a.known, func(_ uuid.UUID, k *animated) bool { return k.seen != a.tick })
	}
	a.store, a.chars = nil, world.View[Character, *Character]{}
	a.local, a.global = world.View[world.Transform, *world.Transform]{}, world.View[world.GlobalTransform, *world.GlobalTransform]{}
	a.dolls, a.links = world.View[ragdoll.Ragdoll, *ragdoll.Ragdoll]{}, world.View[ragdoll.Link, *ragdoll.Link]{}
}

// animate poses one character.
func (a *animator) animate(e world.Entity) bool {
	ch := a.chars.Get(e)
	pre, _ := a.p.cat.preset(ch.Preset)
	if pre == nil || pre.rig.motion == nil {
		return true
	}
	place := a.global.Get(e)
	if place == nil {
		return true
	}
	n := len(pre.rig.joints)
	if len(a.pose) < n {
		a.pose, a.other, a.at = make(anim.Pose, n), make(anim.Pose, n), make([]world.GlobalTransform, n)
	}
	pose, at := a.pose[:n], a.at[:n]
	pre.rig.motion.pose(pose, a.other[:n], ch)

	id := a.store.ID(e)
	k := a.known[id]
	if k == nil || k.pre != pre {
		k = &animated{pre: pre, joints: make([]world.Entity, n), part: make([]world.Entity, len(pre.parts))}
		a.known[id] = k
	}
	k.seen = a.tick
	var doll *ragdoll.Ragdoll // if the character is not up
	if a.falls {
		if doll = a.dolls.Get(e); doll != nil && doll.State == ragdoll.Up {
			doll = nil
		}
	}
	for i := range pre.rig.joints {
		j := &pre.rig.joints[i]
		up := *place
		if j.parent >= 0 {
			up = at[j.parent]
		}
		there := a.find(&k.joints[i], pieceID(JointPiece, id, j.seed))
		if doll != nil && there {
			a.leave(doll, k.joints[i], pose[i:i+1], a.other[i:i+1])
		}
		l := &pose[i]
		at[i] = world.Compose(up, world.Transform{Position: l.Position, Rotation: l.Rotation, Scale: l.Scale})
		if there {
			a.store.Place(k.joints[i], at[i])
		}
	}
	for i := range pre.parts {
		m := &pre.parts[i]
		if m.attach < 0 {
			continue
		}
		if !a.find(&k.part[i], pieceID(PartPiece, id, m.seed)) {
			continue
		}
		if l := a.local.Get(k.part[i]); l != nil {
			a.store.Place(k.part[i], world.Compose(at[m.attach], *l))
		}
	}
	return true
}

// leave gives the pose of one joint what a ragdoll has of it, with other as
// scratch.
func (a *animator) leave(doll *ragdoll.Ragdoll, joint world.Entity, pose, other anim.Pose) {
	share, tr := doll.Share(a.links.Get(joint)), a.local.Get(joint)
	if share == 1 || tr == nil {
		return
	}
	other[0] = pose[0]
	pose[0] = anim.Local{Position: tr.Position, Rotation: tr.Rotation, Scale: tr.Scale}
	pose.Blend(other, share, nil)
}

// find looks a piece up again when its handle is stale, and reports whether
// it is there.
func (a *animator) find(e *world.Entity, id uuid.UUID) bool {
	if a.store.Alive(*e) && a.store.ID(*e) == id {
		return true
	}
	var ok bool
	*e, ok = a.store.Lookup(id)
	return ok
}
