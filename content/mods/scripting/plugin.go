package scripting

import (
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// UpdateSystem is the fixed update system that moves bound entities.
// Other transform writers can use this name to order their systems.
const UpdateSystem = "mods.scripting.update"

// Plugin drives entity scripts attached to play worlds. The ordinary mod
// manager's event handlers are independent of this optional plugin.
type Plugin struct{ core.BasePlugin }

func NewPlugin() *Plugin                    { return &Plugin{} }
func (*Plugin) ID() string                  { return "mods.scripting" }
func (*Plugin) Requires() []core.Capability { return []core.Capability{world.Capability} }

func (p *Plugin) Build(app *core.App) error {
	if err := app.AddWorldHooks(core.WorldHooks{Owner: p.ID(), Create: createBindings, Destroy: destroyBindings}); err != nil {
		return err
	}
	systems, ok := app.Resource[world.Systems]()
	if !ok {
		return errors.New("scripting requires world systems")
	}
	return systems.AddSystem(core.FixedUpdate, world.System{
		Decl: core.System{
			Name: UpdateSystem, Before: []string{"world.propagate"},
			Writes:    core.Types(core.T[world.Transform]()),
			WritesRes: core.Types(core.T[*Bindings]()),
		},
		Run: stepBindings,
	})
}

// Bindings belongs to one play world. Attach, reload and detach between ticks.
// Never retain the resource after its world is destroyed.
type Bindings struct {
	store world.Store
	items []binding // stable ID order, independent of attach order
	// BeginProfile optionally starts a synchronous observation of one update.
	// The returned function ends the observation. Neither may mutate the world.
	BeginProfile func(uuid.UUID) func()
}

type binding struct {
	id         uuid.UUID
	handle     world.Entity
	instance   *Entity
	fault      error
	justPaused bool
}

func createBindings(w *core.World) error {
	if w.Mode() != core.WorldPlay {
		return nil
	}
	set, err := NewManualBindings(w)
	if err != nil {
		return err
	}
	w.SetCheckpointResource(set, set.capture)
	return nil
}

// NewManualBindings lets a host with its own tick loop run scripts in a
// play world. Call Step once per tick and Close before destroying the world.
// Games using NewPlugin already have a scheduled set in the world resources.
func NewManualBindings(w *core.World) (*Bindings, error) {
	if w.Mode() != core.WorldPlay || !w.Alive() {
		return nil, errors.New("scripts need a live play world")
	}
	store, ok := world.StoreOf(w)
	if !ok {
		return nil, errors.New("scripting requires a world store")
	}
	set := &Bindings{store: store}
	if err := w.AddStateHashSource("mods.scripting", set.hash); err != nil {
		return nil, err
	}
	return set, nil
}

func destroyBindings(w *core.World) error {
	set, ok := w.Resource[*Bindings]()
	if !ok {
		return nil
	}
	err := set.Close()
	w.RemoveResource[*Bindings]()
	return err
}

// Close releases all remaining instances, even when a destroy handler fails.
func (b *Bindings) Close() error {
	var err error
	for i := range b.items {
		err = errors.Join(err, b.release(&b.items[i]))
	}
	b.items = nil
	b.store = nil
	return err
}

func (b *Bindings) find(id uuid.UUID) (int, bool) {
	return slices.BinarySearchFunc(b.items, id, func(item binding, id uuid.UUID) int { return item.id.Compare(id) })
}

func (b *Bindings) position(h world.Entity) *[3]float32 {
	if b.store == nil || !b.store.Alive(h) {
		return nil
	}
	tr, ok := b.store.Get(h, world.TransformComponentID).(*world.Transform)
	if !ok {
		return nil
	}
	return (*[3]float32)(&tr.Position)
}

// Lifecycle handlers use Store.Get between ticks. Unlike the fixed system's
// write view, this does not mark changes for incremental readers.
func (b *Bindings) touchPosition(before, after [3]float32) {
	if before == after {
		return
	}
	if poses, ok := b.store.(world.TransformChanges); ok {
		poses.TouchTransform()
	} else {
		b.store.Touch()
	}
}

// Attach initializes one script on a live entity with a transform.
func (b *Bindings) Attach(id uuid.UUID, script *EntityScript) error {
	if b.store == nil {
		return errors.New("world is closed")
	}
	h, ok := b.store.Lookup(id)
	if !ok {
		return fmt.Errorf("missing entity %s", id)
	}
	i, found := b.find(id)
	if found {
		if b.items[i].handle == h {
			return fmt.Errorf("%s already has a script", id)
		}
		// The stable ID was reused before the next update. The old runtime
		// handle must never write a destroy result onto its replacement.
		b.items = slices.Delete(b.items, i, i+1)
	}
	pos := b.position(h)
	if pos == nil {
		return fmt.Errorf("%s has no transform", id)
	}
	before := *pos
	entity, err := script.Attach(pos)
	if err != nil {
		return err
	}
	b.touchPosition(before, *pos)
	b.items = slices.Insert(b.items, i, binding{id: id, handle: h, instance: entity})
	return nil
}

// Reload swaps a program and clears a previous update fault only on success.
func (b *Bindings) Reload(id uuid.UUID, script *EntityScript) error {
	i, ok := b.find(id)
	if !ok {
		return fmt.Errorf("no script for %s", id)
	}
	item := &b.items[i]
	pos := b.position(item.handle)
	if pos == nil {
		return fmt.Errorf("missing transform for %s", id)
	}
	before := *pos
	if err := item.instance.Reload(script, pos); err != nil {
		return err
	}
	b.touchPosition(before, *pos)
	item.fault, item.justPaused = nil, false
	return nil
}

// Fault returns the failure that paused this entity, or nil.
func (b *Bindings) Fault(id uuid.UUID) error {
	if i, ok := b.find(id); ok {
		return b.items[i].fault
	}
	return nil
}

// NewFaults visits instances paused by the most recent step in stable ID
// order. Reloading or detaching an instance clears its fault immediately.
func (b *Bindings) NewFaults(yield func(uuid.UUID, error) bool) {
	for _, item := range b.items {
		if item.justPaused && !yield(item.id, item.fault) {
			return
		}
	}
}

func (b *Bindings) release(item *binding) error {
	if pos := b.position(item.handle); pos != nil {
		before := *pos
		if err := item.instance.Detach(pos); err != nil {
			return err
		}
		b.touchPosition(before, *pos)
	}
	return nil
}

// Detach calls destroy while the transform is still present.
func (b *Bindings) Detach(id uuid.UUID) error {
	i, ok := b.find(id)
	if !ok {
		return nil
	}
	err := b.release(&b.items[i])
	b.items = slices.Delete(b.items, i, i+1)
	return err
}

func stepBindings(ctx *core.SystemCtx, w *core.World, store world.Store) {
	b := w.MustResource[*Bindings]()
	if len(b.items) == 0 {
		return
	}
	dt := time.Second / time.Duration(ctx.Time().TickRate)
	transforms := world.Write[world.Transform](ctx, store)
	b.step(dt, transforms.Get, false)
}

// Step advances manually scheduled bindings. A failed handler pauses only
// that instance. The return value reports the first new failure this tick.
func (b *Bindings) Step(dt time.Duration) error {
	if b.store == nil {
		return errors.New("world is closed")
	}
	if dt < 0 {
		return errors.New("negative tick duration")
	}
	return b.step(dt, func(h world.Entity) *world.Transform {
		tr, _ := b.store.Get(h, world.TransformComponentID).(*world.Transform)
		return tr
	}, true)
}

func (b *Bindings) step(dt time.Duration, get func(world.Entity) *world.Transform, manual bool) error {
	var first error
	kept := b.items[:0]
	for _, item := range b.items {
		tr := get(item.handle)
		if tr == nil {
			continue
		}
		item.justPaused = false
		if item.fault == nil {
			before := tr.Position
			var end func()
			if b.BeginProfile != nil {
				end = b.BeginProfile(item.id)
			}
			item.fault = item.instance.Update((*[3]float32)(&tr.Position), dt)
			if end != nil {
				end()
			}
			if manual {
				b.touchPosition(before, tr.Position)
			}
			item.justPaused = item.fault != nil
			if item.justPaused && first == nil {
				first = fmt.Errorf("script on %s: %w", item.id, item.fault)
			}
		}
		kept = append(kept, item)
	}
	clear(b.items[len(kept):])
	b.items = kept
	return first
}

func (b *Bindings) hash(h *core.StateHasher) {
	h.Uint64(uint64(len(b.items)))
	for _, item := range b.items {
		h.UUID(item.id)
		h.Bool(item.fault != nil)
		item.instance.HashState(h)
	}
}
