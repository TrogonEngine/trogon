//god3:sim

// Package physics is the collision and dynamics system (blueprint §8):
// static colliders in a BVH, kinematic colliders, characters and rigid
// bodies in a dynamic list, a capsule character controller with sliding,
// step-up, slope limits and floor snapping, rigid-body dynamics with
// friction, restitution, stacking, sleeping, impulses, forces and torques,
// ray, sphere, capsule and box casts (boxcast.go), all-hits ray casts,
// sphere, capsule and box overlaps, layer and mask filters, and trigger and
// contact enter, stay and exit events. See contracts/physics.
//
// Everything here is simulation code (//god3:sim): float products are
// rounded before sums, nothing iterates a map, and every order that can
// change a result is by stable ID, so the editor, headless and game builds
// get the same positions and state hashes.
//
// Mesh colliders take their triangles from mesh assets, through the asset
// registry when the App has one (without it they are ignored). Their
// static triangles join the BVH. Moving triangles stay in the dynamic list.
// A mesh trigger's triangles join the trigger list, rebuilt every step: it
// reports what crosses them, not what is inside the mesh.
//
// A mesh can also be a solid that moves: a hull collider is the convex hull
// of the mesh's corners (convex.go: quickhull, near corners welded, at most
// 32 corners kept), and a compound collider is up to 16 hulls of it
// (compound.go: one per group of triangles that share corners, split
// where that saves much volume, merged when there are too many). Both are
// built once per mesh revision and scale and shared, and either can be a
// rigid body, with mass from the hulls' volumes. Hulls touch every shape
// by separating axes over faces and edges (hull.go). The parts of a
// compound are only an outline: a hollow fills, and parts that overlap
// count their shared volume twice.
//
// Rigid bodies are in body.go (what a body is, from its components and
// back), manifold.go (where two shapes touch), solver.go (the contact
// solver) and dynamics.go (the step that ties them together). Joints are in
// joint.go (from and to the components) and pin.go (in the solver).
//
// Terrain is in ground.go (the grounds of a space, and rays), soil.go (the
// surface near a query), groundtouch.go, groundsweep.go and groundbody.go.
// Grounds are in none of the lists above.
//
// Repeated local queries over large dynamic lists use a spatial hash, and
// so do triggers. Small scenes and long casts use a linear scan.
//
// A collider whose entity and components are what the last step saw keeps
// the shape that step built (seen.go); statics that all kept theirs keep
// the BVH without being compared.
package physics

import (
	"cmp"
	"encoding/binary"
	"log/slog"
	"slices"
	"sort"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// ID is the plugin's ID.
const ID = "physics"

// Plugin is the physics plugin. It requires the world store.
type Plugin struct {
	core.BasePlugin

	withColliders []core.ComponentID
	withChars     []core.ComponentID
	withBodies    []core.ComponentID
	withJoints    []core.ComponentID

	// Step state, kept here so a tick allocates nothing. The world's
	// store, space and views are borrowed: step sets them and clears them
	// before it returns.
	refs          []charRef                                                 // this step's rigid bodies, parallel to space.d.bodies
	bodies        int                                                       // rigid bodies not yet seen in the collider pass
	hinged        []charRef                                                 // this step's joints, parallel to space.d.joints
	nested        []int32                                                   // writeBodies scratch
	woken         []world.Entity                                            // syncBodies' answer
	store         world.Store                                               //god3:borrowed
	sp            *space                                                    //god3:borrowed
	authored      world.View[CompoundShape, *CompoundShape]                 //god3:borrowed
	cols          world.View[physics.Collider, *physics.Collider]           //god3:borrowed
	globals       world.View[world.GlobalTransform, *world.GlobalTransform] //god3:borrowed
	locals        world.View[world.Transform, *world.Transform]             //god3:borrowed
	parents       world.View[world.Parent, *world.Parent]                   //god3:borrowed
	rigid         world.View[physics.RigidBody, *physics.RigidBody]         //god3:borrowed
	joints        world.View[physics.Joint, *physics.Joint]                 //god3:borrowed
	visitCollider func(world.Entity) bool
	visitRow      func(world.Entity, uuid.UUID, *world.GlobalTransform, any, any) bool
	visitChar     func(world.Entity) bool
	visitBody     func(world.Entity) bool
	countBody     func(world.Entity) bool
	visitJoint    func(world.Entity) bool

	// Mesh colliders' meshes, shared by every world; reg is nil without an
	// asset registry.
	reg    assets.Registry
	scope  assets.ScopeID
	meshes map[uuid.UUID]*triMesh
	held   []*triMesh // those in meshes, in the order they came
	steps  uint64     // of all worlds
}

// triMesh is a mesh asset's triangles in its own space.
type triMesh struct {
	id     uuid.UUID
	h      assets.Handle
	rev    uint32 // the asset revision pos and idx hold; 0 until loaded
	failed bool   // the request failed: never loads
	pos    []vec3
	idx    []uint32
	solids []meshSolid // hulls and compounds built from it, at this rev
	uses   []meshUse   // the worlds that hold it
}

// meshUse is the last step of a world that had a collider with the mesh.
type meshUse struct {
	sp   *space //god3:borrowed
	pass uint64
}

// meshSolid is a hull or compound of a mesh at a scale; neither if the
// mesh makes none.
type meshSolid struct {
	scale vec3
	kind  uint8
	cvx   *convex
	parts *compound
	step  uint64 // the last one that took it from here
}

const (
	// maxSolids is how many scales of a mesh keep their hull or compound
	// while nothing moves with it. A collider at rest has its own.
	maxSolids = 8
	solidIdle = 64 // steps after which nothing does
	// meshIdle is how many steps a world holds a mesh that no collider of it
	// has any more: 5 minutes at 60 a second. The world waits for one that
	// comes back later, and so does one that is restored to a time before.
	meshIdle = 18000
)

type charRef struct {
	id uuid.UUID
	e  world.Entity
	at int32 // a rigid body's collider in space.colliders
}

// NewPlugin returns the plugin.
func NewPlugin() *Plugin {
	p := &Plugin{
		withColliders: []core.ComponentID{physics.ColliderComponentID, world.GlobalTransformComponentID},
		withChars:     []core.ComponentID{physics.CharacterBodyComponentID, world.TransformComponentID},
		withBodies:    []core.ComponentID{physics.RigidBodyComponentID},
		withJoints:    []core.ComponentID{physics.JointComponentID},
		meshes:        map[uuid.UUID]*triMesh{},
	}
	p.visitCollider = p.collider
	p.visitRow = p.colliderRow
	p.visitChar = p.character
	p.visitBody = p.bodyWithoutShape
	p.countBody = func(world.Entity) bool { p.sp.bodyCount++; return true }
	p.visitJoint = p.jointed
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

// Components returns the component types the plugin registers, for tools that
// read scenes without an App.
func Components() []world.ComponentType {
	return []world.ComponentType{
		world.Define[CompoundShape](defaultCompoundShape()),
		world.Define[physics.Collider](physics.DefaultCollider()),
		world.Define[physics.CharacterBody](physics.DefaultCharacterBody()),
		world.Define[physics.RigidBody](physics.DefaultRigidBody()),
		world.Define[physics.Joint](physics.DefaultJoint()),
	}
}

// Build registers the components, a Space on every world and the step.
func (p *Plugin) Build(app *core.App) error {
	if err := world.Register(app, Components()...); err != nil {
		return err
	}
	if err := app.AddWorldHooks(core.WorldHooks{Owner: ID, Create: create, Destroy: p.destroy}); err != nil {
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
			Reads:     core.Types(core.T[physics.Collider](), core.T[CompoundShape](), core.T[world.Parent]()),
			Writes:    core.Types(core.T[physics.CharacterBody](), core.T[physics.RigidBody](), core.T[physics.Joint](), core.T[world.Transform](), core.T[world.GlobalTransform]()),
			WritesRes: core.Types(core.T[assets.Registry]()),
			// It moves everything in the world's Space, which no system
			// declares: one that queries the Space at the same time would
			// read it torn, and its queries share the Space's scratch.
			Alone: true,
		},
		Run: p.step,
	})
}

// SceneCheckpoint keeps physics when a starter scene is unloaded and
// recreated in the same app. The host restores the world store first.
func SceneCheckpoint(w *core.World) func(*core.World) {
	sp, ok := w.Resource[*space]()
	if !ok {
		return func(*core.World) {}
	}
	restore := sp.snapshot()
	return func(dst *core.World) { restore(dst.MustResource[*space]()) }
}

func create(w *core.World) error {
	sp := &space{d: dynamics{gravity: physics.DefaultGravity()}}
	w.SetCheckpointResource[physics.Space](sp, sp.capture)
	w.SetDerivedResource[*space](sp)
	return w.AddStateHashSource("physics.triggers", sp.hash)
}

func (p *Plugin) destroy(w *core.World) error {
	if sp, ok := w.Resource[*space](); ok {
		p.releaseMeshes(sp, true)
	}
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
	sp.d.hash(h)
	sp.hashGrounds(h)
	sp.hashCompounds(h)
}

func byID(a, b shape) int { return compareUUID(a.id, b.id) }

// compareUUID orders IDs by their bytes, eight at a time.
func compareUUID(a, b uuid.UUID) int {
	if c := cmp.Compare(binary.BigEndian.Uint64(a[:8]), binary.BigEndian.Uint64(b[:8])); c != 0 {
		return c
	}
	return cmp.Compare(binary.BigEndian.Uint64(a[8:]), binary.BigEndian.Uint64(b[8:]))
}

// sortShapes orders large shape records by moving indices first. Recheck
// last tick's permutation even when the count is unchanged. Original index
// breaks ties so mesh triangles and co-located characters keep scan order.
func (sp *space) sortShapes(shapes []shape, order []int32) []int32 {
	n := len(shapes)
	if n < 2 {
		return order
	}
	if len(order) != n {
		order = slices.Grow(order[:0], n)[:n]
		for i := range order {
			order[i] = int32(i)
		}
	}
	compare := func(a, b int32) int {
		if c := compareUUID(shapes[a].id, shapes[b].id); c != 0 {
			return c
		}
		return cmp.Compare(a, b)
	}
	if !slices.IsSortedFunc(order, compare) {
		slices.SortFunc(order, compare)
	}

	// Walk each cycle once, marking completed destinations in query scratch.
	sp.cand = append(sp.cand[:0], order...)
	for i, src := range sp.cand {
		if src == int32(i) {
			continue
		}
		saved := shapes[i]
		dst := int32(i)
		for src != int32(i) {
			shapes[dst] = shapes[src]
			sp.cand[dst] = dst
			dst, src = src, sp.cand[src]
		}
		shapes[dst] = saved
		sp.cand[dst] = dst
	}
	sp.cand = sp.cand[:0]
	return order
}

// scanMembers reuses only membership and stable-ID order. Values such
// as velocities, joint endpoints and breakage are read on every step.
func (p *Plugin) scanMembers() {
	sp := p.sp
	changes, tracked := p.store.(world.StructuralChanges)
	if tracked && sp.membersKnown && !changes.StructureChangedSince(sp.membersAt) {
		return
	}
	sp.membersKnown = false
	sp.bodyCount = 0
	p.store.Each(p.withBodies, p.countBody)
	sp.chars = sp.chars[:0]
	p.store.Each(p.withChars, p.visitChar)
	sp.charOrder.sort(sp.chars)
	sp.jointRefs = sp.jointRefs[:0]
	p.store.Each(p.withJoints, p.visitJoint)
	sp.jointOrder.sort(sp.jointRefs)
	if tracked {
		sp.membersAt = p.store.Changes()
		sp.membersKnown = true
	}
}

// step is the FixedUpdate system: sync colliders, move characters, simulate
// rigid bodies, find trigger overlaps.
func (p *Plugin) step(ctx *core.SystemCtx, w *core.World, s world.Store) {
	sp, ok := w.Resource[*space]()
	if !ok {
		return
	}
	p.authored = world.Read[CompoundShape](ctx, s)
	p.cols = world.Read[physics.Collider](ctx, s)
	// Scanning colliders only reads transforms. Opening a write view
	// would invalidate cached scene data even in a stationary world.
	p.globals = world.Read[world.GlobalTransform](ctx, s)
	p.locals = world.Read[world.Transform](ctx, s)
	parents := world.Read[world.Parent](ctx, s)
	p.parents, p.rigid = parents, world.Read[physics.RigidBody](ctx, s)
	p.joints = world.Read[physics.Joint](ctx, s)
	p.store, p.sp = s, sp
	defer func() {
		p.store, p.sp = nil, nil
		p.locals, p.parents = world.View[world.Transform, *world.Transform]{}, world.View[world.Parent, *world.Parent]{}
		p.rigid = world.View[physics.RigidBody, *physics.RigidBody]{}
		p.joints = world.View[physics.Joint, *physics.Joint]{}
		p.authored = world.View[CompoundShape, *CompoundShape]{}
		p.cols, p.globals = world.View[physics.Collider, *physics.Collider]{}, world.View[world.GlobalTransform, *world.GlobalTransform]{}
	}()

	// Colliders.
	if len(sp.compounds) != 0 {
		p.pruneCompounds()
	}
	sp.grid.reset()
	sp.trigGrid.reset()
	sp.prior, sp.kin = sp.kin, sp.prior[:0]
	sp.crushed = sp.crushed[:0]
	sp.scan, sp.dyn, sp.trig, sp.loading = sp.scan[:0], sp.dyn[:0], sp.trig[:0], 0
	p.refs = p.refs[:0]
	sp.d.refused, sp.d.refusedWas = sp.d.refusedWas[:0], sp.d.refused
	sp.pass++
	p.steps++
	sp.visitedWas = sp.visited
	sp.visited, sp.scanSame = 0, 0
	sp.changedKeys, sp.stirs = sp.changedKeys[:0], sp.stirs[:0]
	// No components can be added or removed during this system. A static
	// world needs no per-entity rigid body lookup.
	p.scanMembers()
	p.bodies = sp.bodyCount
	if rows, ok := s.(world.GlobalRows); ok {
		rows.EachGlobal(physics.ColliderComponentID, CompoundShapeComponentID, p.visitRow)
	} else {
		s.Each(p.withColliders, p.visitCollider)
	}
	// Look for rigid bodies without a collider only if there are more
	// bodies than the collider pass saw.
	if p.bodies != 0 {
		s.Each(p.withBodies, p.visitBody)
	}
	sp.trigOrder = sp.sortShapes(sp.trig, sp.trigOrder)
	// When every static is the one at its place in the last step's scan,
	// the keys still match it.
	// A checkpoint retains keys but discards the previous scan. An empty
	// first scan can therefore still mean every collider was removed.
	same := sp.scanSame == len(sp.scan) && sp.scanWas == len(sp.scan) && len(sp.keys) == len(sp.scan)
	sp.scanWas = len(sp.scan)
	if !same && !sp.updateStaticSlots() && sp.syncStaticKeys() {
		p.statics(sp)
	}
	frozen := sp.loading > 0

	// Characters, in stable-ID order; each is an obstacle to the others.
	var bodies world.View[physics.CharacterBody, *physics.CharacterBody]
	if len(sp.chars) > 0 {
		p.locals = world.Write[world.Transform](ctx, s)
		p.globals = world.Write[world.GlobalTransform](ctx, s)
		bodies = world.Write[physics.CharacterBody](ctx, s)
	}
	locals, globals := p.locals, p.globals
	for _, c := range sp.chars {
		var sh shape
		pos := locals.Get(c.e).Position
		if g := globals.Get(c.e); g != nil {
			pos = g.Position
		}
		characterShape(&sh, bodies.Get(c.e), pos)
		sh.id = c.id
		sp.dyn = append(sp.dyn, sh)
	}
	if len(sp.dyn) != len(sp.chars) {
		sp.dynOrder = sp.sortShapes(sp.dyn, sp.dynOrder)
	}
	p.syncBodies()
	if len(p.woken) > 0 {
		p.rigid = world.Write[physics.RigidBody](ctx, s)
		for _, e := range p.woken {
			p.rigid.Get(e).Sleeping = false
		}
	}
	sp.collectPushes(len(sp.chars) != 0)

	dt := float32(1) / float32(max(ctx.Time().TickRate, 1))
	// The character shapes are still in sp.chars order after the stable
	// sort and body merge. Walk them once, skipping other shapes even
	// when a kinematic collider shares the character's ID.
	next := 0
	for _, c := range sp.chars {
		for !sp.dyn[next].char {
			next++
		}
		i := next
		next++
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
		characterShape(&sp.dyn[i], b, end)
		sp.dyn[i].id = c.id
		sp.grid.update(i, &sp.dyn[i])
	}

	p.syncJoints()
	if !frozen {
		sp.simulate(dt)
		// A write view invalidates incremental readers even without a write.
		// A sleeping pile needs no publication unless load repaired input.
		if len(sp.d.bodies) != 0 && (!sp.d.settled || sp.d.correctVelocity) {
			if len(sp.chars) == 0 && !sp.d.settled {
				p.locals = world.Write[world.Transform](ctx, s)
				p.globals = world.Write[world.GlobalTransform](ctx, s)
			}
			p.rigid = world.Write[physics.RigidBody](ctx, s)
			p.writeBodies()
		}
		if len(sp.d.breaks) != 0 {
			p.joints = world.Write[physics.Joint](ctx, s)
		}
		p.writeJoints()
	} else {
		sp.d.hold()
	}
	sp.triggers()
	p.releaseMeshes(sp, false)
}

func (p *Plugin) collider(e world.Entity) bool {
	c, g := p.cols.Get(e), p.globals.Get(e)
	var authored *CompoundShape
	if c.Shape == physics.ShapeBox && !c.Trigger {
		authored = p.authored.Get(e)
	}
	return p.processCollider(e, p.store.ID(e), g, c, authored)
}

func (p *Plugin) colliderRow(e world.Entity, id uuid.UUID, g *world.GlobalTransform, col, extra any) bool {
	authored, _ := extra.(*CompoundShape)
	return p.processCollider(e, id, g, col.(*physics.Collider), authored)
}

func (p *Plugin) processCollider(e world.Entity, id uuid.UUID, g *world.GlobalTransform, c *physics.Collider, authored *CompoundShape) bool {
	sp := p.sp
	in, last := sp.seen(e, id, c, g)
	if in.action != 1 && (authored != nil || len(sp.compounds) != 0) {
		sp.syncCompound(id, c, authored)
	}
	// Only a primitive actually filed at this offset last pass is reusable.
	// Earlier appends cannot have overwritten it or grown the backing array
	// while the cursor is still below scanWas. Rigid bodies are independent
	// components and can appear without any change to the collider.
	var b *physics.RigidBody
	if p.bodies != 0 {
		b = p.rigid.Get(e)
	}
	if at := len(sp.scan); last && in.action != 0 && in.scanAt == int32(at) && at < sp.scanWas && b == nil {
		sp.scan = sp.scan[:at+1]
		sp.scanSame++
		return true
	}
	p.fileCollider(in, b, last)
	return true
}

func (p *Plugin) fileCollider(in *colliderInput, b *physics.RigidBody, last bool) {
	sp := p.sp
	m := &sp.colliders[sp.visited-1]
	if m.base.fromMesh != 0 && p.solidify(m) {
		sp.loading++ // the world waits for it
		in.scanAt = -1
		return
	}
	if b != nil {
		p.bodies--
		why := p.refusal(in, m, b)
		if why == "" {
			p.refs = append(p.refs, charRef{id: in.id, e: in.e, at: int32(sp.visited - 1)})
			in.scanAt = -1
			return
		}
		sp.d.refuse(in.id, why)
	}
	sh := m.sh
	if in.c.Motion == physics.MotionKinematic {
		sh.turn = m.turn
	}
	at := len(sp.scan)
	p.add(&in.c, &sh, m)
	if len(sp.scan) == at {
		in.scanAt = -1
		return
	}
	if last && in.scanAt == int32(at) && in.scanRev == sh.rev {
		sp.scanSame++
	} else if at < len(sp.keyAt) && len(sp.changedKeys) < len(sp.keyAt)/8 {
		sp.changedKeys = append(sp.changedKeys, sp.keyAt[at])
	}
	in.scanAt, in.scanRev = int32(at), sh.rev
}

// add files the shape sh of collider c in the step's lists. With m, the
// collider as seen.go keeps it, a moving or trigger mesh reuses its
// triangles.
func (p *Plugin) add(c *physics.Collider, sh *shape, m *seenCollider) {
	if !finite3(sh.lo) || !finite3(sh.hi) || (sh.isMesh && !finite3(sh.half)) || sh.unbuilt() {
		return // a non-finite collider is ignored (§15), and so is a missing mesh
	}
	if !c.Trigger && c.Motion == physics.MotionKinematic {
		p.sp.kin = append(p.sp.kin, *sh)
	}
	if sh.isMesh {
		if sh.mesh == (uuid.UUID{}) || p.reg == nil {
			return // no mesh, or no registry
		}
		var loading bool
		sh.rev, loading = p.meshRev(sh.mesh)
		if loading {
			p.sp.loading++
		}
		switch {
		case c.Trigger && m != nil:
			p.sp.trig = p.seenTriangles(p.sp.trig, m, sh)
		case c.Trigger:
			p.sp.trig = p.triangles(p.sp.trig, sh)
		case c.Motion == physics.MotionKinematic && m != nil:
			p.sp.dyn = p.seenTriangles(p.sp.dyn, m, sh)
		case c.Motion == physics.MotionKinematic:
			p.sp.dyn = p.triangles(p.sp.dyn, sh)
		default:
			p.sp.scan = append(p.sp.scan, *sh)
		}
		return
	}
	switch {
	case c.Trigger:
		p.sp.trig = append(p.sp.trig, *sh)
	case c.Motion == physics.MotionKinematic:
		p.sp.dyn = append(p.sp.dyn, *sh)
	default:
		p.sp.scan = append(p.sp.scan, *sh)
	}
}

func (p *Plugin) character(e world.Entity) bool {
	p.sp.chars = append(p.sp.chars, charRef{id: p.store.ID(e), e: e})
	return true
}

// triggers finds this tick's trigger overlaps and turns the difference
// from the last tick's into events. A mesh trigger is a run of triangles
// with one ID in sp.trig, and a moving mesh a run in sp.dyn: a pair is
// recorded once, when any of its triangles overlap.
func (sp *space) triggers() {
	sp.prev, sp.pairs = sp.pairs, sp.prev[:0]
	for ti := 0; ti < len(sp.trig); {
		tr := &sp.trig[ti]
		tj, lo, hi := ti+1, tr.lo, tr.hi
		for tj < len(sp.trig) && sp.trig[tj].id == tr.id {
			lo, hi = vmin(lo, sp.trig[tj].lo), vmax(hi, sp.trig[tj].hi)
			tj++
		}
		run := sp.trig[ti:tj]
		ti = tj
		// The dynamic shapes near the trigger, in the order of a scan.
		sp.cand = sp.grid.overlap(sp.dyn, lo, hi, tr.mask, 0, sp.cand[:0])
		for _, i := range sp.cand {
			c := &sp.dyn[i]
			if tr.id == c.id {
				continue
			}
			if n := len(sp.pairs); n > 0 && sp.pairs[n-1].trigger == tr.id && sp.pairs[n-1].other == c.id {
				continue
			}
			for k := range run {
				if overlaps(run[k].lo, run[k].hi, c.lo, c.hi) && sp.colliderOverlap(&run[k], c) {
					sp.pairs = append(sp.pairs, pair{trigger: tr.id, other: c.id})
					break
				}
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

// updateStaticSlots handles sparse changes without sorting or copying the
// other shapes. scanSame already certifies every slot outside changedKeys.
// First validate the entire patch: changes in storage order or membership
// must leave all old keys intact for the ordinary rebuild path.
func (sp *space) updateStaticSlots() bool {
	n := len(sp.scan)
	if len(sp.changedKeys) == 0 || sp.scanSame+len(sp.changedKeys) != n ||
		len(sp.keys) != n || len(sp.order) != n || len(sp.statics) != n || sp.hasDecks {
		return false
	}
	changed, bounds := false, false
	for _, i := range sp.changedKeys {
		prev, next := &sp.keys[i], &sp.scan[sp.order[i]]
		// Mesh expansion can shift static indices even when the overall
		// counts match. Require a one-to-one slot for every edited key.
		if prev.isMesh || next.isMesh || prev.id != next.id || sp.statics[i].id != prev.id {
			return false
		}
		changed = changed || *prev != *next
		bounds = bounds || !same3(prev.lo, next.lo) || !same3(prev.hi, next.hi)
	}
	if !changed {
		return true
	}
	for _, i := range sp.changedKeys {
		prev, next := &sp.keys[i], &sp.scan[sp.order[i]]
		if *prev != *next {
			sp.stir(boundsOf(prev))
			sp.stir(boundsOf(next))
		}
		*prev = *next
		sp.statics[i] = *next
	}
	if bounds {
		sp.tree.refitChanged(sp.statics, sp.changedKeys)
	}
	sp.rebuilt++
	return true
}

// stir notes where a static changed, for the bodies that sleep there: also if
// only its layers did.
func (sp *space) stir(b span) {
	if len(sp.d.bodies) > 0 {
		sp.stirs = append(sp.stirs, shape{lo: b.lo, hi: b.hi})
	}
}

// stirChanged notes where the statics of changedIDs are now.
func (sp *space) stirChanged() {
	// stir discards every span without a previous body. Skip the lookup
	// and the triangle bounds as well, both before and after the rebuild.
	if len(sp.d.bodies) == 0 {
		return
	}
	// syncStaticKeys merges IDs in order. Walk both lists once for a
	// dense edit. For a few edits in a large mesh, jump over long runs
	// by searching IDs alone, without copying shapes into a comparator.
	sparse := len(sp.changedIDs) < len(sp.statics)/16
	i := 0
	for _, id := range sp.changedIDs {
		if sparse {
			skip, _ := sort.Find(len(sp.statics)-i, func(j int) int {
				return compareUUID(id, sp.statics[i+j].id)
			})
			i += skip
		} else {
			for i < len(sp.statics) && compareUUID(sp.statics[i].id, id) < 0 {
				i++
			}
		}
		if i == len(sp.statics) {
			return
		}
		if sp.statics[i].id == id {
			end := runEnd(sp.statics, i)
			sp.stir(hullOf(sp.statics[i:end]))
			i = end
		}
	}
}

// syncStaticKeys compares the current scan against the BVH inputs. Usually
// the ECS traversal order is unchanged, even if characters are moving.
// Sorting only indices avoids moving whole shapes when that order changes.
func (sp *space) syncStaticKeys() bool {
	if len(sp.order) == len(sp.scan) && len(sp.keys) == len(sp.scan) {
		match := true
		for i, slot := range sp.order {
			if !sp.keys[i].equal(&sp.scan[slot]) {
				match = false
				break
			}
		}
		if match {
			return false
		}
	} else {
		sp.order = slices.Grow(sp.order[:0], len(sp.scan))[:len(sp.scan)]
		for i := range sp.order {
			sp.order[i] = i
		}
	}
	compare := func(i, j int) int { return compareUUID(sp.scan[i].id, sp.scan[j].id) }
	// A store can reorder or replace entities without changing the count.
	// Update the permutation before comparing all shape fields, including
	// the mesh revision. A pure reorder must not rebuild the BVH.
	slices.SortFunc(sp.order, compare)
	sp.keyAt = slices.Grow(sp.keyAt[:0], len(sp.order))[:len(sp.order)]
	sp.changedKeys = slices.Grow(sp.changedKeys[:0], len(sp.order)/8)
	sp.changedIDs = sp.changedIDs[:0]
	k := 0
	for i, slot := range sp.order {
		sp.keyAt[slot] = i
		now := &sp.scan[slot]
		for k < len(sp.keys) && compareUUID(sp.keys[k].id, now.id) < 0 {
			sp.changedIDs = append(sp.changedIDs, sp.keys[k].id)
			k++
		}
		if k == len(sp.keys) || sp.keys[k].id != now.id {
			sp.changedIDs = append(sp.changedIDs, now.id)
			continue
		}
		if !sp.keys[k].equal(now) {
			sp.changedIDs = append(sp.changedIDs, now.id)
		}
		k++
	}
	for ; k < len(sp.keys); k++ {
		sp.changedIDs = append(sp.changedIDs, sp.keys[k].id)
	}
	if len(sp.changedIDs) == 0 {
		return false
	}
	sp.keys = slices.Grow(sp.keys[:0], len(sp.order))[:len(sp.order)]
	for i, slot := range sp.order {
		sp.keys[i] = sp.scan[slot]
	}
	return true
}

// statics rebuilds the static shapes and the BVH from sp.keys: each mesh
// record becomes its triangles, in index order, at its transform.
func (p *Plugin) statics(sp *space) {
	sp.stirChanged() // where they were
	sp.statics = sp.statics[:0]
	for i := range sp.keys {
		k := &sp.keys[i]
		if !k.isMesh {
			sp.statics = append(sp.statics, *k)
			continue
		}
		sp.statics = p.triangles(sp.statics, k)
	}
	sp.addDecks()
	sp.stirChanged()
	sp.tree.build(sp.statics)
	sp.rebuilt++
}

// meshRev returns the loaded revision of a mesh collider's mesh (0 if it
// never loaded), requesting it on first sight, and whether it is still
// loading. A hot reload brings a new revision, which rebuilds the statics.
func (p *Plugin) meshRev(g uuid.UUID) (uint32, bool) {
	m := p.meshes[g]
	if m == nil {
		m = &triMesh{id: g}
		p.meshes[g] = m
		p.held = append(p.held, m)
		h, err := p.reg.Request(p.scope, assets.GUID(g), assets.KindMesh)
		if err != nil {
			m.failed = true
		}
		m.h = h
	}
	m.use(p.sp)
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

// use notes that a collider of sp has the mesh in this step.
func (m *triMesh) use(sp *space) {
	for i := range m.uses {
		if m.uses[i].sp == sp {
			m.uses[i].pass = sp.pass
			return
		}
	}
	m.uses = append(m.uses, meshUse{sp, sp.pass})
}

// releaseMeshes gives up the meshes that no world holds any more. sp lets go
// of those it has not used for a while, or of all if it is gone; a world
// that is paused keeps its own.
func (p *Plugin) releaseMeshes(sp *space, gone bool) {
	k := 0
	for _, m := range p.held {
		for i := range m.uses {
			if m.uses[i].sp == sp && (gone || sp.pass-m.uses[i].pass > meshIdle) {
				m.uses = slices.Delete(m.uses, i, i+1)
				break
			}
		}
		if len(m.uses) > 0 {
			p.held[k] = m
			k++
			continue
		}
		delete(p.meshes, m.id)
		if p.reg == nil || m.failed {
			continue
		}
		if err := p.reg.Release(p.scope, m.h); err != nil {
			slog.Error("physics: releasing a mesh", "mesh", m.id, "err", err)
		}
	}
	clear(p.held[k:])
	p.held = p.held[:k]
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
	m.solids = m.solids[:0]
}

// solidify builds the hull or compound of collider m from its mesh, unless
// it has it at the mesh's revision, and reports whether the mesh is still
// loading. A mesh that is missing, did not load or makes no solid leaves
// the shape unbuilt.
func (p *Plugin) solidify(m *seenCollider) bool {
	b := &m.base
	if b.mesh == (uuid.UUID{}) || p.reg == nil || !finite3(b.half) {
		m.sh = *b
		return false
	}
	rev, loading := p.meshRev(b.mesh)
	if loading {
		return true
	}
	if m.solidOK && m.solidRev == rev {
		return false
	}
	m.sh = *b
	m.sh.rev = rev
	p.build(&m.sh)
	m.solidRev, m.solidOK, m.massOK = rev, true, false
	return false
}

// build gives sh, a hull or compound of a mesh at its revision, its
// shape, from the mesh's cache or new.
func (p *Plugin) build(sh *shape) {
	m := p.meshes[sh.mesh]
	if m == nil || sh.rev == 0 || m.rev != sh.rev {
		return
	}
	at := -1
	for i := range m.solids {
		if e := &m.solids[i]; e.kind == sh.fromMesh && same3(e.scale, sh.half) {
			at = i
		}
	}
	if at < 0 {
		e := meshSolid{scale: sh.half, kind: sh.fromMesh}
		e.cvx, e.parts = m.solid(sh.half, sh.fromMesh)
		if len(m.solids) >= maxSolids {
			m.solids = slices.DeleteFunc(m.solids, func(e meshSolid) bool { return p.steps-e.step > solidIdle })
		}
		m.solids = append(m.solids, e)
		at = len(m.solids) - 1
	}
	e := &m.solids[at]
	e.step = p.steps
	var shift vec3
	switch {
	case e.cvx != nil:
		sh.cvx, shift = e.cvx, e.cvx.mass.shift
	case e.parts != nil:
		sh.parts, shift = e.parts, e.parts.mass.shift
	default:
		return
	}
	sh.center = add(sh.center, rotate(sh.rot, shift))
	sh.bounds()
}

// solid builds the mesh's hull, or its compound of hulls, scaled per axis.
func (m *triMesh) solid(scl vec3, kind uint8) (*convex, *compound) {
	pos := make([]vec3, len(m.pos))
	for i, v := range m.pos {
		pos[i] = mul(v, scl)
	}
	if kind == meshHull {
		var pts []vec3
		n := uint32(len(pos))
		for t := 0; t+2 < len(m.idx); t += 3 {
			if m.idx[t] < n && m.idx[t+1] < n && m.idx[t+2] < n {
				pts = append(pts, pos[m.idx[t]], pos[m.idx[t+1]], pos[m.idx[t+2]])
			}
		}
		c, err := convexOf(pts)
		if err != nil {
			return nil, nil
		}
		return c, nil
	}
	hulls, err := piecesOf(pos, m.idx)
	if err != nil {
		return nil, nil
	}
	parts := make([]shape, len(hulls))
	for i, h := range hulls {
		parts[i] = shape{cvx: h, center: h.mass.shift, rot: quat{W: 1}}
	}
	c, err := compoundOf(parts)
	if err != nil {
		return nil, nil
	}
	return nil, c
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
		sh := shape{id: k.id, tri: true, trigger: k.trigger, layer: k.layer, mask: k.mask, a: at(m.idx[t]), b: at(m.idx[t+1]), c: at(m.idx[t+2])}
		if _, l := normalize(cross(sub(sh.b, sh.a), sub(sh.c, sh.a))); l == 0 || !finite3(sh.a) || !finite3(sh.b) || !finite3(sh.c) {
			continue // degenerate
		}
		sh.bounds()
		dst = append(dst, sh)
	}
	return dst
}
