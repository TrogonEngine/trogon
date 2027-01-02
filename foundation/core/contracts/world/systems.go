package world

import "github.com/trogonengine/trogon/foundation/core"

// System is a system that runs once per world (blueprint §7: systems are
// per world). Register it with [Systems.AddSystem]; the world plugin turns
// it into one core system that calls Run for each live world it applies
// to, in world creation order, with that world's store.
//
// Which worlds it runs on:
//
//   - a play world: always;
//   - an edit world: only a Derived system outside FixedUpdate. Gameplay
//     never runs on an edit world; derived data (transform propagation,
//     bounds, previews) does.
//
// The events it emits and reads are those of the world it runs on
// ([core.World.Events]).
//
// The declarations (Reads, Writes, After, Before, ...) are those of a
// core.System, and the scheduler checks them the same way: conflicts at
// startup, undeclared access through [Read] and [Write] views at run time.
type System struct {
	// Decl holds the name and declarations. Its Run field is ignored.
	Decl core.System
	// Derived marks a system that only recomputes derived data.
	Derived bool
	// Run is the body, called once per applicable world.
	Run func(ctx *core.SystemCtx, w *core.World, s Store)
}

// Systems registers per-world systems. The world plugin serves it as the
// App resource world.Systems; plugins call it from Build.
type Systems interface {
	AddSystem(stage core.Stage, s System) error
}

// RunsOn reports whether a system with the given Derived flag runs on a
// world of mode m in the given stage.
func RunsOn(derived bool, stage core.Stage, m core.WorldMode) bool {
	switch m {
	case core.WorldPlay:
		return true
	case core.WorldEdit:
		return derived && stage != core.FixedUpdate
	}
	return false
}

// StoreOf returns the store of a world: the world resource the world
// plugin sets when the world is created.
func StoreOf(w *core.World) (Store, bool) { return w.Resource[Store]() }

// BufferOf returns the deferred command buffer of a world.
func BufferOf(w *core.World) (*CommandBuffer, bool) { return w.Resource[*CommandBuffer]() }

// Commands returns the deferred command buffer of w for a running system.
// With a non-nil ctx it asserts that the system declared
// *world.CommandBuffer in WritesRes. The world plugin's world.flush system
// writes it too, so the scheduler requires every system that queues
// commands to be ordered before world.flush.
func Commands(ctx *core.SystemCtx, w *core.World) *CommandBuffer {
	if ctx != nil {
		ctx.CheckWrite(core.AccessKey{Kind: core.AccessResource, Type: core.T[*CommandBuffer]()})
	}
	b, _ := BufferOf(w)
	return b
}
