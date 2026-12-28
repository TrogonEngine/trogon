// Package world is the world plugin: entity storage on Ark behind
// contracts/world (blueprint §7). It provides the "world.store"
// capability.
//
// In Build it serves the App resources *world.Types (component types; it
// registers the engine's own) and world.Systems (per-world systems), and
// registers a world factory. Each world it creates gets, as world
// resources, its world.Store (a *Store on its own Ark world) and its
// *world.CommandBuffer; the store becomes the target of the world's
// command bus and a source of its state hash ("world.entities").
//
// Engine systems:
//
//   - world.propagate (FixedUpdate, derived): transform propagation on
//     play worlds, each tick.
//   - world.flush (FixedUpdate): applies each play world's command buffer
//     with the merge rules of blueprint §15.2. It writes the resource
//     *world.CommandBuffer, so a system that queues commands declares that
//     write and must be ordered before it; the scheduler refuses to start
//     otherwise. It changes the world's structure, so it runs alone when
//     systems run in parallel.
//   - world.propagate_edit (PostUpdate, derived): transform propagation on
//     edit worlds, which do not tick.
//
// Baked scenes (sceneasset.go): [Plugin.SceneImporter] is the importer the
// bake library runs for .scene and .prefab files, and [BindScene] makes a
// world show a baked scene and follow its hot reloads. With the asset
// registry present, Init subscribes to its events for that.
//
// Ark types never leave this package.
package world

import (
	"fmt"
	"slices"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/world"
)

// ID is the plugin's ID.
const ID = "world"

// Plugin is the world plugin. Its state lives in the App's resources and
// each world's resources, never on the Plugin value, apart from the scene
// importer, which the composition root hands to the bake library before
// the App starts.
type Plugin struct {
	core.BasePlugin
	scenes     *SceneImporter
	simulation bool
}

// New returns the world plugin.
func New() *Plugin { return &Plugin{scenes: &SceneImporter{}} }

// NewSimulation builds a play-only plugin without the authoring order
// column. Preserve the original play registry (including names and editor
// info) so editing child order does not change the replay schema.
func NewSimulation() *Plugin {
	p := New()
	p.simulation = true
	return p
}

// SceneImporter returns the plugin's importer for scene and prefab files,
// to add to the bake library's importers (bake.Adapt). It imports with the
// App's component types from the plugin's Init on; before that its
// imports fail.
func (p *Plugin) SceneImporter() *SceneImporter {
	if p.scenes == nil {
		p.scenes = &SceneImporter{}
	}
	return p.scenes
}

// ID implements core.Plugin.
func (*Plugin) ID() string { return ID }

// Provides implements core.Plugin.
func (*Plugin) Provides() []core.Capability { return []core.Capability{world.Capability} }

// Build implements core.Plugin.
func (p *Plugin) Build(app *core.App) error {
	types := world.NewTypes()
	app.SetResource[*world.Types](types)
	reg := &registry{app: app}
	app.SetResource[world.Systems](reg)
	app.SetResource[*registry](reg)
	components := world.EngineTypes()
	if p.simulation {
		components = slices.DeleteFunc(components, func(ct world.ComponentType) bool {
			return ct.ID() == world.SiblingOrderComponentID && !ct.Stored(core.BakedPersist|core.SnapshotPersist|core.SavePersist)
		})
	}
	if err := world.Register(app, components...); err != nil {
		return err
	}
	if err := app.AddWorldHooks(core.WorldHooks{Owner: ID, Create: reg.create, Destroy: reg.destroy}); err != nil {
		return err
	}
	propagate := core.System{
		Reads:  core.Types(core.T[world.Transform](), core.T[world.Parent]()),
		Writes: core.Types(core.T[world.GlobalTransform]()),
	}
	sys := propagate
	sys.Name = "world.propagate"
	if err := reg.AddSystem(core.FixedUpdate, world.System{Decl: sys, Derived: true, Run: runPropagate}); err != nil {
		return err
	}
	sys = propagate
	sys.Name = "world.propagate_edit"
	if err := reg.AddSystem(core.PostUpdate, world.System{Decl: sys, Derived: true, Run: runPropagateEdit}); err != nil {
		return err
	}
	return reg.AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{
			Name:      "world.flush",
			After:     []string{"world.propagate"},
			WritesRes: core.Types(core.T[*world.CommandBuffer]()),
			// It spawns, destroys, adds and removes: no other system may
			// read the store while it does.
			Alone: true,
		},
		Run: runFlush,
	})
}

// Init gives the scene importer the App's component types, every plugin
// having registered its own in Build, and subscribes to the asset
// registry's events, if there is a registry, to rebuild worlds bound to a
// scene ([BindScene]) when it reloads.
func (p *Plugin) Init(app *core.App) error {
	p.SceneImporter().types.Store(app.MustResource[*world.Types]())
	if reg, ok := app.Resource[assets.Registry](); ok {
		r := app.MustResource[*registry]()
		r.cancel = reg.Subscribe(r.onAssetEvent)
	}
	return nil
}

// Shutdown ends the subscription.
func (p *Plugin) Shutdown(app *core.App) error {
	if r, ok := app.Resource[*registry](); ok && r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	return nil
}

func runPropagate(_ *core.SystemCtx, _ *core.World, s world.Store) { s.Propagate() }

func runPropagateEdit(_ *core.SystemCtx, w *core.World, s world.Store) {
	if w.Mode() != core.WorldEdit {
		return
	}
	if st, ok := s.(*Store); ok {
		st.propagateEdit()
		return
	}
	s.Propagate()
}

func runFlush(_ *core.SystemCtx, w *core.World, s world.Store) {
	if b, ok := world.BufferOf(w); ok && b.Len() > 0 {
		b.Flush(s, w.Seed())
	}
}

// registry is the App-scoped list of live worlds with their stores, and
// the per-world system registry. It holds no world data itself: each
// world's store and buffer are that world's resources.
type registry struct {
	app    *core.App
	worlds []live // creation order
	cancel func() // ends the asset event subscription
	posted bool   // rebuildScenes is queued for the next safe point
}

type live struct {
	w     *core.World
	s     *Store
	scene *sceneBinding // nil unless bound to a scene asset (BindScene)
}

// create is the world factory.
func (r *registry) create(w *core.World) error {
	types := r.app.MustResource[*world.Types]()
	s := NewStore(types)
	buf := &world.CommandBuffer{}
	w.SetCheckpointCapture[world.Store](s, func(reuse core.Capture) (core.Capture, error) {
		if buf.Len() != 0 {
			return nil, fmt.Errorf("commands must be flushed before capture")
		}
		c, _ := reuse.(*storeCapture)
		if c == nil {
			c = &storeCapture{s: s, buf: buf}
		}
		c.data = world.AppendWorld(c.data[:0], s, core.SnapshotPersist)
		// Entity revisions participate in queued command preconditions.
		// Keep them in the live checkpoint, separate from the save format.
		c.revisions = c.revisions[:0]
		for i := range s.Len() {
			if rev := s.Revision(s.At(i)); rev != 0 {
				c.revisions = append(c.revisions, savedRevision{i, rev})
			}
		}
		c.globals = s.appendGlobals(c.globals[:0])
		return c, nil
	})
	// Empty at the checkpoint boundary, cleared by the store restore.
	w.SetDerivedResource[*world.CommandBuffer](buf)
	w.Commands().SetTarget(s)
	if err := w.AddStateHashSource("world.entities", func(h *core.StateHasher) { world.HashStore(s, h) }); err != nil {
		return err
	}
	r.worlds = append(r.worlds, live{w: w, s: s})
	return nil
}

// storeCapture is a world's entities at a checkpoint. A later checkpoint
// can take them again into the same buffer.
type storeCapture struct {
	s         *Store
	buf       *world.CommandBuffer
	data      []byte
	revisions []savedRevision
	globals   []savedGlobal
}

// Both capture and restore enumerate entities in stable ID order.
type savedRevision struct {
	index int
	rev   uint64
}

func (c *storeCapture) Restore() error {
	c.buf.Reset()
	for c.s.Len() > 0 {
		if err := c.s.Destroy(c.s.At(c.s.Len() - 1)); err != nil {
			return err
		}
	}
	if err := world.LoadWorld(c.s, c.data, core.SnapshotPersist); err != nil {
		return err
	}
	for _, r := range c.revisions {
		if err := c.s.SetRevision(c.s.At(r.index), r.rev); err != nil {
			return err
		}
	}
	return c.s.restoreGlobals(c.globals)
}

// destroy tears the world's storage down.
func (r *registry) destroy(w *core.World) error {
	var err error
	for i := range r.worlds {
		if r.worlds[i].w == w {
			err = r.unbind(&r.worlds[i])
		}
	}
	r.worlds = slices.DeleteFunc(r.worlds, func(l live) bool { return l.w == w })
	w.RemoveResource[world.Store]()
	w.RemoveResource[*world.CommandBuffer]()
	w.Commands().SetTarget(nil)
	return err
}

// AddSystem implements world.Systems: it registers one core system that
// runs s on every live world s applies to, in creation order.
func (r *registry) AddSystem(stage core.Stage, s world.System) error {
	if s.Run == nil {
		return fmt.Errorf("world: system %q has no Run", s.Decl.Name)
	}
	decl := s.Decl
	run, derived := s.Run, s.Derived
	decl.Run = func(ctx *core.SystemCtx) {
		for i := range r.worlds {
			l := &r.worlds[i]
			if world.RunsOn(derived, stage, l.w.Mode()) && (stage != core.FixedUpdate || l.w.Ticking()) {
				ctx.SetWorld(l.w)
				run(ctx, l.w, l.s)
			}
		}
		ctx.SetWorld(nil)
	}
	return r.app.AddSystem(stage, decl)
}

// StoreOf returns the Ark store of a world created while the plugin runs.
func StoreOf(w *core.World) (*Store, bool) {
	s, ok := world.StoreOf(w)
	if !ok {
		return nil, false
	}
	st, ok := s.(*Store)
	return st, ok
}
