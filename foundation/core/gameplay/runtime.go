package gameplay

import (
	"fmt"
	"maps"
	"math"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/exact"
)

// Plugin runs graphs before transform propagation in play worlds. Use
// Before to order it ahead of other transform writers, such as physics.
// Invalid programs stop the tick with the engine's normal system fault.
type Plugin struct {
	core.BasePlugin
	Before []string
}

func (Plugin) ID() string                  { return "gameplay" }
func (Plugin) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (p Plugin) Build(a *core.App) error {
	if err := Register(a); err != nil {
		return err
	}
	// Each play world owns its program cache and optional observer.
	// Neither belongs to replay state or survives a scene teardown.
	if err := a.AddWorldHooks(core.WorldHooks{Owner: p.ID(), Create: func(w *core.World) error {
		if w.Mode() == core.WorldPlay {
			w.SetDerivedResource(new(Runner))
		}
		return nil
	}}); err != nil {
		return err
	}
	return a.MustResource[world.Systems]().AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{
			Name:      "gameplay.run",
			Before:    append([]string{"world.propagate"}, p.Before...),
			WritesRes: core.Types(core.T[*Runner]()),
			Writes: core.Types(core.T[Graph](), core.T[world.Transform](), core.T[gfx.SceneLight](),
				core.T[MaterialResponse](), core.T[gfx.MeshInstance]()),
		},
		Run: func(_ *core.SystemCtx, w *core.World, st world.Store) {
			if err := w.MustResource[*Runner]().Step(st, w.Tick()); err != nil {
				panic(err)
			}
		},
	})
}

// ValidateComponents checks that every operation in a compiled graph has
// its required component, including branches a test may never execute.
func ValidateComponents(st world.Store, obj world.Entity, nodes []Node) error {
	for i, n := range nodes {
		if n.HasAxis() && !st.Has(obj, world.TransformComponentID) {
			return fmt.Errorf("operation %d needs world.transform", i+1)
		}
		if n.Op == Light && !st.Has(obj, gfx.SceneLightComponentID) {
			return fmt.Errorf("operation %d needs gfx.light", i+1)
		}
	}
	return nil
}

// Runner caches validated programs by immutable array identity. It owns no
// simulation state. A zero Runner is ready to use on one simulation thread.
// Do not copy it after first use.
type Runner struct {
	programs   map[core.Array]*program
	generation uint64
	// Reuse a visitor to avoid per-tick closures. Nothing borrowed from
	// the world outlives a call to Step.
	filter    [1]core.ComponentID
	visit     func(world.Entity) bool
	deliver   func(world.Entity) bool
	respond   func(world.Entity) bool
	responses [1]core.ComponentID
	st        world.Store //god3:borrowed
	tick      uint64
	failure   error
	// Set Watch to a single entity to inspect the path taken on the last
	// tick. Bit zero represents node 1. Passed marks each true output.
	Watch           uuid.UUID
	Visited, Passed uint32
	Count           int
	// MaterialChanged requests a viewport refresh even on graph-free objects.
	MaterialChanged bool
	// Sent is the set of channels emitted in the last completed step.
	Sent uint32
	// Supply a map to trace every graph, or leave nil for normal play.
	// Step reuses the map and clears it on failure.
	Traces map[uuid.UUID]Trace
	// BeginProfile optionally starts a synchronous observation of one graph.
	// The returned function ends the observation. Neither may mutate the world.
	BeginProfile func(uuid.UUID) func()
}

// Trace describes one program's execution on the last completed tick.
// Visited and Passed use operation bits just like Runner.Watch. Received
// includes only channels tested successfully on the actual execution path.
type Trace struct {
	Program         core.Array
	Visited, Passed uint32
	Sent, Received  uint32
}

type program struct {
	nodes   []Node
	used    uint64
	listens uint32
}

// Step evaluates graphs, then material responses. Each graph reads and writes its
// own entity. Signals are delivered after all graphs run and are visible
// for one tick on the next Step, independent of entity order. Multiple
// sends on the same channel coalesce. A sender can also be a listener.
// Tick numbers begin at 1. Call before Store.Propagate.
func (r *Runner) Step(st world.Store, tick uint64) error {
	r.Visited, r.Passed, r.Count, r.Sent = 0, 0, 0, 0
	r.MaterialChanged = false
	clear(r.Traces)
	if r.visit == nil {
		r.visit = r.run
		r.deliver = r.queueSignals
		r.respond = r.updateResponse
		r.responses[0] = MaterialResponseComponentID
		r.filter[0] = GraphComponentID
		r.programs = make(map[core.Array]*program)
	}
	r.generation++
	// Retire unused revisions periodically. Clearing the entire cache at
	// a size threshold makes large active levels decode every tick.
	if r.generation%64 == 0 {
		maps.DeleteFunc(r.programs, func(_ core.Array, p *program) bool { return r.generation-p.used >= 64 })
	}
	r.st, r.tick, r.failure = st, tick, nil
	defer func() { r.st = nil }()
	st.Each(r.filter[:], r.visit)
	if r.failure != nil {
		clear(r.Traces)
		r.Sent, r.Visited, r.Passed = 0, 0, 0
		return r.failure
	}
	if r.Sent != 0 {
		st.Each(r.filter[:], r.deliver)
	}
	st.Each(r.responses[:], r.respond)
	return nil
}

func (r *Runner) updateResponse(e world.Entity) bool {
	st := r.st
	m, ok := st.Get(e, gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
	if !ok {
		return true
	}
	v := st.Get(e, MaterialResponseComponentID).(*MaterialResponse)
	g, _ := st.Get(e, GraphComponentID).(*Graph)
	before, base := *v, *m
	v.step(m, g != nil && g.Flag)
	// Graph sends reach every listener on the following tick, including
	// objects that have no graph of their own.
	v.Pending = v.Input == ResponseSignal && Signal(int(v.Channel))&r.Sent != 0
	if base != *m {
		r.MaterialChanged = true
	}
	if before != *v || base != *m {
		st.Touch()
	}
	return true
}

// Keep queued events on the listeners so a snapshot, a rollback or
// removing a sender between ticks cannot lose an in-flight signal.
func (r *Runner) queueSignals(e world.Entity) bool {
	g := r.st.Get(e, GraphComponentID).(*Graph)
	if pending := r.Sent & r.programs[g.Nodes].listens; pending != 0 {
		g.Pending = pending
		r.st.Touch()
	}
	return true
}

func (r *Runner) run(e world.Entity) bool {
	if r.BeginProfile != nil {
		defer r.BeginProfile(r.st.ID(e))()
	}
	st := r.st
	g := st.Get(e, GraphComponentID).(*Graph)
	r.Count++
	p := r.programs[g.Nodes]
	if p == nil {
		nodes, err := Decode(g.Nodes)
		if err != nil {
			r.failure = fmt.Errorf("graph %s: %w", st.ID(e), err)
			return false
		}
		p = &program{nodes: nodes, listens: SignalChannels(nodes).Listens}
		r.programs[g.Nodes] = p
	}
	p.used = r.generation
	state := State{Started: g.Started, Flag: g.Flag, Signals: g.Pending}
	t, _ := st.Get(e, world.TransformComponentID).(*world.Transform)
	l, _ := st.Get(e, gfx.SceneLightComponentID).(*gfx.SceneLight)
	changes, err := state.execute(p.nodes, r.tick, t, l, g.Pulse)
	if err != nil {
		r.failure = fmt.Errorf("graph %s: %w", st.ID(e), err)
		return false
	}
	r.Sent |= state.Signals
	if r.Traces != nil {
		r.Traces[st.ID(e)] = Trace{
			Program: g.Nodes, Visited: changes.visited, Passed: changes.passed,
			Sent: state.Signals, Received: changes.received,
		}
	}
	changed := g.Pulse || g.Pending != 0 || g.Started != state.Started || g.Flag != state.Flag || changes.light
	g.Started, g.Flag, g.Pulse, g.Pending = state.Started, state.Flag, false, 0
	if poses, ok := st.(world.TransformChanges); ok && changes.transform && !changed {
		poses.TouchTransform()
	} else if changed || changes.transform {
		st.Touch()
	}
	if r.Watch != (uuid.UUID{}) && st.ID(e) == r.Watch {
		r.Visited, r.Passed = changes.visited, changes.passed
	}
	return true
}

// State holds the same local memory as a graph component for games that
// own their transforms directly. Keep one State per instance. The zero
// value starts a new graph. Retain it across live edits.
type State struct {
	Started, Flag bool
	// Signals holds incoming channels before Step and outgoing channels
	// after success. For multiple instances, give every instance the same
	// previous tick's mask and OR their outputs for the next tick.
	Signals uint32
}

// Step validates and executes one fixed tick. The supplied transform and
// light may be nil until a visited action needs them. Failure leaves state
// and both outputs untouched.
func (s *State) Step(nodes []Node, tick uint64, t *world.Transform, light *gfx.SceneLight, pulse bool) error {
	if err := Validate(nodes); err != nil {
		return err
	}
	_, err := s.execute(nodes, tick, t, light, pulse)
	return err
}

type result struct {
	visited, passed  uint32
	received         uint32
	transform, light bool
}

// Stage one entity's changes so a missing component on a later action
// never leaves this graph half applied.
func (s *State) execute(nodes []Node, tick uint64, t *world.Transform, light *gfx.SceneLight, pulse bool) (result, error) {
	var changes result
	if len(nodes) == 0 {
		s.Signals = 0
		return changes, nil
	}
	var next world.Transform
	var intensity float32
	if t != nil {
		next = *t
	}
	if light != nil {
		intensity = light.Intensity
	}
	flag := s.Flag
	var sent uint32
	for id := 1; id != 0; {
		n := nodes[id-1]
		changes.visited |= 1 << (id - 1)
		if n.HasAxis() && t == nil {
			return result{}, fmt.Errorf("node %d needs a transform", id)
		}
		pass := true
		switch n.Op {
		case Start:
			pass = !s.Started
		case Every:
			pass = tick%uint64(n.Value) == 0
		case Interact:
			pass = pulse
		case Receive:
			pass = s.Signals&Signal(n.Channel) != 0
			if pass {
				changes.received |= Signal(n.Channel)
			}
		case Send:
			sent |= Signal(n.Channel)
		case Flag:
			pass = flag
		case Toggle:
			flag = !flag
		case Below:
			pass = next.Position[n.Axis] < n.Value
		case Set:
			next.Position[n.Axis] = n.Value
		case Move:
			next.Position[n.Axis] += n.Value
		case Approach:
			x := next.Position[n.Axis]
			if x < n.Value {
				next.Position[n.Axis] = min(x+n.Speed, n.Value)
			} else {
				next.Position[n.Axis] = max(x-n.Speed, n.Value)
			}
		case Turn:
			next.Rotation = turn(next.Rotation, n.Axis, n.Value)
		case Scale:
			next.Scale[n.Axis] = n.Value
		case Light:
			if light == nil {
				return result{}, fmt.Errorf("node %d needs a scene light", id)
			}
			intensity = n.Value
		}
		if pass {
			changes.passed |= 1 << (id - 1)
			id = n.Next
		} else {
			id = n.Else
		}
	}
	s.Started, s.Flag, s.Signals = true, flag, sent
	if light != nil && light.Intensity != intensity {
		light.Intensity = intensity
		changes.light = true
	}
	if t != nil && *t != next {
		*t = next
		changes.transform = true
	}
	return changes, nil
}

// turn postmultiplies a local axis-angle increment. Round products
// explicitly to keep replay stable on processors that fuse arithmetic.
func turn(q mgl32.Quat, i int, degrees float32) mgl32.Quat {
	sin, cos := exact.Sincos(float64(degrees) * (math.Pi / 360))
	j, k := (i+1)%3, (i+2)%3
	w, x, y, z := float64(q.W), float64(q.V[i]), float64(q.V[j]), float64(q.V[k])
	w, x = float64(w*cos)-float64(x*sin), float64(w*sin)+float64(x*cos)
	y, z = float64(y*cos)+float64(z*sin), float64(z*cos)-float64(y*sin)
	length := math.Sqrt(float64(w*w) + float64(x*x) + float64(y*y) + float64(z*z))
	if length == 0 {
		return mgl32.Quat{W: 1}
	}
	q.W, q.V[i], q.V[j], q.V[k] = float32(w/length), float32(x/length), float32(y/length), float32(z/length)
	return q
}

// Trigger sends a one-tick pulse to the entity. Multiple pulses within
// one tick coalesce. For example, call this from an interaction command.
func Trigger(st world.Store, id uuid.UUID) error {
	return trigger(st, id, 0)
}

// TriggerSignal queues an input on one object for the next tick.
// Matching Receive nodes and material responses see it. Use a Send node
// instead to reach all listeners in the world.
func TriggerSignal(st world.Store, id uuid.UUID, channel int) error {
	mask := Signal(channel)
	if mask == 0 {
		return fmt.Errorf("invalid signal channel %d", channel)
	}
	return trigger(st, id, mask)
}

func trigger(st world.Store, id uuid.UUID, mask uint32) error {
	obj, ok := st.Lookup(id)
	if ok {
		queued := false
		if v, ok := st.Get(obj, MaterialResponseComponentID).(*MaterialResponse); ok {
			if (mask == 0 && v.Input == ResponseInteraction) ||
				(mask != 0 && v.Input == ResponseSignal && Signal(int(v.Channel)) == mask) {
				v.Pending, queued = true, true
			}
		}
		if graph, ok := st.Get(obj, GraphComponentID).(*Graph); ok {
			if mask != 0 {
				graph.Pending |= mask
			} else {
				graph.Pulse = true
			}
			queued = true
		}
		if queued {
			st.Touch()
			return nil
		}
	}
	return fmt.Errorf("no gameplay graph on %s", id)
}
