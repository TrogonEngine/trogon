package anim

import (
	"fmt"
	"slices"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core"
)

const maxHeads = 4

// GraphState is one character's checkpoint data. Copy it to save, compare it
// with == and store it back to replay. The setters take addresses from the
// graph that started it.
type GraphState struct {
	Floats  [maxFloats]float32
	Flags   uint32 // bools and triggers
	Playing uint8  // used heads, the last is the current state
	Heads   [maxHeads]Playhead
	Settle  Settle
}

// Settle times the inertialized transition that fired last, until its fade
// is over. A crossfade lets it go on. A cut ends it.
type Settle struct {
	Via  uint16 // the transition
	Done uint16 // ticks since it fired, 1 in that tick, 0 when none settles
}

// Playhead is one state's position in a 16.16 cycle of Length. A crossfade
// keeps the outgoing heads below the current one.
type Playhead struct {
	State, Via   uint16 // Via is the transition that entered it
	From         uint8  // head it was entered from, counted from 1, 0 once gone
	Blended      uint16 // crossfade ticks done
	Fired        uint16 // markers passed in this cycle
	Elapsed      uint32 // clip ticks since entry, saturating
	Time, Length uint32
}

// Start returns the initial state. The first Advance enters the graph.
func (g *Graph) Start() GraphState { return g.start }

// SetFloat reports false and keeps the old value if v is not finite.
func (s *GraphState) SetFloat(p Float, v float32) bool {
	if !finite(v) {
		return false
	}
	s.Floats[p] = v
	return true
}

func (s *GraphState) SetBool(p Bool, v bool) {
	s.Flags &^= 1 << p
	if v {
		s.Flags |= 1 << p
	}
}

// Fire sets a trigger until a transition uses it or Clear removes it.
func (s *GraphState) Fire(p Trigger)  { s.Flags |= 1 << p }
func (s *GraphState) Clear(p Trigger) { s.Flags &^= 1 << p }

// Current names the state being played or faded in, empty before the start.
func (g *Graph) Current(s *GraphState) string {
	if s.Playing == 0 {
		return ""
	}
	return g.nodes[s.Heads[s.Playing-1].State].name
}

// Hash feeds the state to the simulation hash.
func (s *GraphState) Hash(h *core.StateHasher) {
	for _, f := range s.Floats {
		h.Float32(f)
	}
	h.Uint32(s.Flags)
	h.Uint32(uint32(s.Playing))
	h.Uint32(uint32(s.Settle.Via))
	h.Uint32(uint32(s.Settle.Done))
	for _, p := range s.Heads[:min(s.Playing, maxHeads)] {
		h.Uint32(uint32(p.State))
		h.Uint32(uint32(p.Via))
		h.Uint32(uint32(p.From))
		h.Uint32(uint32(p.Blended))
		h.Uint32(uint32(p.Fired))
		h.Uint32(p.Elapsed)
		h.Uint32(p.Time)
		h.Uint32(p.Length)
	}
}

// Check rejects a state that this graph cannot have produced. Run it on
// loaded data before anything else uses it.
func (g *Graph) Check(s *GraphState) error {
	if s.Playing > maxHeads {
		return fmt.Errorf("animation state has %d playheads", s.Playing)
	}
	if uint64(s.Flags)>>g.flags != 0 {
		return fmt.Errorf("animation state sets unknown flags %b", s.Flags)
	}
	for i, f := range s.Floats {
		if !finite(f) || i >= g.floats && f != 0 {
			return fmt.Errorf("animation state has invalid float %d: %v", i, f)
		}
	}
	if t := s.Settle; t.Done == 0 && t.Via != 0 || t.Done > 0 && (s.Playing == 0 || int(t.Via) >= len(g.links) || !g.links[t.Via].inertial || t.Done >= g.links[t.Via].fade) {
		return fmt.Errorf("animation state settles transition %d at tick %d", t.Via, t.Done)
	}
	for i, p := range s.Heads {
		if i >= int(s.Playing) {
			if p != (Playhead{}) {
				return fmt.Errorf("animation state has data in unused playhead %d", i)
			}
			continue
		}
		if int(p.State) >= len(g.nodes) {
			return fmt.Errorf("playhead %d is in unknown state %d", i, p.State)
		}
		n := &g.nodes[p.State]
		if p.Via != none && (int(p.Via) >= len(g.links) || g.links[p.Via].to != p.State) || p.Via == none && (i > 0 || p.State != g.entry) {
			return fmt.Errorf("playhead %d in state %q has invalid transition %d", i, n.name, p.Via)
		}
		if int(p.From) > i || p.From > 0 && !g.leaves(p.Via, s.Heads[p.From-1].State) {
			return fmt.Errorf("playhead %d in state %q cannot come from playhead %d", i, n.name, int(p.From)-1)
		}
		if int(p.Fired) > n.beats {
			return fmt.Errorf("playhead %d in state %q has passed %d of %d markers", i, n.name, p.Fired, n.beats)
		}
		if i > 0 && (p.Blended == 0 || p.Blended >= g.links[p.Via].fade || g.links[p.Via].inertial) {
			return fmt.Errorf("playhead %d in state %q has faded %d ticks", i, n.name, p.Blended)
		}
		if n.space == nil && p.Length != uint32(g.rig.Clips[n.clip].Duration)*uint32(One) {
			return fmt.Errorf("playhead %d in state %q has invalid clip length %d", i, n.name, p.Length)
		}
		if p.Length == 0 || p.Time > p.Length || n.loop && p.Time == p.Length {
			return fmt.Errorf("playhead %d in state %q is at %d of %d", i, n.name, p.Time, p.Length)
		}
	}
	return nil
}

// leaves reports whether a transition can start in a state.
func (g *Graph) leaves(via, state uint16) bool {
	l := &g.links[via]
	return l.from == state || l.from == none && l.to != state
}

// Advance moves the state by one tick at a 16.16 rate and returns the root
// motion. At most one transition fires, judged on the state before this tick,
// and its target advances in the same tick. Markers come from the current
// state only, each at most once per cycle. In a blend space the heaviest clip
// speaks. While that is one without markers, those whose moment has gone by
// in every clip are lost.
func (g *Graph) Advance(s *GraphState, rate uint32, emit func(id uint16)) Motion {
	if s.Playing == 0 {
		s.Playing = 1
		s.Heads[0] = Playhead{State: g.entry, Via: none}
	} else {
		t, from := g.next(s)
		if s.Settle.Done > 0 {
			if s.Settle.Done++; s.Settle.Done >= g.links[s.Settle.Via].fade {
				s.Settle = Settle{}
			}
		}
		if t >= 0 {
			g.enter(s, uint16(t), from)
		}
	}
	for i := 1; i < int(s.Playing); i++ {
		s.Heads[i].Blended++
	}
	for i := int(s.Playing) - 1; i > 0; i-- {
		if s.Heads[i].Blended >= g.links[s.Heads[i].Via].fade {
			s.drop(0, i)
			break
		}
	}
	move := Still()
	for i := range int(s.Playing) {
		h := &s.Heads[i]
		hear := emit
		if i < int(s.Playing)-1 {
			hear = nil
		}
		m := g.step(h, &s.Floats, uint64(rate)*g.nodes[h.State].rate/One, hear)
		if i == 0 {
			move = m
		} else {
			move = move.blend(m, g.fade(h))
		}
	}
	return move
}

// Settling returns the ticks since the inertialized transition that fired
// last, from 1 in its own tick, and its fade. Both are 0 while none settles.
// Pass them to [Inertia.Apply] with the pose from [Graph.Pose].
func (g *Graph) Settling(s *GraphState) (done, fade uint16) {
	if s.Settle.Done == 0 {
		return 0, 0
	}
	return s.Settle.Done, g.links[s.Settle.Via].fade
}

func (g *Graph) fade(h *Playhead) float32 {
	return float32(h.Blended) / float32(g.links[h.Via].fade)
}

// drop removes heads [lo, hi) and keeps the unused tail zero.
func (s *GraphState) drop(lo, hi int) {
	n := copy(s.Heads[lo:], s.Heads[hi:s.Playing]) + lo
	clear(s.Heads[n:])
	s.Playing = uint8(n)
	s.Heads[0].Blended = 0
	for i := range n {
		switch h := &s.Heads[i]; {
		case int(h.From) > hi:
			h.From -= uint8(hi - lo)
		case int(h.From) > lo:
			h.From = 0
		}
	}
}

// next picks a transition and the head it leaves.
func (g *Graph) next(s *GraphState) (via, from int) {
	current := int(s.Playing) - 1
	top, source := &s.Heads[current], false
	from = current
	if s.Settle.Done > 0 && g.links[s.Settle.Via].interrupt == InterruptNever {
		return -1, 0
	}
	if s.Playing > 1 {
		switch g.links[top.Via].interrupt {
		case InterruptNever:
			return -1, 0
		case InterruptSource:
			if top.From > 0 {
				source, from = true, int(top.From)-1
			}
		}
	}
	left := &s.Heads[from]
	for _, list := range [2][]uint16{g.any, g.nodes[left.State].out} {
		for _, i := range list {
			if l := &g.links[i]; l.applies(left.State, top.State, source) && l.ready(s, left.Elapsed) {
				return int(i), from
			}
		}
	}
	return -1, 0
}

func (l *link) ready(s *GraphState, elapsed uint32) bool {
	if elapsed < l.exit {
		return false
	}
	for _, t := range l.tests {
		ok := false
		switch t.op {
		case Set:
			ok = s.Flags>>t.index&1 != 0
		case Unset:
			ok = s.Flags>>t.index&1 == 0
		case Above:
			ok = s.Floats[t.index] > t.value
		case Below:
			ok = s.Floats[t.index] < t.value
		}
		if !ok {
			return false
		}
	}
	return true
}

func (g *Graph) enter(s *GraphState, via uint16, from int) {
	l := &g.links[via]
	s.Flags &^= l.uses
	h := Playhead{State: l.to, Via: via, From: uint8(from + 1)}
	if l.sync {
		left := &s.Heads[from]
		h.Time, h.Length, h.Fired = left.Time, left.Length, left.Fired
		if !l.sameEvents {
			h.Fired = g.join(s, l.to, left, from == int(s.Playing)-1)
		}
	}
	if l.fade == 0 || l.inertial {
		s.Playing = 0
		clear(s.Heads[:])
		h.From = 0
		s.Settle = Settle{}
		if l.inertial && l.fade > 1 {
			s.Settle = Settle{Via: via, Done: 1}
		}
	}
	if s.Playing == maxHeads {
		// Give up the head that weighs least, so the pose moves least.
		least, at, rest := float32(2), 0, 1-g.fade(&s.Heads[maxHeads-1])
		for i := maxHeads - 2; i >= 0; i-- {
			w := rest
			if i > 0 {
				f := g.fade(&s.Heads[i])
				w, rest = rest*f, rest*(1-f)
			}
			if w < least {
				least, at = w, i
			}
		}
		s.drop(at, at+1)
		if at == from {
			h.From = 0
		} else if at < from {
			h.From--
		}
	}
	s.Heads[s.Playing] = h
	s.Playing++
}

func (g *Graph) weights(state uint16, floats *[maxFloats]float32) [3]ClipWeight {
	n := &g.nodes[state]
	if n.space == nil {
		return [3]ClipWeight{{n.clip, uint32(One)}}
	}
	return n.space.Weights(floats[n.x], floats[n.y])
}

// step advances one head. Phases are compared as exact fractions, so a
// changing cycle length can neither skip nor repeat a marker.
func (g *Graph) step(h *Playhead, floats *[maxFloats]float32, delta uint64, emit func(uint16)) Motion {
	mix := g.weights(h.State, floats)
	var length uint64
	for _, c := range mix {
		length += uint64(c.Weight) * uint64(g.rig.Clips[c.Clip].Duration)
	}
	if h.Length == 0 {
		h.Length = uint32(length)
	}
	t0, len0 := uint64(h.Time), uint64(h.Length)
	t, laps := t0, uint64(0)
	if delta == 0 {
		if g.nodes[h.State].space != nil {
			length = len0
		} else if length != len0 {
			// A newly synced fixed clip must use its own duration even
			// when paused. Round down so it cannot wrap without a tick.
			t = t0 * length / len0
		}
	} else {
		// Keep the phase. Rounding up means it never runs backwards.
		t = (t0*length+len0-1)/len0 + delta
		if g.nodes[h.State].loop {
			t, laps = t%length, t/length
		} else {
			t = min(t, length)
		}
	}
	g.listen(h, &mix, t, length, laps, emit)
	h.Time, h.Length = uint32(t), uint32(length)
	h.Elapsed = uint32(min(uint64(h.Elapsed)+delta, 1<<32-1))
	if g.root.mode == RootNone || delta == 0 {
		return Still()
	}
	return g.delta(&mix, t0, len0, t, length, laps)
}

// speaker returns the heaviest clip, or nil if that has no markers.
func (g *Graph) speaker(mix *[3]ClipWeight) *Clip {
	var clip *Clip
	var heavy uint32
	for _, c := range mix {
		e := &g.rig.Clips[c.Clip]
		if c.Weight > heavy || c.Weight > 0 && c.Weight == heavy && clip == nil {
			heavy, clip = c.Weight, nil
			if len(e.Events) > 0 {
				clip = e
			}
		}
	}
	return clip
}

// beat is the moment of marker i in a state, in its latest clip if none
// speaks.
func (g *Graph) beat(state uint16, clip *Clip, i int) beat {
	if clip == nil {
		return g.nodes[state].space.late[i]
	}
	return beat{clip.Events[i].Tick, clip.Duration}
}

// join counts the markers of a state that lie behind the phase of the head it
// syncs to. One exactly at that phase is still to come, unless the head was
// heard playing the same ID there.
func (g *Graph) join(s *GraphState, state uint16, left *Playhead, heard bool) uint16 {
	mix, old := g.weights(state, &s.Floats), g.weights(left.State, &s.Floats)
	clip, other := g.speaker(&mix), g.speaker(&old)
	t, length := uint64(left.Time), uint64(left.Length)
	at := func(b beat) bool { return uint64(b.tick)*length == t*uint64(b.duration) }
	n := 0
	for ; n < g.nodes[state].beats; n++ {
		b := g.beat(state, clip, n)
		if !b.passed(t, length) {
			break
		}
		if at(b) && !(heard && clip != nil && other != nil && slices.ContainsFunc(other.Events, func(e Marker) bool {
			return e.ID == clip.Events[n].ID && at(beat{e.Tick, other.Duration})
		})) {
			break
		}
	}
	return uint16(n)
}

// listen emits the markers up to a point of the cycle, laps seams later.
// Fired counts those already passed, so the timing may move between clips of
// a blend space while each marker still sounds once. In silence a marker only
// passes when it has in every clip, so one that could still sound is kept.
func (g *Graph) listen(h *Playhead, mix *[3]ClipWeight, t, length, laps uint64, emit func(uint16)) {
	clip, n, beats := g.speaker(mix), int(h.Fired), g.nodes[h.State].beats
	if clip == nil {
		emit = nil
	}
	for ; laps > 0; laps-- {
		for ; n < beats && emit != nil; n++ {
			emit(clip.Events[n].ID)
		}
		n = 0
	}
	for ; n < beats && g.beat(h.State, clip, n).passed(t, length); n++ {
		if emit != nil {
			emit(clip.Events[n].ID)
		}
	}
	h.Fired = uint16(n)
}

// voice is one head prepared for sampling.
type voice struct {
	clips [3]struct {
		id     uint16
		tick   uint64
		weight float32
	}
	count int
	fade  float32
}

type voices struct {
	list  [maxHeads]voice
	count int
}

func (g *Graph) voices(s *GraphState, v *voices) {
	v.count = int(s.Playing)
	for i := range v.count {
		h, out := &s.Heads[i], &v.list[i]
		if i > 0 {
			out.fade = g.fade(h)
		}
		for _, c := range g.weights(h.State, &s.Floats) {
			if c.Weight > 0 {
				e := &out.clips[out.count]
				e.id, e.weight = c.Clip, float32(c.Weight)/float32(One)
				e.tick = g.tick(c.Clip, uint64(h.Time), uint64(h.Length))
				out.count++
			}
		}
	}
}

func (g *Graph) sample(clip uint16, joint int, tick uint64) Local {
	l := g.rig.at(clip, joint, tick)
	if g.root.mode != RootNone && joint == g.root.joint {
		l = g.root.inPlace(clip, l)
	}
	return l
}

func (g *Graph) local(v *voices, joint int) Local {
	if v.count == 0 {
		return g.rig.Joints[joint].Bind
	}
	var out Local
	for i := range v.count {
		e := &v.list[i]
		var l Local
		if e.count == 1 {
			l = g.sample(e.clips[0].id, joint, e.clips[0].tick)
		} else {
			for k := range e.count {
				l.accumulate(g.sample(e.clips[k].id, joint, e.clips[k].tick), e.clips[k].weight)
			}
			l.Rotation = unit(l.Rotation)
		}
		if i == 0 {
			out = l
		} else {
			out = blend(out, l, e.fade)
		}
	}
	return out
}

// Pose writes the joint-local pose, the bind pose before the first Advance.
// It only reads s, so characters may be posed in parallel. An inertialized
// transition cuts here, until an [Inertia] settles the pose.
func (g *Graph) Pose(s *GraphState, dst Pose) {
	var v voices
	g.voices(s, &v)
	for i := range g.rig.Joints {
		dst[i] = g.local(&v, i)
	}
}

// Socket evaluates just one ancestor chain, without layers or solvers.
func (g *Graph) Socket(s *GraphState, joint int) mgl32.Mat4 {
	var v voices
	g.voices(s, &v)
	m := g.local(&v, joint).Matrix()
	for i := g.rig.Joints[joint].Parent; i >= 0; i = g.rig.Joints[i].Parent {
		m = g.local(&v, i).Matrix().Mul4(m)
	}
	return m
}
