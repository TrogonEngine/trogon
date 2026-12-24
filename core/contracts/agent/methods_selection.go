package agent

import "uuid"

// Selections: what each agent points at in a world, which the editor
// shows to the human as a halo, and what the human has selected there.
// A selection is presence, not world state: it has no revision and no
// undo step, and it ends with its session.
const (
	// MethodSelectionGet reads the selections in a world.
	MethodSelectionGet = "selection.get"
	// MethodSelectionSet changes the calling session's selection.
	MethodSelectionSet = "selection.set"
	// MethodSelectionTransform moves, rotates and scales the selection.
	MethodSelectionTransform = "selection.transform"
)

// MaxSelection caps the entities of one session's selection in a world.
const MaxSelection = 1000

// The modes of selection.set.
const (
	SelectReplace = "replace" // the default; naming nothing clears the selection
	SelectAdd     = "add"
	SelectRemove  = "remove"
	SelectToggle  = "toggle"
)

// The pivots of selection.transform.
const (
	PivotCenter = "center" // the default: the middle of the selection's bounds
	PivotEach   = "each"   // every entity about its own origin
)

// selectionMethods are the methods this file adds; [Methods] lists them.
func selectionMethods() []MethodInfo {
	return []MethodInfo{
		MethodInfo{MethodSelectionGet, AccessRead, false, "Your selection in a world, the human's (what \"this\" means to them) and other agents', with names and world bounds."},
		MethodInfo{MethodSelectionSet, AccessRead, false, "Select entities by UUID, by a pixel (at) or by a rectangle (rect) of your viewport; the editor shows the human a halo around them. Changes no world."},
		MethodInfo{MethodSelectionTransform, AccessWrite, true, "Move, rotate and scale your selection (or the entities named) in world space as one undo step; send an idempotency_key, since a retry would move it twice."},
	}
}

// SelectionGetParams are selection.get's parameters.
type SelectionGetParams struct {
	World string `json:"world"`
}

// SelectionSetParams are selection.set's parameters. At most one of
// Entities, At and Rect picks the entities.
type SelectionSetParams struct {
	World string `json:"world"`
	// Mode is "replace" (the default), "add", "remove" or "toggle".
	Mode     string      `json:"mode,omitempty"`
	Entities []uuid.UUID `json:"entities,omitempty"`
	// At is a pixel {x, y} of the viewport: the entity drawn there.
	At *[2]int `json:"at,omitempty"`
	// Rect selects the entities whose centre falls inside it, hidden
	// behind others or not, as the editor's box select does.
	Rect *Rect `json:"rect,omitempty"`
	// Camera, Width and Height are the viewport At and Rect are pixels
	// of, as in viewport.capture: send the capture's own size. A Camera
	// becomes the session's camera.
	Camera *Camera `json:"camera,omitempty"`
	Width  int     `json:"width,omitempty"`
	Height int     `json:"height,omitempty"`
}

// SelectedEntity is one selected entity.
type SelectedEntity struct {
	Entity uuid.UUID `json:"entity"`
	Name   Text      `json:"name"`
	// Min and Max are its world-space bounds in metres; omitted for an
	// entity without a place in the world.
	Min *[3]float32 `json:"min,omitempty"`
	Max *[3]float32 `json:"max,omitempty"`
}

// AgentSelection is another session's selection.
type AgentSelection struct {
	Session  uint32      `json:"session"`
	AgentID  Text        `json:"agent_id"`
	Entities []uuid.UUID `json:"entities"`
}

// SelectionResult is the result of selection.get and selection.set.
type SelectionResult struct {
	Selection []SelectedEntity `json:"selection"` // the calling session's
	// Human is what the human has selected in the editor, the primary
	// entity first; omitted on a host without an editor.
	Human  []SelectedEntity `json:"human,omitempty"`
	Others []AgentSelection `json:"others,omitempty"`
	// Method says how At found its entity: "ids" (the pixel drawn) or
	// "bounds" (the nearest box under it, on a host that draws nothing).
	Method string `json:"method,omitempty"`
	Meta
}

// SelectionTransformParams are selection.transform's parameters: Scale,
// then Rotate, about the pivot, then Translate, all in world axes. An
// entity whose ancestor also moves is carried by it, not moved twice.
type SelectionTransformParams struct {
	World string `json:"world"`
	// Entities are moved instead of the selection, and become it.
	Entities  []uuid.UUID `json:"entities,omitempty"`
	Translate [3]float32  `json:"translate,omitzero"` // metres
	// Rotate is a unit quaternion (x, y, z, w).
	Rotate *[4]float32 `json:"rotate,omitempty"`
	// Scale multiplies the size, 2 being twice as large. Unequal factors
	// act on each entity's own axes and need the pivot "each".
	Scale *[3]float32 `json:"scale,omitempty"`
	// Pivot is "center" (the default) or "each"; PivotAt is a point in
	// the world instead.
	Pivot          string      `json:"pivot,omitempty"`
	PivotAt        *[3]float32 `json:"pivot_at,omitempty"`
	Label          string      `json:"label,omitempty"`
	DryRun         bool        `json:"dry_run,omitempty"`
	IdempotencyKey string      `json:"idempotency_key,omitempty"`
}

// SelectionTransformResult is the batch the transform applied and the
// selection after it.
type SelectionTransformResult struct {
	BatchResult
	Selection []SelectedEntity `json:"selection"`
}
