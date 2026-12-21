package anim

import (
	"errors"
	"fmt"
	"math"
	"slices"
)

type ParamKind string

const (
	FloatParam   ParamKind = "float"
	BoolParam    ParamKind = "bool"
	TriggerParam ParamKind = "trigger" // stays set until a transition uses it
)

type Parameter struct {
	Name  string
	Kind  ParamKind
	Value float32 // initial value, nonzero for a true bool
}

type Op string

const (
	Set   Op = "set"   // a true bool or a fired trigger
	Unset Op = "unset" // a false bool
	Above Op = "above" // strictly
	Below Op = "below" // strictly
)

type Condition struct {
	Param string
	Op    Op
	Value float32 // for Above and Below
}

// State plays one clip or one blend space. Rate scales its speed in 16.16
// fixed point. Zero means [One].
type State struct {
	Name  string
	Clip  string
	Space string
	Rate  uint32
}

// Interrupt selects the transitions that may cut in during a fade. While an
// inertialized transition settles, those of its new state may, unless it says
// InterruptNever.
type Interrupt string

const (
	InterruptTarget Interrupt = "" // those that leave the new state
	// Those that leave the old state, until it is gone from the blend. An old
	// state goes when a fade above it ends or a fifth state joins. From then
	// on those of the new state apply.
	InterruptSource Interrupt = "source"
	InterruptNever  Interrupt = "never" // none until the fade ends
)

// Blend selects how a transition hides the change of pose.
type Blend string

const (
	// Crossfade samples the old states and the new one for the whole fade
	// and mixes them.
	Crossfade Blend = ""
	// Inertialize samples only the new state. The pose keeps going as it
	// went at the transition, and the difference eases out over the fade:
	// see [Inertia]. Without an Inertia the transition cuts.
	Inertialize Blend = "inertialize"
)

// Transition fires when every condition holds and the state has played at
// least Exit clip ticks, counted across loops. An empty From means any state
// other than To. No transition leads to the state that is fading in, unless
// it leaves that state by name.
type Transition struct {
	From, To  string
	When      []Condition
	Exit      uint16
	Fade      uint16 // crossfade or inertialization in ticks, 0 cuts
	Sync      bool   // start at the left state's phase, loops only
	Interrupt Interrupt
	Blend     Blend
}

// GraphSpec is an authored state machine. Any-state transitions come first,
// then those of the current state, each in the order written. The first one
// that can fire wins.
type GraphSpec struct {
	Parameters  []Parameter
	Spaces      []BlendSpace
	States      []State
	Transitions []Transition
	Entry       string
	Root        Root
}

const (
	maxFloats = 16
	maxFlags  = 32
	maxRate   = 64 * uint32(One)
	none      = math.MaxUint16
)

// Float, Bool and Trigger address a parameter in any [GraphState] of the
// graph they came from.
type (
	Float   uint8
	Bool    uint8
	Trigger uint8
)

type slot struct {
	kind  ParamKind
	index uint8
}

type node struct {
	name  string
	space *Space // nil for a clip
	clip  uint16
	x, y  uint8
	loop  bool
	rate  uint64
	beats int // markers in each cycle
	out   []uint16
}

type test struct {
	op    Op
	index uint8
	value float32
}

type link struct {
	from, to   uint16 // from is none for any state
	exit       uint32
	fade       uint16
	sync       bool
	sameEvents bool
	interrupt  Interrupt
	inertial   bool
	tests      []test
	uses       uint32 // trigger bits
}

// Graph is a compiled state machine. It is immutable and shared by every
// character with the same rig, which must not change afterwards.
type Graph struct {
	rig    *Rig
	params map[string]slot
	floats int
	flags  int
	start  GraphState
	nodes  []node
	links  []link
	any    []uint16
	entry  uint16
	root   rootTrack
}

// Rig returns the rig the graph was compiled for.
func (g *Graph) Rig() *Rig { return g.rig }

// Float finds a float parameter by name.
func (g *Graph) Float(name string) (Float, error) {
	i, err := g.param(name, FloatParam)
	return Float(i), err
}

// Bool finds a bool parameter by name.
func (g *Graph) Bool(name string) (Bool, error) {
	i, err := g.param(name, BoolParam)
	return Bool(i), err
}

// Trigger finds a trigger parameter by name.
func (g *Graph) Trigger(name string) (Trigger, error) {
	i, err := g.param(name, TriggerParam)
	return Trigger(i), err
}

func (g *Graph) param(name string, kind ParamKind) (uint8, error) {
	s, ok := g.params[name]
	if !ok {
		return 0, fmt.Errorf("unknown parameter %q", name)
	}
	if s.kind != kind {
		return 0, fmt.Errorf("parameter %q is a %s, not a %s", name, s.kind, kind)
	}
	return s.index, nil
}

type compiler struct {
	*Graph
	spec *GraphSpec
	errs []error
}

func (c *compiler) fail(format string, args ...any) {
	c.errs = append(c.errs, fmt.Errorf(format, args...))
}

// Compile checks the whole specification and reports every problem it finds.
func (s GraphSpec) Compile(r *Rig) (*Graph, error) {
	if r == nil {
		return nil, errors.New("graph has no rig")
	}
	if err := r.Validate(); err != nil {
		return nil, err
	}
	if err := r.finite(); err != nil {
		return nil, err
	}
	c := &compiler{Graph: &Graph{rig: r, params: map[string]slot{}}, spec: &s}
	c.parameters()
	c.states()
	if len(c.errs) == 0 {
		c.transitions()
	}
	if len(c.errs) == 0 {
		c.conflicts()
		c.reachable()
		if len(c.errs) == 0 {
			c.checkCuts()
		}
	}
	if err := c.compileRoot(); err != nil {
		c.errs = append(c.errs, err)
	}
	if err := errors.Join(c.errs...); err != nil {
		return nil, err
	}
	return c.Graph, nil
}

func (r *Rig) finite() error {
	for i, j := range r.Joints {
		if !j.Bind.finite() {
			return fmt.Errorf("invalid bind transform of joint %d", i)
		}
	}
	for i, tracks := range r.Tracks {
		for j, t := range tracks {
			ok := true
			for _, k := range t.Position {
				ok = ok && finiteVec(k.Value)
			}
			for _, k := range t.Scale {
				ok = ok && finiteVec(k.Value)
			}
			for _, k := range t.Rotation {
				ok = ok && finiteVec(k.Value.V) && finite(k.Value.W) && k.Value.Len() > 0
			}
			if !ok {
				return fmt.Errorf("invalid values in %s joint %d", r.Clips[i].Name, j)
			}
		}
	}
	return nil
}

func (l Local) finite() bool {
	return finiteVec(l.Position) && finiteVec(l.Scale) && finiteVec(l.Rotation.V) && finite(l.Rotation.W) && l.Rotation.Len() > 0
}

func (c *compiler) parameters() {
	for i, p := range c.spec.Parameters {
		_, seen := c.params[p.Name]
		switch {
		case p.Name == "":
			c.fail("parameter %d has no name", i)
		case seen:
			c.fail("parameter %q is defined twice", p.Name)
		case !finite(p.Value):
			c.fail("parameter %q starts at %v", p.Name, p.Value)
		case p.Kind == FloatParam:
			if c.floats == maxFloats {
				c.fail("parameter %q exceeds the limit of %d floats", p.Name, maxFloats)
				continue
			}
			c.start.Floats[c.floats] = p.Value
			c.params[p.Name] = slot{p.Kind, uint8(c.floats)}
			c.floats++
		case p.Kind == BoolParam || p.Kind == TriggerParam:
			if p.Kind == TriggerParam && p.Value != 0 {
				c.fail("trigger %q cannot start set", p.Name)
			}
			if c.flags == maxFlags {
				c.fail("parameter %q exceeds the limit of %d bools and triggers", p.Name, maxFlags)
				continue
			}
			if p.Value != 0 {
				c.start.Flags |= 1 << c.flags
			}
			c.params[p.Name] = slot{p.Kind, uint8(c.flags)}
			c.flags++
		default:
			c.fail("parameter %q has unknown kind %q", p.Name, p.Kind)
		}
	}
}

func (c *compiler) states() {
	type axes struct {
		space *Space
		x, y  uint8
	}
	spaces := map[string]axes{}
	for i, s := range c.spec.Spaces {
		if _, seen := spaces[s.Name]; s.Name == "" {
			c.fail("blend space %d has no name", i)
			continue
		} else if seen {
			c.fail("blend space %q is defined twice", s.Name)
			continue
		}
		var a axes
		var err error
		if a.x, err = c.param(s.X, FloatParam); err != nil {
			c.fail("blend space %q: %w", s.Name, err)
		}
		if s.Y != "" {
			if a.y, err = c.param(s.Y, FloatParam); err != nil {
				c.fail("blend space %q: %w", s.Name, err)
			} else if s.Y == s.X {
				c.fail("blend space %q uses parameter %q on both axes", s.Name, s.X)
			}
		}
		if a.space, err = s.Compile(c.rig); err != nil {
			c.fail("%w", err)
		}
		spaces[s.Name] = a
	}
	if len(c.spec.States) == 0 || len(c.spec.States) >= none {
		c.fail("graph has %d states", len(c.spec.States))
		return
	}
	for i, s := range c.spec.States {
		n := node{name: s.Name, rate: uint64(s.Rate)}
		if s.Rate == 0 {
			n.rate = One
		} else if s.Rate > maxRate {
			c.fail("state %q: rate is over %d times", s.Name, maxRate/uint32(One))
		}
		if s.Name == "" {
			c.fail("state %d has no name", i)
		} else if c.state(s.Name) >= 0 {
			c.fail("state %q is defined twice", s.Name)
		}
		switch {
		case s.Clip != "" && s.Space != "":
			c.fail("state %q plays both clip %q and blend space %q", s.Name, s.Clip, s.Space)
		case s.Clip != "":
			id, err := c.rig.clip(s.Clip)
			if err != nil {
				c.fail("state %q: %w", s.Name, err)
			} else {
				n.clip, n.loop = id, c.rig.Clips[id].Loop
			}
		case s.Space != "":
			a, ok := spaces[s.Space]
			if !ok {
				c.fail("state %q: unknown blend space %q", s.Name, s.Space)
			} else if a.space != nil {
				n.space, n.x, n.y, n.loop = a.space, a.x, a.y, a.space.loop
			}
		default:
			c.fail("state %q plays nothing", s.Name)
		}
		c.nodes = append(c.nodes, n)
		if len(c.errs) == 0 {
			c.nodes[i].beats = len(c.markers(i))
		}
	}
	if e := c.state(c.spec.Entry); e >= 0 {
		c.entry = uint16(e)
	} else {
		c.fail("entry state %q does not exist", c.spec.Entry)
	}
}

func (c *compiler) state(name string) int {
	return slices.IndexFunc(c.nodes, func(n node) bool { return n.name == name })
}

func (t Transition) String() string {
	if t.From == "" {
		return fmt.Sprintf("any-state transition to %q", t.To)
	}
	return fmt.Sprintf("state %q: transition to %q", t.From, t.To)
}

func (c *compiler) transitions() {
	if len(c.spec.Transitions) >= none {
		c.fail("graph has %d transitions", len(c.spec.Transitions))
		return
	}
	for i, t := range c.spec.Transitions {
		l := link{exit: uint32(t.Exit) * uint32(One), fade: t.Fade, sync: t.Sync, interrupt: t.Interrupt, inertial: t.Blend == Inertialize}
		from, to := c.state(t.From), c.state(t.To)
		if t.From != "" && from < 0 {
			c.fail("%v: unknown state %q", t, t.From)
		}
		if to < 0 {
			c.fail("%v: unknown state %q", t, t.To)
		}
		if t.Interrupt != InterruptTarget && t.Interrupt != InterruptSource && t.Interrupt != InterruptNever {
			c.fail("%v: unknown interruption rule %q", t, t.Interrupt)
		}
		if t.Blend != Crossfade && t.Blend != Inertialize {
			c.fail("%v: unknown blend %q", t, t.Blend)
		} else if l.inertial && t.Interrupt == InterruptSource {
			c.fail("%v: an inertialized transition leaves no source to interrupt from", t)
		}
		if len(t.When) == 0 && (t.Exit == 0 || t.From == "") {
			c.fail("%v has no condition, so it would always fire", t)
		}
		for _, w := range t.When {
			l.tests = append(l.tests, c.condition(t, w, &l))
		}
		for a, p := range l.tests {
			for _, q := range l.tests[:a] {
				if contradict(p, q) || contradict(q, p) {
					c.fail("%v can never fire, its conditions on %q exclude each other", t, t.When[a].Param)
				}
			}
		}
		if from >= 0 && from == to && l.uses == 0 && t.Exit == 0 {
			c.fail("%v would restart every tick, it needs a trigger or an exit time", t)
		}
		if t.Sync && from >= 0 && to >= 0 {
			if !c.nodes[from].loop || !c.nodes[to].loop {
				c.fail("%v can only sync two loops", t)
			}
			l.sameEvents = sameMarkers(c.markers(from), c.markers(to))
		} else if t.Sync && t.From == "" {
			c.fail("%v cannot sync, name the state it leaves", t)
		}
		l.from, l.to = none, uint16(max(to, 0))
		if from >= 0 {
			l.from = uint16(from)
		}
		c.links = append(c.links, l)
		if t.From == "" {
			c.any = append(c.any, uint16(i))
		} else if from >= 0 {
			c.nodes[from].out = append(c.nodes[from].out, uint16(i))
		}
	}
}

// markers returns the marker sequence a state plays each cycle.
func (c *compiler) markers(state int) []Marker {
	n := &c.nodes[state]
	if n.space == nil {
		return c.rig.Clips[n.clip].Events
	}
	for _, clip := range n.space.clips {
		if e := c.rig.Clips[clip].Events; len(e) > 0 {
			return e
		}
	}
	return nil
}

func (c *compiler) condition(t Transition, w Condition, l *link) test {
	s, ok := c.params[w.Param]
	if !ok {
		c.fail("%v: unknown parameter %q", t, w.Param)
		return test{}
	}
	fits := false
	switch w.Op {
	case Set:
		fits = s.kind != FloatParam
	case Unset:
		fits = s.kind == BoolParam
	case Above, Below:
		fits = s.kind == FloatParam
	}
	if !fits {
		c.fail("%v: cannot test %s %q with %q", t, s.kind, w.Param, w.Op)
	}
	if !finite(w.Value) {
		c.fail("%v: compares %q with %v", t, w.Param, w.Value)
	}
	if s.kind == TriggerParam {
		l.uses |= 1 << s.index
	}
	return test{w.Op, s.index, w.Value}
}

func contradict(p, q test) bool {
	return p.index == q.index && (p.op == Set && q.op == Unset || p.op == Above && q.op == Below && p.value >= q.value)
}

// applies reports whether a transition is open to state s while top is the
// current state. They differ only under the source rule.
func (l *link) applies(s, top uint16, source bool) bool {
	if l.from == none {
		return l.to != s && l.to != top
	}
	// The condition that started the fade may still hold.
	return !source || l.to != top
}

// covers reports whether a fires whenever b could.
func (a *link) covers(b *link) bool {
	if a.exit > b.exit {
		return false
	}
	for _, p := range a.tests {
		if !slices.ContainsFunc(b.tests, func(q test) bool {
			return p.op == q.op && p.index == q.index && (p.op == Set || p.op == Unset || p.op == Above && q.value >= p.value || p.op == Below && q.value <= p.value)
		}) {
			return false
		}
	}
	return true
}

// conflicts rejects transitions that cannot fire in any situation, because
// an earlier one that also applies always beats them.
func (c *compiler) conflicts() {
	const unknown = -1
	first := make([]int, len(c.links))
	fires := make([]bool, len(c.links))
	for i := range first {
		first[i] = unknown
	}
	// judge walks the order in which next tries the transitions of state s
	// while top is the current state.
	judge := func(s, top uint16, source bool) {
		var tried []uint16
		for _, list := range [][]uint16{c.any, c.nodes[s].out} {
			for _, t := range list {
				if !c.links[t].applies(s, top, source) {
					continue
				}
				i := slices.IndexFunc(tried, func(e uint16) bool { return c.links[e].covers(&c.links[t]) })
				if i < 0 {
					fires[t] = true
				} else if first[t] == unknown {
					first[t] = int(tried[i])
				}
				tried = append(tried, t)
			}
		}
	}
	for i := range c.nodes {
		s := uint16(i)
		judge(s, s, false)
		// During a fade under the source rule, s is left while another state
		// is current. A fade of one tick is over before that matters.
		for _, l := range c.links {
			if l.interrupt == InterruptSource && l.fade > 1 && (l.from == s || l.from == none && l.to != s) {
				judge(s, l.to, true)
			}
		}
	}
	for t, e := range first {
		if e != unknown && !fires[t] {
			c.fail("%v can never fire, the %v always wins", c.spec.Transitions[t], c.spec.Transitions[e])
		}
	}
}

func (c *compiler) reachable() {
	seen := make([]bool, len(c.nodes))
	queue := []uint16{c.entry}
	for _, t := range c.any {
		queue = append(queue, c.links[t].to)
	}
	for len(queue) > 0 {
		s := queue[0]
		queue = queue[1:]
		if seen[s] {
			continue
		}
		seen[s] = true
		for _, t := range c.nodes[s].out {
			queue = append(queue, c.links[t].to)
		}
	}
	for i, ok := range seen {
		if !ok {
			c.fail("state %q cannot be reached from %q", c.nodes[i].name, c.spec.Entry)
		}
	}
}
