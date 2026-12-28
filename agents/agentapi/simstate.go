//go:build agentapi

package agentapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/agent"
)

// Checkpoints: sim.snapshot, sim.restore and sim.reset.
//
// A checkpoint holds what the state hash covers of the world's entity
// storage (the store's classes in core.SnapshotPersist, through the one
// world serializer of contracts/world; the stand-in store's copy) and the
// tick. The resource checkpoint also preserves pending core command
// batches. Restore discards later submissions, so the same inputs then
// give the same state hashes as the run the checkpoint was taken in
// (the restore equivalence gate, §15.2). Stage A limits:
//
//   - A step-only world saves its own tick and input. Other play worlds
//     share the App clock. Rewinding it is refused while another play
//     world shares it.
//   - Events between two ticks are saved with a world that ticks with the
//     App. The bus belongs to the App, so a step-only world, which runs next
//     to others, neither saves nor rewinds it.
//   - Shared App input is outside the checkpoint. Release held keys
//     before capturing a world that uses it.
//   - World resources must either participate in the checkpoint or
//     explicitly declare that they hold no independent simulation state.
//
// A restore is a change of the whole world: it advances the revision,
// stamps every entity with it (so preconditions from before it fail with
// conflict) and drops the change log, so a world.diff from before it gets
// resync_required.

// snapshotter is entity storage that can save and restore its state.
type snapshotter interface {
	// saveState returns a copy of the storage's simulation state.
	saveState() any
	// loadState replaces the storage's state with a saved one, which
	// stays usable for another load.
	loadState(saved any) error
}

// simSnapshot is one checkpoint.
type simSnapshot struct {
	id        string
	tick      uint64
	input     *core.InputSnapshot // a step-only world's own input
	state     any
	resources *core.ResourceCheckpoint
	events    func() // puts the App's events back; nil for a step-only world
}

// saveState implements [snapshotter]: a deep copy.
func (m *memEntities) saveState() any {
	c := &memEntities{reg: m.reg, ids: slices.Clone(m.ids), byID: make(map[uuid.UUID]*memEntity, len(m.byID)), ncomp: m.ncomp}
	for id, e := range m.byID {
		c.byID[id] = e.clone()
	}
	return c
}

// loadState implements [snapshotter].
func (m *memEntities) loadState(saved any) error {
	c, ok := saved.(*memEntities)
	if !ok {
		return fmt.Errorf("agentapi: a checkpoint of %T in the stand-in store", saved)
	}
	m.ids = slices.Clone(c.ids)
	m.byID = make(map[uuid.UUID]*memEntity, len(c.byID))
	for id, e := range c.byID {
		m.byID[id] = e.clone()
	}
	m.ncomp = c.ncomp
	return nil
}

func (e *memEntity) clone() *memEntity {
	c := *e
	c.comps = slices.Clone(e.comps)
	for i := range c.comps {
		c.comps[i].fields = slices.Clone(c.comps[i].fields)
	}
	return &c
}

// checkpoint takes a checkpoint of the world now.
func (p *Plugin) checkpoint(w *core.World, ws *worldState, id string) (*simSnapshot, error) {
	resources, err := w.CheckpointResources()
	if err != nil {
		return nil, errorf(core.CodeInvalid, "%s", err)
	}
	snap := &simSnapshot{id: id, tick: w.Tick(), resources: resources}
	if w.StepOnly() {
		in := w.Input().SaveSnapshot()
		snap.input = &in
	} else {
		snap.events = p.app.Events().Checkpoint()
	}
	// The world plugin captures its own store. Only stand-in storage
	// needs a separate copy.
	if _, ok := ws.ents.(*storeEntities); !ok {
		sn, ok := ws.ents.(snapshotter)
		if !ok {
			return nil, errorf(core.CodeInvalid, "this world's entity storage cannot be checkpointed")
		}
		snap.state = sn.saveState()
	}
	return snap, nil
}

// markStart takes the world's start checkpoint, for sim.reset, before the
// first tick it runs through the API.
func (p *Plugin) markStart(w *core.World, ws *worldState) {
	if ws.start == nil {
		ws.start, _ = p.checkpoint(w, ws, "start") // storage without checkpoints: reset says so
		ws.started = true
	}
}

// restore puts a checkpoint back for s; see the top of this file.
func (p *Plugin) restore(s *session, w *core.World, ws *worldState, snap *simSnapshot) error {
	for _, o := range p.app.Worlds() {
		if !w.StepOnly() && o != w && o.Mode() == core.WorldPlay && !o.StepOnly() {
			return errorf(core.CodeInvalid, "play world %q shares the clock this restore would rewind; destroy it first", o.Name())
		}
	}
	if err := p.mayDisturb(s, w, "the clock went back"); err != nil {
		return err
	}
	if err := w.RestoreResources(snap.resources); err != nil {
		return &apiError{code: core.CodeInternal, msg: "restoring world resources: " + err.Error()}
	}
	if sn, ok := ws.ents.(snapshotter); ok {
		if err := sn.loadState(snap.state); err != nil {
			return &apiError{code: core.CodeInternal, msg: "restoring the checkpoint failed: " + err.Error()}
		}
	}
	if w.StepOnly() {
		_ = w.SetTick(snap.tick) // its own tick; the App's clock is not touched
		if snap.input != nil {
			w.Input().RestoreSnapshot(*snap.input)
		}
	} else {
		p.app.Clock().Restore(snap.tick)
		p.stepsEnd = 0 // it dropped the ticks asked for
		snap.events()
	}
	ws.resync()
	return nil
}

// resync records that the whole state was replaced: the revision advances,
// every entity is stamped with it, so preconditions from before it fail
// with conflict, and the change log is dropped, so a world.diff from before
// it gets resync_required.
func (ws *worldState) resync() {
	ws.rev++
	ws.ents.Each(func(id uuid.UUID) bool {
		_ = ws.ents.SetEntityRevision(id, ws.rev)
		return true
	})
	ws.log, ws.pending = ws.log[:0], ws.pending[:0]
	ws.floor = ws.rev
}

// simResult fills the fields every sim.* result has.
func (p *Plugin) simResult(w *core.World, ws *worldState, res *agent.SimResult) {
	res.Tick, res.StateHash, res.Revision = w.Tick(), hashString(w.StateHash()), ws.rev
}

func (p *Plugin) simSnapshot(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.SnapshotParams](params)
	if err != nil {
		return nil, err
	}
	res := &agent.SimResult{}
	err = p.do(ctx, func() error {
		w, ws, err := p.simWorld(c.sess, prm.World)
		if err != nil {
			return err
		}
		ws.nextSnap++
		snap, err := p.checkpoint(w, ws, "snap-"+strconv.FormatUint(ws.nextSnap, 10))
		if err != nil {
			return err
		}
		ws.snaps = append(ws.snaps, snap)
		if len(ws.snaps) > p.limits.MaxSnapshots {
			res.Dropped = ws.snaps[0].id
			ws.snaps = slices.Delete(ws.snaps, 0, 1)
		}
		res.Snapshot = snap.id
		p.simResult(w, ws, res)
		return nil
	})
	return res, err
}

func (p *Plugin) simRestore(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.RestoreParams](params)
	if err != nil {
		return nil, err
	}
	res := &agent.SimResult{}
	err = p.do(ctx, func() error {
		w, ws, err := p.simWorld(c.sess, prm.World)
		if err != nil {
			return err
		}
		i := slices.IndexFunc(ws.snaps, func(s *simSnapshot) bool { return s.id == prm.Snapshot })
		if i < 0 {
			return &apiError{code: core.CodeNotFound, rev: ws.rev,
				msg: fmt.Sprintf("world %s keeps no checkpoint %q (it keeps the last %d)", prm.World, prm.Snapshot, p.limits.MaxSnapshots)}
		}
		if err := p.restore(c.sess, w, ws, ws.snaps[i]); err != nil {
			return err
		}
		res.Snapshot = prm.Snapshot
		p.simResult(w, ws, res)
		return nil
	})
	return res, err
}

// simReset serves sim.reset: the world goes back to its start checkpoint,
// taken before the first tick it ran through the API. A world that has
// not run yet is left as it is.
func (p *Plugin) simReset(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.ResetParams](params)
	if err != nil {
		return nil, err
	}
	res := &agent.SimResult{}
	err = p.do(ctx, func() error {
		w, ws, err := p.simWorld(c.sess, prm.World)
		if err != nil {
			return err
		}
		switch {
		case ws.start != nil:
			if err := p.restore(c.sess, w, ws, ws.start); err != nil {
				return err
			}
		case ws.started:
			return errorf(core.CodeInvalid, "this world's entity storage cannot be checkpointed, so it cannot be reset")
		}
		p.simResult(w, ws, res)
		return nil
	})
	return res, err
}

// simRunUntil serves sim.run_until: one tick per frame, testing the
// predicate before the first and after each.
func (p *Plugin) simRunUntil(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.RunUntilParams](params)
	if err != nil {
		return nil, err
	}
	if prm.MaxTicks < 1 {
		return nil, errorf(core.CodeInvalid, "max_ticks must be at least 1")
	}
	if prm.MaxTicks > p.limits.MaxStepTicks {
		return nil, errorf(core.CodeQuota, "max_ticks %d; the limit is %d", prm.MaxTicks, p.limits.MaxStepTicks)
	}
	if err := c.sess.ticks.take(int64(prm.MaxTicks), p.now(), "simulation ticks"); err != nil {
		return nil, err
	}
	res := &agent.SimResult{}
	var pred *predNode
	var target uint64
	for done := false; !done; {
		err := p.do(ctx, func() error {
			w, ws, err := p.simWorld(c.sess, prm.World)
			if err != nil {
				return err
			}
			if pred == nil {
				if pred, err = p.compilePredicate(ws, &prm.Until); err != nil {
					return err
				}
				p.markStart(w, ws)
			} else if w.Tick() < target {
				return p.mayStep(c.sess, w) // the requested tick has not run yet
			} else {
				res.Ran++
			}
			res.Met = ws.holds(pred)
			if res.Met || res.Ran >= prm.MaxTicks {
				p.simResult(w, ws, res)
				done = true
				return nil
			}
			if err := p.mayStep(c.sess, w); err != nil {
				return err
			}
			target = p.requestTicks(w, 1)
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return res, nil
}

// simQuery serves sim.query: the named entities' masked fields and the
// predicate's value, at one tick.
func (p *Plugin) simQuery(ctx context.Context, c *conn, params json.RawMessage) (any, error) {
	prm, err := decode[agent.QueryParams](params)
	if err != nil {
		return nil, err
	}
	if len(prm.IDs) > p.limits.MaxTreePage {
		return nil, errorf(core.CodeQuota, "%d entities in one query; the limit is %d", len(prm.IDs), p.limits.MaxTreePage)
	}
	res := &agent.QueryResult{Entities: []agent.Entity{}}
	err = p.do(ctx, func() error {
		w, ws, err := p.simWorld(c.sess, prm.World)
		if err != nil {
			return err
		}
		res.Revision = ws.rev
		mask, err := ws.mask(prm.Components)
		if err != nil {
			return err
		}
		var pred *predNode
		if prm.Where != nil {
			if pred, err = p.compilePredicate(ws, prm.Where); err != nil {
				return err
			}
		}
		ids := slices.Clone(prm.IDs)
		slices.SortFunc(ids, uuid.UUID.Compare)
		for _, id := range slices.Compact(ids) {
			if !ws.ents.Has(id) {
				return &apiError{code: core.CodeNotFound, rev: ws.rev, msg: fmt.Sprintf("entity %s does not exist", id)}
			}
			e, _ := ws.entity(id, mask)
			res.Entities = append(res.Entities, e)
		}
		if pred != nil {
			h := ws.holds(pred)
			res.Holds = &h
		}
		res.Tick, res.StateHash = w.Tick(), hashString(w.StateHash())
		return nil
	})
	return res, err
}

// mask resolves a component mask by stable name.
func (ws *worldState) mask(names []string) ([]*core.ComponentSchema, error) {
	mask := make([]*core.ComponentSchema, 0, len(names))
	for _, name := range names {
		s, ok := ws.reg.ComponentByName(name)
		if !ok {
			return nil, errorf(core.CodeInvalid, "unknown component %q; see schema.components", name)
		}
		if !slices.Contains(mask, s) { // a repeat would only encode it again
			mask = append(mask, s)
		}
	}
	return mask, nil
}

// predNode is a compiled [agent.Predicate].
type predNode struct {
	all, any []*predNode
	not      *predNode

	op     string
	entity uuid.UUID
	comp   *core.ComponentSchema // nil: exists or missing on the entity alone
	field  *core.FieldSchema
	index  int     // the element compared, or -1 for the whole value
	num    float64 // the number an ordering, or an indexed eq or ne, compares with
	want   []byte  // the canonical JSON a whole-value eq or ne compares with
}

// maxPredicateDepth bounds the nesting of a predicate.
const maxPredicateDepth = 16

// compilePredicate checks a predicate against the schemas and compiles
// it, reporting every problem at once.
func (p *Plugin) compilePredicate(ws *worldState, pr *agent.Predicate) (*predNode, error) {
	c := predCompiler{ws: ws, max: p.limits.MaxPredicateTerms}
	n := c.node(pr, "until", 0)
	if c.terms > c.max {
		c.problems = append(c.problems, fmt.Sprintf("the predicate has more than %d terms", c.max))
	}
	if len(c.problems) > 0 {
		return nil, &apiError{code: core.CodeInvalid, rev: ws.rev, msg: "predicate rejected", details: c.problems}
	}
	return n, nil
}

type predCompiler struct {
	ws       *worldState
	terms    int
	max      int
	problems []string
}

func (c *predCompiler) bad(path, format string, args ...any) {
	if len(c.problems) < 32 {
		c.problems = append(c.problems, path+": "+fmt.Sprintf(format, args...))
	}
}

func (c *predCompiler) node(pr *agent.Predicate, path string, depth int) *predNode {
	c.terms++
	if c.terms > c.max {
		return &predNode{}
	}
	if depth > maxPredicateDepth {
		c.bad(path, "nested deeper than %d", maxPredicateDepth)
		return &predNode{}
	}
	kinds := 0
	for _, set := range []bool{pr.All != nil, pr.Any != nil, pr.Not != nil, pr.Op != ""} {
		if set {
			kinds++
		}
	}
	if kinds != 1 {
		c.bad(path, "give exactly one of all, any, not and op")
		return &predNode{}
	}
	n := &predNode{index: -1}
	switch {
	case pr.All != nil, pr.Any != nil:
		list, name := pr.All, "all"
		if pr.Any != nil {
			list, name = pr.Any, "any"
		}
		if len(list) == 0 {
			c.bad(path, "%s is empty", name)
		}
		out := make([]*predNode, len(list))
		for i := range list {
			out[i] = c.node(&list[i], fmt.Sprintf("%s.%s[%d]", path, name, i), depth+1)
		}
		if pr.All != nil {
			n.all = out
		} else {
			n.any = out
		}
		return n
	case pr.Not != nil:
		n.not = c.node(pr.Not, path+".not", depth+1)
		return n
	}
	c.leaf(n, pr, path)
	return n
}

// leaf compiles a comparison or an existence test.
func (c *predCompiler) leaf(n *predNode, pr *agent.Predicate, path string) {
	n.op, n.entity = pr.Op, pr.Entity
	if pr.Entity == (uuid.UUID{}) {
		c.bad(path, "entity is required")
	}
	if pr.Component != "" {
		s, ok := c.ws.reg.ComponentByName(pr.Component)
		if !ok {
			c.bad(path, "unknown component %q; see schema.components", pr.Component)
			return
		}
		n.comp = s
	}
	switch pr.Op {
	case agent.PredExists, agent.PredMissing:
		if pr.Field != "" || pr.Index != nil || len(pr.Value) > 0 {
			c.bad(path, "%s takes an entity and a component, not a field or a value", pr.Op)
		}
		return
	case agent.PredEq, agent.PredNe, agent.PredLt, agent.PredLe, agent.PredGt, agent.PredGe:
	default:
		c.bad(path, "unknown op %q: use eq, ne, lt, le, gt, ge, exists or missing", pr.Op)
		return
	}
	if n.comp == nil || pr.Field == "" {
		c.bad(path, "%s needs a component and a field", pr.Op)
		return
	}
	f, ok := fieldByName(n.comp, pr.Field)
	if !ok {
		c.bad(path, "component %q has no field %q", n.comp.Name, pr.Field)
		return
	}
	n.field = f
	lanes := lanesOf(f.Kind)
	ordering := pr.Op != agent.PredEq && pr.Op != agent.PredNe
	switch {
	case pr.Index != nil:
		if *pr.Index < 0 || *pr.Index >= lanes || lanes < 2 {
			c.bad(path, "index %d: field %q is %s", *pr.Index, f.Name, f.Kind)
			return
		}
		n.index = *pr.Index
	case ordering && lanes != 1:
		c.bad(path, "%s compares numbers: field %q is %s; give an index", pr.Op, f.Name, f.Kind)
		return
	}
	if ordering || n.index >= 0 {
		var x float64
		if err := json.Unmarshal(pr.Value, &x); err != nil {
			c.bad(path, "value: want a number")
			return
		}
		if f.Kind != core.KindFloat64 && f.Kind != core.KindInt && f.Kind != core.KindUint {
			x = float64(float32(x)) // the elements of vectors are float32 too
		}
		n.num = x
		return
	}
	if f.Kind == core.KindArray {
		a, err := decodeArray(f, pr.Value)
		if err != nil {
			c.bad(path, "value: %v", err)
			return
		}
		n.want = a.encode()
		return
	}
	if f.Kind == core.KindText { // compared as JSON, never interned
		var s string
		if err := json.Unmarshal(pr.Value, &s); err != nil {
			c.bad(path, "value: want a string")
			return
		}
		n.want, _ = json.Marshal(s)
		return
	}
	v, err := decodeValue(f.Kind, pr.Value)
	if err != nil {
		c.bad(path, "value: %v", err)
		return
	}
	n.want = encodeValue(v)
}

// fieldByName returns the field of s with the given stable name.
func fieldByName(s *core.ComponentSchema, name string) (*core.FieldSchema, bool) {
	for i := range s.Fields {
		if s.Fields[i].Name == name {
			return &s.Fields[i], true
		}
	}
	return nil, false
}

// lanesOf returns how many numbers a value of kind k holds: 1 for a
// scalar number, 2 to 4 for vectors and quaternions, 0 otherwise.
func lanesOf(k core.ValueKind) int {
	switch k {
	case core.KindInt, core.KindUint, core.KindFloat32, core.KindFloat64:
		return 1
	case core.KindVec2:
		return 2
	case core.KindVec3:
		return 3
	case core.KindVec4, core.KindQuat:
		return 4
	}
	return 0
}

// holds evaluates a compiled predicate on the world now.
func (ws *worldState) holds(n *predNode) bool {
	switch {
	case n.all != nil:
		for _, c := range n.all {
			if !ws.holds(c) {
				return false
			}
		}
		return true
	case n.any != nil:
		return slices.ContainsFunc(n.any, ws.holds)
	case n.not != nil:
		return !ws.holds(n.not)
	}
	exists := ws.ents.Has(n.entity) && (n.comp == nil || slices.Contains(ws.ents.Components(n.entity), n.comp.ID))
	switch n.op {
	case agent.PredExists:
		return exists
	case agent.PredMissing:
		return !exists
	}
	if !exists {
		return false
	}
	v, err := ws.ents.ReadField(core.FieldRef{Entity: n.entity, Component: n.comp.ID, Field: n.field.ID})
	if err != nil {
		return false
	}
	if n.want != nil {
		eq := bytes.Equal(encodeValue(v), n.want)
		return eq == (n.op == agent.PredEq)
	}
	var x float64
	i := 0
	each(v, func(f float64) {
		if i == max(n.index, 0) {
			x = f
		}
		i++
	})
	switch n.op {
	case agent.PredEq:
		return x == n.num
	case agent.PredNe:
		return x != n.num
	case agent.PredLt:
		return x < n.num
	case agent.PredLe:
		return x <= n.num
	case agent.PredGt:
		return x > n.num
	case agent.PredGe:
		return x >= n.num
	}
	return false
}
