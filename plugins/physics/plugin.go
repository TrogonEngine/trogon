//god3:sim

// Package physics is the kinematic collision system (blueprint §8): static
// colliders in a BVH, kinematic colliders and characters in a dynamic
// list, a capsule character controller with sliding, step-up, slope limits
// and floor snapping, ray and sphere casts, layer and mask filters, and
// trigger enter, stay and exit events. See contracts/physics.
//
// Everything here is simulation code (//god3:sim): float products are
// rounded before sums, nothing iterates a map, and every order that can
// change a result is by stable ID, so the editor, headless and game builds
// get the same positions and state hashes.
//
// Mesh colliders take their triangles from mesh assets, through the asset
// registry when the App has one (without it they are ignored). Their
// static triangles join the BVH. Moving triangles stay in the dynamic list.
//
// Not yet: a spatial hash for the dynamic list (a linear scan is faster at
// the counts of the reference game), and trigger mesh colliders.
package physics

import (
	"cmp"
	"slices"
	"uuid"

	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/contracts/physics"
	"github.com/trogonengine/trogon/contracts/world"
	"github.com/trogonengine/trogon/core"
)

// ID is the plugin's ID.
const ID = "physics"

// Plugin is the physics plugin. It requires the world store.
type Plugin struct {
	core.BasePlugin

	withColliders []core.ComponentID
	withChars     []core.ComponentID

	// Step state, kept here so a tick allocates nothing. The world's
	// store, space and views are borrowed: step sets them and clears them
	// before it returns.
	chars         []charRef
	store         world.Store                                               //god3:borrowed
	sp            *space                                                    //god3:borrowed
	cols          world.View[physics.Collider, *physics.Collider]           //god3:borrowed
	globals       world.View[world.GlobalTransform, *world.GlobalTransform] //god3:borrowed
	visitCollider func(world.Entity) bool
	visitChar     func(world.Entity) bool

	// Mesh colliders' meshes, shared by every world; reg is nil without an
	// asset registry.
	reg    assets.Registry
	scope  assets.ScopeID
	meshes map[uuid.UUID]*triMesh
}

// triMesh is a mesh asset's triangles in its own space.
type triMesh struct {
	h      assets.Handle
	rev    uint32 // the asset revision pos and idx hold; 0 until loaded
	failed bool   // the request failed: never loads
	pos    []vec3
	idx    []uint32
}

type charRef struct {
	id uuid.UUID
	e  world.Entity
}

// New returns the plugin.
func New() *Plugin {
	p := &Plugin{
		withColliders: []core.ComponentID{physics.ColliderComponentID, world.GlobalTransformComponentID},
		withChars:     []core.ComponentID{physics.CharacterBodyComponentID, world.TransformComponentID},
		meshes:        map[uuid.UUID]*triMesh{},
	}
	p.visitCollider = p.collider
	p.visitChar = p.character
	return p
}

// ID implements [core.Plugin].
func (*Plugin) ID() string { return ID }

// Requires implements [core.Plugin].
func (*Plugin) Requires() []core.Capability { return []core.Capability{world.Capability} }

// Provides implements [core.Plugin].
func (*Plugin) Provides() []core.Capability { return []core.Capability{physics.Capability} }

// OptionalAfter implements [core.Plugin]: the asset registry, for mesh
// colliders.
func (*Plugin) OptionalAfter() []core.Capability { return []core.Capability{assets.CapAssets} }

// Init takes the asset registry, if there is one, for mesh colliders.
func (p *Plugin) Init(app *core.App) error {
	reg, ok := app.Resource[assets.Registry]()
	if !ok {
		return nil
	}
	s, err := reg.NewScope(ID)
	if err != nil {
		return err
	}
	p.reg, p.scope = reg, s
	return nil
}

// Shutdown releases the meshes.
func (p *Plugin) Shutdown(*core.App) error {
	if p.reg == nil {
		return nil
	}
	reg := p.reg
	p.reg = nil
	return reg.ReleaseScope(p.scope)
}

// Build registers the components, a Space on every world and the step.
func (p *Plugin) Build(app *core.App) error {
	if err := world.Register(app,
		world.Define[physics.Collider](physics.DefaultCollider()),
		world.Define[physics.CharacterBody](physics.DefaultCharacterBody()),
	); err != nil {
		return err
	}
	if err := app.AddWorldHooks(core.WorldHooks{Owner: ID, Create: create, Destroy: destroy}); err != nil {
		return err
	}
	systems, ok := app.Resource[world.Systems]()
	if !ok {
		return core.Codef(core.CodeInternal, "physics: no world.Systems resource")
	}
	return systems.AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{
			Name:      physics.SystemStep,
			After:     []string{"world.propagate"},
			Before:    []string{"world.flush"},
			Reads:     core.Types(core.T[physics.Collider](), core.T[world.Parent]()),
			Writes:    core.Types(core.T[physics.CharacterBody](), core.T[world.Transform](), core.T[world.GlobalTransform]()),
			WritesRes: core.Types(core.T[assets.Registry]()),
		},
		Run: p.step,
	})
}

func create(w *core.World) error {
	sp := &space{}
	w.SetCheckpointResource[physics.Space](sp, sp.capture)
	w.SetDerivedResource[*space](sp)
	return w.AddStateHashSource("physics.triggers", sp.hash)
}

func destroy(w *core.World) error {
	w.RemoveResource[physics.Space]()
	w.RemoveResource[*space]()
	return nil
}

// hash adds the trigger overlaps, simulation state the components do not
// hold, to the world's state hash.
func (sp *space) hash(h *core.StateHasher) {
	h.Uint64(uint64(len(sp.pairs)))
	for _, pr := range sp.pairs {
		h.UUID(pr.trigger)
		h.UUID(pr.other)
	}
}

func byID(a, b shape) int { return compareUUID(a.id, b.id) }

func compareUUID(a, b uuid.UUID) int {
	for i := range a {
		if c := cmp.Compare(a[i], b[i]); c != 0 {
			return c
		}
	}
	return 0
}

// step is the FixedUpdate system: sync colliders, move characters, find
// trigger overlaps.
func (p *Plugin) step(ctx *core.SystemCtx, w *core.World, s world.Store) {
	sp, ok := w.Resource[*space]()
	if !ok {
		return
	}
	p.cols = world.Read[physics.Collider](ctx, s)
	bodies := world.Write[physics.CharacterBody](ctx, s)
	locals := world.Write[world.Transform](ctx, s)
	p.globals = world.Write[world.GlobalTransform](ctx, s)
	globals := p.globals
	p.store, p.sp = s, sp
	defer func() {
		p.store, p.sp = nil, nil
		p.cols, p.globals = world.View[physics.Collider, *physics.Collider]{}, world.View[world.GlobalTransform, *world.GlobalTransform]{}
	}()

	// Colliders.
	sp.prior, sp.kin = sp.kin, sp.prior[:0]
	sp.crushed = sp.crushed[:0]
	sp.scan, sp.dyn, sp.trig, sp.loading = sp.scan[:0], sp.dyn[:0], sp.trig[:0], 0
	s.Each(p.withColliders, p.visitCollider)
	slices.SortFunc(sp.scan, byID)
	slices.SortFunc(sp.trig, byID)
	if !slices.Equal(sp.scan, sp.keys) {
		sp.keys, sp.scan = sp.scan, sp.keys
		p.statics(sp)
	}
	frozen := sp.loading > 0

	// Characters, in stable-ID order; each is an obstacle to the others.
	p.chars = p.chars[:0]
	s.Each(p.withChars, p.visitChar)
	slices.SortFunc(p.chars, func(a, b charRef) int { return compareUUID(a.id, b.id) })
	for _, c := range p.chars {
		var sh shape
		pos := locals.Get(c.e).Position
		if g := globals.Get(c.e); g != nil {
			pos = g.Position
		}
		characterShape(&sh, bodies.Get(c.e), pos)
		sh.id = c.id
		sp.dyn = append(sp.dyn, sh)
	}
	slices.SortStableFunc(sp.dyn, byID)
	sp.collectPushes()

	parents := world.Read[world.Parent](ctx, s)
	dt := float32(1) / float32(max(ctx.Time().TickRate, 1))
	for _, c := range p.chars {
		b, t := bodies.Get(c.e), locals.Get(c.e)
		if !finite3(t.Position) || !(b.Radius > 0) || !(b.Height >= 0) {
			continue
		}
		if frozen {
			b.Velocity = vec3{}
			continue
		}
		// Capsule dimensions and velocity are world-space. Transform
		// the solved displacement back to the parent frame, avoiding
		// repeated round trips of a resting local position.
		var parent *world.GlobalTransform
		pos := t.Position
		if link := parents.Get(c.e); link != nil {
			if e, ok := s.Lookup(link.Entity); ok {
				parent = globals.Get(e)
			}
			if parent == nil || !finite3(parent.Scale) || parent.Scale[0] == 0 || parent.Scale[1] == 0 || parent.Scale[2] == 0 {
				continue
			}
			pos = world.Compose(*parent, *t).Position
		}
		m := mover{sp: sp, id: c.id, b: b}
		end := m.move(m.push(pos), dt)
		if parent == nil {
			t.Position = end
		} else {
			delta := unrotate(parent.Rotation, sub(end, pos))
			for axis := range 3 {
				t.Position[axis] += delta[axis] / parent.Scale[axis]
			}
			end = world.Compose(*parent, *t).Position
		}
		if g := globals.Get(c.e); g != nil {
			g.Position = end
		}
		if i, ok := slices.BinarySearchFunc(sp.dyn, c.id, func(sh shape, id uuid.UUID) int { return compareUUID(sh.id, id) }); ok {
			characterShape(&sp.dyn[i], b, end)
			sp.dyn[i].id = c.id
		}
	}

	sp.triggers()
}

func (p *Plugin) collider(e world.Entity) bool {
	c, g := p.cols.Get(e), p.globals.Get(e)
	var sh shape
	fromCollider(&sh, c, g.Position, g.Rotation, g.Scale)
	sh.id = p.store.ID(e)
	if !finite3(sh.lo) || !finite3(sh.hi) || (sh.isMesh && !finite3(sh.half)) {
		return true // a non-finite collider is ignored (§15)
	}
	if !c.Trigger && c.Motion == physics.MotionKinematic {
		p.sp.kin = append(p.sp.kin, sh)
	}
	if sh.isMesh {
		if c.Trigger || sh.mesh == (uuid.UUID{}) || p.reg == nil {
			return true // not supported (see physics.ShapeMesh), or no registry
		}
		var loading bool
		sh.rev, loading = p.meshRev(sh.mesh)
		if loading {
			p.sp.loading++
		}
		if c.Motion == physics.MotionKinematic {
			p.sp.dyn = p.triangles(p.sp.dyn, &sh)
		} else {
			p.sp.scan = append(p.sp.scan, sh)
		}
		return true
	}
	switch {
	case c.Trigger:
		p.sp.trig = append(p.sp.trig, sh)
	case c.Motion == physics.MotionKinematic:
		p.sp.dyn = append(p.sp.dyn, sh)
	default:
		p.sp.scan = append(p.sp.scan, sh)
	}
	return true
}

func (p *Plugin) character(e world.Entity) bool {
	p.chars = append(p.chars, charRef{id: p.store.ID(e), e: e})
	return true
}

// triggers finds this tick's trigger overlaps and turns the difference
// from the last tick's into events.
func (sp *space) triggers() {
	sp.prev, sp.pairs = sp.pairs, sp.prev[:0]
	for ti := range sp.trig {
		tr := &sp.trig[ti]
		for ci := range sp.dyn {
			c := &sp.dyn[ci]
			if tr.id == c.id || tr.mask&c.layer == 0 || !overlaps(tr.lo, tr.hi, c.lo, c.hi) {
				continue
			}
			if n := len(sp.pairs); n > 0 && sp.pairs[n-1].trigger == tr.id && sp.pairs[n-1].other == c.id {
				continue
			}
			if triggerOverlap(tr, c) {
				sp.pairs = append(sp.pairs, pair{trigger: tr.id, other: c.id})
			}
		}
	}
	sp.events = sp.events[:0]
	i, j := 0, 0
	for i < len(sp.pairs) || j < len(sp.prev) {
		var c int
		switch {
		case i == len(sp.pairs):
			c = 1
		case j == len(sp.prev):
			c = -1
		default:
			if c = compareUUID(sp.pairs[i].trigger, sp.prev[j].trigger); c == 0 {
				c = compareUUID(sp.pairs[i].other, sp.prev[j].other)
			}
		}
		switch {
		case c < 0:
			sp.events = append(sp.events, physics.TriggerEvent{Trigger: sp.pairs[i].trigger, Other: sp.pairs[i].other, Phase: physics.TriggerEnter})
			i++
		case c > 0:
			sp.events = append(sp.events, physics.TriggerEvent{Trigger: sp.prev[j].trigger, Other: sp.prev[j].other, Phase: physics.TriggerExit})
			j++
		default:
			sp.events = append(sp.events, physics.TriggerEvent{Trigger: sp.pairs[i].trigger, Other: sp.pairs[i].other, Phase: physics.TriggerStay})
			i, j = i+1, j+1
		}
	}
}

// statics rebuilds the static shapes and the BVH from sp.keys: each mesh
// record becomes its triangles, in index order, at its transform.
func (p *Plugin) statics(sp *space) {
	sp.statics = sp.statics[:0]
	for i := range sp.keys {
		k := &sp.keys[i]
		if !k.isMesh {
			sp.statics = append(sp.statics, *k)
			continue
		}
		sp.statics = p.triangles(sp.statics, k)
	}
	sp.tree.build(sp.statics)
	sp.rebuilt++
}

// meshRev returns the loaded revision of a mesh collider's mesh (0 if it
// never loaded), requesting it on first sight, and whether it is still
// loading. A hot reload brings a new revision, which rebuilds the statics.
func (p *Plugin) meshRev(g uuid.UUID) (uint32, bool) {
	m := p.meshes[g]
	if m == nil {
		m = &triMesh{}
		p.meshes[g] = m
		h, err := p.reg.Request(p.scope, assets.GUID(g), assets.KindMesh)
		if err != nil {
			m.failed = true
		}
		m.h = h
	}
	if m.failed {
		return 0, false
	}
	st := p.reg.Status(m.h)
	switch st.State {
	case assets.StatePending:
		return m.rev, m.rev == 0
	case assets.StateReady:
		if st.Revision != m.rev {
			p.loadMesh(m, st.Revision)
		}
	}
	return m.rev, false
}

func (p *Plugin) loadMesh(m *triMesh, rev uint32) {
	a, ok := p.reg.Mesh(m.h)
	if !ok {
		return
	}
	m.pos = m.pos[:0]
	for v := range int(a.VertexCount) {
		m.pos = append(m.pos, vec3(a.Position(v)))
	}
	m.idx = m.idx[:0]
	for i := range a.IndexCount() {
		m.idx = append(m.idx, a.Index(i)) // statics skips a triangle with one out of range
	}
	m.rev = rev
}

func (p *Plugin) triangles(dst []shape, k *shape) []shape {
	m := p.meshes[k.mesh]
	if m == nil || k.rev == 0 || m.rev != k.rev {
		return dst
	}
	at := func(v uint32) vec3 { return add(k.center, rotate(k.rot, mul(m.pos[v], k.half))) }
	n := uint32(len(m.pos))
	for t := 0; t+2 < len(m.idx); t += 3 {
		if m.idx[t] >= n || m.idx[t+1] >= n || m.idx[t+2] >= n {
			continue
		}
		sh := shape{id: k.id, tri: true, layer: k.layer, a: at(m.idx[t]), b: at(m.idx[t+1]), c: at(m.idx[t+2])}
		if _, l := normalize(cross(sub(sh.b, sh.a), sub(sh.c, sh.a))); l == 0 || !finite3(sh.a) || !finite3(sh.b) || !finite3(sh.c) {
			continue // degenerate
		}
		sh.bounds()
		dst = append(dst, sh)
	}
	return dst
}
