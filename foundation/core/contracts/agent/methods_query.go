package agent

import "uuid"

// Entity queries (blueprint §10 "Query", M5.1).
const (
	// MethodEntityGet reads one entity's fields.
	MethodEntityGet = "entity.get"
	// MethodEntityFind finds entities by name, component and bounds.
	MethodEntityFind = "entity.find"
	MethodNavigation = "world.navigation"
)

// queryMethods are the methods this file adds; [Methods] lists them.
func queryMethods() []MethodInfo {
	return []MethodInfo{
		{MethodNavigation, AccessRead, false, "Probe static primitives between two XYZ points in metres."},
		{MethodEntityGet, AccessRead, false, "Read components by entity UUID, optionally masked."},
		{MethodEntityFind, AccessRead, false, "Filter by case-insensitive substring, components and world bounds. Paged by UUID."},
	}
}

type NavigationParams struct {
	World  string    `json:"world"`
	Start  []float64 `json:"start"`
	Goal   []float64 `json:"goal"`
	Radius float64   `json:"radius,omitempty"`
	Height float64   `json:"height,omitempty"`
	Ignore uuid.UUID `json:"ignore,omitempty"`
}
type NavigationResult struct {
	Status   string       `json:"status"`
	Metres   float64      `json:"metres"`
	Polygons int          `json:"polygons"`
	Path     [][3]float64 `json:"path"`
}

// EntityGetParams are entity.get's parameters.
type EntityGetParams struct {
	World  string    `json:"world"`
	Entity uuid.UUID `json:"entity"`
	// Components is a field mask, as in world.tree: only these
	// components' fields are returned. Empty returns every component's.
	Components []string `json:"components,omitempty"`
}

// EntityGetResult is entity.get's result.
type EntityGetResult struct {
	Entity Entity `json:"entity"`
	Meta
}

// Bounds is a world-space box in metres, its faces included.
type Bounds struct {
	Min [3]float32 `json:"min"`
	Max [3]float32 `json:"max"`
}

// EntityFindParams are entity.find's parameters. An entity matches when
// it passes every filter given; at least one of Name, With and Bounds is
// needed (world.tree lists everything).
type EntityFindParams struct {
	World string `json:"world"`
	// Name matches entities whose name contains it, ignoring case: at
	// most 128 bytes.
	Name string `json:"name,omitempty"`
	// With matches entities that have all of these components, by stable
	// name.
	With []string `json:"with,omitempty"`
	// Bounds matches entities whose world-space box, the one
	// viewport.describe projects, touches it. An entity without a place in
	// the world never matches.
	Bounds *Bounds `json:"bounds,omitempty"`
	// Components is a field mask, as in world.tree. Empty returns
	// component names without values.
	Components []string `json:"components,omitempty"`
	// Cursor continues a previous page, with the same filters. Like
	// world.tree's it is bound to the world's revision: after a change it
	// gets conflict. Ticks of a running play world are not revisions, so
	// there each page matches the state of its own tick.
	Cursor string `json:"cursor,omitempty"`
	// Limit is the most entities in the page; 0 means the server's page
	// size (Limits.MaxTreePage).
	Limit int `json:"limit,omitempty"`
}

// EntityFindResult is entity.find's result, in UUID order.
type EntityFindResult struct {
	Entities   []Entity `json:"entities"`
	NextCursor string   `json:"next_cursor,omitempty"`
	// Truncated is set when the page stopped at the limit or the byte cap
	// with matches left; continue with NextCursor.
	Truncated bool `json:"truncated,omitempty"`
	Meta
}
