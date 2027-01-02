package assets

import (
	"context"
	"fmt"

	"github.com/trogonengine/trogon/foundation/core"
)

// CapAssets is provided by the asset plugin (plugins/assets). The provider
// stores a [Registry] resource and a [VRAM] resource.
const CapAssets core.Capability = "assets.registry"

// Handle refers to one loaded asset: a slot index and a generation packed
// into a uint64, with no pointer inside, so it can live in components and
// frame packets. The zero Handle refers to nothing.
//
// A handle stays valid across hot reload: the slot's contents are swapped
// in place and its revision goes up (§7). Once every scope holding it has
// released it, the slot's generation changes and the handle reads as
// unloaded, resolving to its kind's placeholder.
type Handle uint64

// MakeHandle packs a slot index and a generation. Registries use it.
func MakeHandle(slot, gen uint32) Handle { return Handle(uint64(gen)<<32 | uint64(slot)) }

// Slot returns the slot index.
func (h Handle) Slot() uint32 { return uint32(h) }

// Gen returns the generation.
func (h Handle) Gen() uint32 { return uint32(h >> 32) }

// State is where a handle's load stands.
type State uint8

// States.
const (
	StateUnloaded State = iota // no such handle, or released
	StatePending               // loading; reads give the placeholder
	StateReady                 // loaded
	StateFailed                // the load failed; reads give the placeholder
)

func (s State) String() string {
	switch s {
	case StateUnloaded:
		return "unloaded"
	case StatePending:
		return "pending"
	case StateReady:
		return "ready"
	case StateFailed:
		return "failed"
	}
	return fmt.Sprintf("State(%d)", uint8(s))
}

// Status describes a handle.
type Status struct {
	State State
	GUID  GUID
	Kind  Kind
	// Revision counts the contents the slot has had: 1 after the first
	// load, plus one per hot reload. Caches keyed by (handle, revision)
	// rebuild when it changes.
	Revision uint32
	// Err is the error of a failed load, or of the last failed reload while
	// the last good contents stay in place.
	Err error
}

// ScopeID names an asset scope. Assets are owned by scopes (a sub-scene,
// the game, the editor), not by components; releasing a scope releases
// what only it holds and cancels the loads nobody else wants (§7). The
// zero ScopeID is not a scope.
type ScopeID uint32

// EventType is the type of an [Event].
type EventType uint8

// Event types.
const (
	EventLoaded       EventType = iota + 1 // first contents arrived
	EventReloaded                          // contents swapped by hot reload
	EventFailed                            // the first load failed
	EventReloadFailed                      // a reload failed; the last good contents stay
	EventUnloaded                          // released by every scope
)

func (t EventType) String() string {
	switch t {
	case EventLoaded:
		return "loaded"
	case EventReloaded:
		return "reloaded"
	case EventFailed:
		return "failed"
	case EventReloadFailed:
		return "reload-failed"
	case EventUnloaded:
		return "unloaded"
	}
	return fmt.Sprintf("EventType(%d)", uint8(t))
}

// Event reports a change to a slot. Events are delivered on the goroutine
// that runs the frame, at the asset plugin's PreUpdate system, never from a
// loader goroutine. The renderer uses Reloaded to rebuild pipelines and GPU
// buffers, and Unloaded to free them.
type Event struct {
	Type     EventType
	Handle   Handle
	GUID     GUID
	Kind     Kind
	Revision uint32
	Err      error
}

// Registry is the runtime asset registry: one per App, shared by every
// world (asset caches are App-scoped, §7).
//
// Loads stream in the background: [Registry.Request] returns a handle at
// once, a bounded set of loader tasks read and decode, and the results are
// swapped into their slots at the start of the frame. Two requests for the
// same GUID share one load (§5.8). Reads of a handle that is not ready
// return its kind's placeholder, never nil.
//
// Request, Release, NewScope, ReleaseScope, Status, Wait and Pending are
// safe from any goroutine. The typed getters return assets that never
// change once published (a reload publishes a new value), so a caller may
// hold one for the rest of a frame. The getters do not allocate.
type Registry interface {
	// NewScope creates a scope. The name is for diagnostics.
	NewScope(name string) (ScopeID, error)
	// ReleaseScope releases every asset the scope holds. Loads that no
	// other scope holds are cancelled.
	ReleaseScope(s ScopeID) error
	// Request makes scope s hold the asset g and starts loading it if it is
	// not loaded or loading. kind is the kind the caller expects, or
	// KindInvalid for any; a different kind fails the load with [ErrKind].
	// Dependencies (a material's textures, a model's meshes and materials)
	// are requested into the same scope when the asset arrives.
	Request(s ScopeID, g GUID, kind Kind) (Handle, error)
	// Release drops scope s's hold on h.
	Release(s ScopeID, h Handle) error
	// Wait blocks until h is ready or failed, or ctx ends, and returns the
	// load's error or ctx's. Never call it from the frame loop: loads
	// complete there.
	Wait(ctx context.Context, h Handle) error
	// Status describes h.
	Status(h Handle) Status
	// Lookup returns the handle of a GUID that some scope holds.
	Lookup(g GUID) (Handle, bool)
	// Pending returns the number of slots still loading, the asset part of
	// render.settled.
	Pending() int

	// Get returns h's asset, or its kind's placeholder and false.
	Get(h Handle) (Asset, bool)
	// Typed getters: the asset, or the kind's placeholder and false. A
	// handle of another kind also gives the placeholder.
	Mesh(h Handle) (*Mesh, bool)
	Texture(h Handle) (*Texture, bool)
	Material(h Handle) (*Material, bool)
	Shader(h Handle) (*Shader, bool)
	Model(h Handle) (*Model, bool)

	// Subscribe calls fn with every event, on the frame's goroutine, until
	// the returned function is called.
	Subscribe(fn func(Event)) (cancel func())
}

// VRAMCategory tags a GPU allocation by what it holds (§6: every GPU
// allocation is tagged by asset type).
type VRAMCategory uint8

// VRAM categories.
const (
	VRAMTexture      VRAMCategory = iota // asset textures
	VRAMMesh                             // vertex and index buffers of meshes
	VRAMBuffer                           // uniform, storage and instance buffers
	VRAMRenderTarget                     // colour, depth and shadow targets
	VRAMOther
	NumVRAMCategories
)

func (c VRAMCategory) String() string {
	switch c {
	case VRAMTexture:
		return "texture"
	case VRAMMesh:
		return "mesh"
	case VRAMBuffer:
		return "buffer"
	case VRAMRenderTarget:
		return "render-target"
	case VRAMOther:
		return "other"
	}
	return fmt.Sprintf("VRAMCategory(%d)", uint8(c))
}

// VRAMStats is the VRAM accounting for perf.stats. Sizes are bytes.
type VRAMStats struct {
	Budget        int64 `json:"budget_bytes"` // 0: no budget
	Used          int64 `json:"used_bytes"`
	Peak          int64 `json:"peak_bytes"`
	Textures      int64 `json:"texture_bytes"`
	Meshes        int64 `json:"mesh_bytes"`
	Buffers       int64 `json:"buffer_bytes"`
	RenderTargets int64 `json:"render_target_bytes"`
	Other         int64 `json:"other_bytes"`
	Allocations   int64 `json:"allocations"` // live allocations
	// OverBudget counts allocations that took Used past Budget.
	OverBudget uint64 `json:"over_budget"`
	// MipsDropped counts mip levels streaming left out to stay in budget.
	MipsDropped uint64 `json:"mips_dropped"`
}

// VRAM is the GPU memory account. The renderer reports every allocation
// and free into it with a category; the asset loader reads the headroom to
// decide how many top mips of a texture to leave out before the budget is
// exceeded (§6). Methods are safe from any goroutine and do not allocate.
type VRAM interface {
	// Alloc records an allocation of n bytes.
	Alloc(c VRAMCategory, n int64)
	// Free records that n bytes of category c were freed.
	Free(c VRAMCategory, n int64)
	// SetBudget sets the budget in bytes; 0 means none.
	SetBudget(n int64)
	// Headroom returns the bytes left under the budget (negative when over
	// it), or the largest int64 when there is no budget.
	Headroom() int64
	// Stats returns the current account.
	Stats() VRAMStats
}
