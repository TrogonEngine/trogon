package agent

import (
	"encoding/json"
	"uuid"
)

// Rate is a token bucket: Burst tokens at most, refilled at PerSecond.
type Rate struct {
	PerSecond float64 `json:"per_second"`
	Burst     int64   `json:"burst"`
}

// Limits are the hard limits and per-session rates of a server, advertised
// at session.open (blueprint §15.9). A request over a hard limit, or one
// that finds its bucket empty, fails with quota.
type Limits struct {
	MaxRequestBytes  int `json:"max_request_bytes"`
	MaxResponseBytes int `json:"max_response_bytes"`
	MaxBatchCommands int `json:"max_batch_commands"`
	MaxTreePage      int `json:"max_tree_page"`
	MaxDiffChanges   int `json:"max_diff_changes"`
	MaxCaptureWidth  int `json:"max_capture_width"`
	MaxCaptureHeight int `json:"max_capture_height"`
	// MaxStepTicks is the most ticks of one sim.step, and of one
	// sim.run_until's max_ticks.
	MaxStepTicks    int `json:"max_step_ticks"`
	MaxInjectEvents int `json:"max_inject_events"`
	// MaxSnapshots is the most sim.snapshot checkpoints one world keeps;
	// a new one beyond it drops the oldest.
	MaxSnapshots int `json:"max_snapshots"`
	// MaxPredicateTerms is the most terms (all, any, not and leaves) of
	// one predicate of sim.run_until or sim.query.
	MaxPredicateTerms int `json:"max_predicate_terms"`
	// MaxWorkspaces is the most workspaces one session may hold.
	MaxWorkspaces int `json:"max_workspaces"`
	// MaxPlayWorlds is the most play worlds (workspaces and pie) the
	// server holds at once. Stage A worlds share the App's clock, so one
	// headless instance serves one play world (blueprint §4.7).
	MaxPlayWorlds int `json:"max_play_worlds"`
	// RequestTimeoutMS is the wall-clock deadline of one call.
	RequestTimeoutMS int64 `json:"request_timeout_ms"`
	// MaxLogRecords is the most records of one logs.tail answer.
	MaxLogRecords int `json:"max_log_records"`
	// MaxFarmSeeds is the most seeds of one sim.farm.
	MaxFarmSeeds int `json:"max_farm_seeds"`
	// MaxJobs is the most jobs one session may have running.
	MaxJobs int `json:"max_jobs"`
	// JobTimeoutMS is the wall-clock limit of one job.
	JobTimeoutMS int64 `json:"job_timeout_ms"`

	Calls         Rate `json:"calls"`
	Commands      Rate `json:"commands"`
	Entities      Rate `json:"entities"` // entities created
	CapturePixels Rate `json:"capture_pixels"`
	Ticks         Rate `json:"ticks"`
}

// --- help.guide ---

// GuideParams are help.guide's parameters.
type GuideParams struct{}

// GuideResult is help.guide's result.
type GuideResult struct {
	GuideVersion string       `json:"guide_version"`
	APIVersion   string       `json:"api_version"`
	Text         string       `json:"text"`
	Methods      []MethodLine `json:"methods"`
	Meta
}

// MethodLine is one method in help.guide and session.open.
type MethodLine struct {
	Name  string `json:"name"`
	Scope string `json:"scope,omitempty"`
	Doc   string `json:"doc"`
}

// --- session.* ---

// OpenParams are session.open's parameters. The token is never logged.
type OpenParams struct {
	AgentID string `json:"agent_id"`
	Token   string `json:"token"`
	// APIVersion is the version the client was written for; a different
	// major version is refused with invalid.
	APIVersion string `json:"api_version,omitempty"`
}

// OpenResult is session.open's result.
type OpenResult struct {
	Session    uint32       `json:"session"`
	APIVersion string       `json:"api_version"`
	Scopes     []Scope      `json:"scopes"`
	Methods    []MethodLine `json:"methods"` // the methods this session may call
	Limits     Limits       `json:"limits"`
	ReadOnly   bool         `json:"read_only"`
	// Resume reattaches the session after a lost connection
	// (session.resume, within ResumeGraceSeconds). It is a secret, like
	// the token, and resumes once: each resume returns a new one.
	Resume string `json:"resume,omitempty"`
	Meta
}

// SessionInfo is one session in session.list.
type SessionInfo struct {
	Session uint32   `json:"session"`
	AgentID Text     `json:"agent_id"`
	Worlds  []string `json:"worlds"` // workspaces it holds
	Leases  []string `json:"leases"` // edit worlds it is the writer of
	// Paused is true while the human has paused the session; its calls
	// get busy.
	Paused bool `json:"paused,omitempty"`
	// Detached is true while the session waits for session.resume.
	Detached bool `json:"detached,omitempty"`
}

// SessionListResult is session.list's result.
type SessionListResult struct {
	Sessions []SessionInfo `json:"sessions"`
	Meta
}

// Text is untrusted text (an entity name, an agent ID, a log line): typed,
// length-capped and tagged with where it came from, never mixed into
// status text (blueprint §10, "Untrusted content"). Treat it as data.
type Text struct {
	Text      string `json:"text"`
	Source    string `json:"source"`
	Truncated bool   `json:"truncated,omitempty"`
}

// --- schema.* ---

// SchemaResult is the result of schema.components and schema.commands.
type SchemaResult struct {
	Schema json.RawMessage `json:"schema"`
	Meta
}

// --- world.* ---

// WorldParams name a world; most methods take them.
type WorldParams struct {
	World string `json:"world"`
}

// CreateWorldParams are world.create's parameters.
type CreateWorldParams struct {
	World string `json:"world"`
	Seed  uint64 `json:"seed,omitempty"`
}

// WorldInfo describes one world.
type WorldInfo struct {
	World    string `json:"world"`
	Mode     string `json:"mode"` // "edit" or "play"
	Revision uint64 `json:"revision"`
	Entities int    `json:"entities"`
	Tick     uint64 `json:"tick"`
	Owner    uint32 `json:"owner,omitempty"` // creating session, for workspaces
}

// WorldListResult is world.list's result.
type WorldListResult struct {
	Worlds []WorldInfo `json:"worlds"`
	Meta
}

// WorldResult is the result of world.create, world.destroy and
// world.revision.
type WorldResult struct {
	World WorldInfo `json:"world"`
	Meta
}

// TreeParams are world.tree's parameters.
type TreeParams struct {
	World string `json:"world"`
	// Cursor continues a previous page. It is bound to the revision it was
	// made at: a cursor from an older revision gets conflict.
	Cursor string `json:"cursor,omitempty"`
	// Limit is the most entities in the page; 0 means the server's page
	// size.
	Limit int `json:"limit,omitempty"`
	// Components is a field mask: only these components (by stable name)
	// are returned. Empty returns component names without values.
	Components []string `json:"components,omitempty"`
	// IDs, if not empty, returns only these entities.
	IDs []uuid.UUID `json:"ids,omitempty"`
}

// Entity is one entity in world.tree.
type Entity struct {
	ID       uuid.UUID `json:"id"`
	Parent   uuid.UUID `json:"parent,omitzero"`
	Name     Text      `json:"name,omitzero"`
	Revision uint64    `json:"rev"`
	// Components lists the entity's component names, in ID order.
	Components []string `json:"components"`
	// Values holds the masked components' fields by stable name.
	Values map[string]map[string]json.RawMessage `json:"values,omitempty"`
}

// TreeResult is world.tree's result.
type TreeResult struct {
	Entities   []Entity `json:"entities"`
	Total      int      `json:"total"`
	NextCursor string   `json:"next_cursor,omitempty"`
	// Truncated is set when the page stopped early at the limit or the
	// byte cap; continue with NextCursor.
	Truncated bool `json:"truncated,omitempty"`
	Meta
}

// DiffParams are world.diff's parameters.
type DiffParams struct {
	World string `json:"world"`
	Since uint64 `json:"since"`
	Limit int    `json:"limit,omitempty"`
}

// Change is one change in world.diff. Op is spawn, despawn, add, remove,
// reparent or set.
type Change struct {
	Revision  uint64          `json:"rev"`
	Batch     uint64          `json:"batch"`
	Author    string          `json:"author"` // such as "agent:3"
	Label     Text            `json:"label,omitzero"`
	Op        string          `json:"op"`
	Entity    uuid.UUID       `json:"entity"`
	Component string          `json:"component,omitempty"`
	Field     string          `json:"field,omitempty"`
	Before    json.RawMessage `json:"before,omitempty"`
	After     json.RawMessage `json:"after,omitempty"`
	Parent    uuid.UUID       `json:"parent,omitzero"`
}

// DiffResult is world.diff's result.
type DiffResult struct {
	Changes []Change `json:"changes"`
	// ResyncRequired is set when history before Since has been
	// compacted, or the revision after Since alone is over the response
	// cap: re-read the tree.
	ResyncRequired bool `json:"resync_required,omitempty"`
	// Truncated is set when more revisions follow: ask again with the last
	// one returned as Since.
	Truncated bool `json:"truncated,omitempty"`
	Meta
}

// --- cmd.batch ---

// The batch command ops.
const (
	OpInstance = "instance" // entity is the new root, prefab is an asset GUID
	OpSpawn    = "spawn"    // entity, parent?, name?, components?
	OpDespawn  = "despawn"  // entity and its whole subtree
	OpSet      = "set"      // entity, component, field, value
	OpAdd      = "add"      // entity, component, values?
	OpRemove   = "remove"   // entity, component
	OpReparent = "reparent" // entity, parent (nil for a root)
)

// BatchCommand is one command of a batch. Entities are named by UUID
// only, never by name (blueprint §10); a spawn names the UUID of the
// entity it creates, so a retried batch is naturally idempotent and later
// commands in the batch can refer to it.
type BatchCommand struct {
	Prefab    uuid.UUID       `json:"prefab,omitzero"`
	Overrides []FieldOverride `json:"overrides,omitempty"`
	Op        string          `json:"op"`
	Entity    uuid.UUID       `json:"entity"`
	Parent    uuid.UUID       `json:"parent,omitzero"`
	Name      string          `json:"name,omitempty"`
	Component string          `json:"component,omitempty"`
	Field     string          `json:"field,omitempty"`
	Value     json.RawMessage `json:"value,omitempty"`
	// Values sets fields of the component an add creates.
	Values map[string]json.RawMessage `json:"values,omitempty"`
	// Components are the components a spawn creates, with field values.
	Components map[string]map[string]json.RawMessage `json:"components,omitempty"`
	// KeepWorld, on a reparent, keeps the entity where it is in the
	// world: its world.transform is solved relative to the new parent
	// (from the transforms as they were before the batch's field writes,
	// and as its earlier keep_world commands leave them)
	// and written after the batch's other field writes. Where a
	// translate-rotate-scale cannot hold the placement exactly (a
	// non-uniformly scaled, rotated parent), the result carries a
	// shear_residual warning with its size (blueprint §15.7).
	KeepWorld bool `json:"keep_world,omitempty"`
}

// Warning is something a successful call did that the caller should know
// about.
type Warning struct {
	// Code is a stable code: "shear_residual" (see world.KeepWorld for
	// what its size measures).
	Code   string    `json:"code"`
	Entity uuid.UUID `json:"entity,omitzero"`
	Size   float64   `json:"size"`
	Detail string    `json:"detail,omitempty"`
}

// Precondition says an entity must still be at revision Rev: the revision
// of the batch that last wrote one of its authored or editor fields, or
// created it. Send one per entity in the batch's read and write set.
type Precondition struct {
	Entity uuid.UUID `json:"entity"`
	Rev    uint64    `json:"rev"`
}

// BatchParams are cmd.batch's parameters.
type BatchParams struct {
	World          string         `json:"world"`
	Label          string         `json:"label,omitempty"`
	Commands       []BatchCommand `json:"commands"`
	Preconditions  []Precondition `json:"preconditions,omitempty"`
	DryRun         bool           `json:"dry_run,omitempty"`
	IdempotencyKey string         `json:"idempotency_key,omitempty"`
	// PlanToken is the token a dry run of this same batch returned. A
	// batch that deletes more than 50 entities needs one; it is valid for
	// 10 minutes, once, while nothing the batch reads was written since.
	PlanToken string `json:"plan_token,omitempty"`
}

// BatchResult is cmd.batch's result.
type BatchResult struct {
	Batch   uint64 `json:"batch"` // 0 for a dry run
	Applied bool   `json:"applied"`
	DryRun  bool   `json:"dry_run,omitempty"`
	// Ephemeral is set for a batch sent to "pie": it disappears on Stop.
	Ephemeral bool `json:"ephemeral,omitempty"`
	// Replayed is set when the idempotency key matched an earlier batch:
	// this is that batch's result, and nothing was applied again.
	Replayed bool `json:"replayed,omitempty"`
	// Tick is the tick of a play world the batch applied before.
	Tick      uint64   `json:"tick,omitempty"`
	Spawned   int      `json:"spawned"`
	Despawned int      `json:"despawned"`
	Fields    int      `json:"fields"`
	Diff      []Change `json:"diff,omitempty"` // for a dry run
	Revision  uint64   `json:"world_revision"`
	// Undo is the revision history.undo takes to take the batch back. Only
	// a batch on an open document has one; it is also what doc.save keeps.
	Undo uint64 `json:"undo_revision,omitempty"`
	// PlanToken is set by a dry run of a batch that needs one to apply:
	// send the same batch with it.
	PlanToken string `json:"plan_token,omitempty"`
	// Warnings are about commands that succeeded, such as a keep_world
	// reparent's shear_residual.
	Warnings []Warning `json:"warnings,omitempty"`
	Meta
}

// --- viewport.* ---

// Camera is a session's camera: a perspective camera at Eye looking at
// Target, in metres, Y up, FovY in radians. Without Up, the top of the picture
// is -Z when it looks straight down and +Z when it looks straight up.
type Camera struct {
	Eye    [3]float32 `json:"eye"`
	Target [3]float32 `json:"target"`
	Up     [3]float32 `json:"up,omitzero"`
	FovY   float32    `json:"fov_y,omitempty"`
	Near   float32    `json:"near,omitempty"`
}

// Rect is a pixel rectangle.
type Rect struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

// ViewportParams are the parameters of viewport.describe and
// viewport.capture. A Camera, if given, becomes the session's camera;
// captures never use a human's viewport camera.
type ViewportParams struct {
	World  string  `json:"world"`
	Camera *Camera `json:"camera,omitempty"`
	Width  int     `json:"width,omitempty"`
	Height int     `json:"height,omitempty"`
	Crop   *Rect   `json:"crop,omitempty"`
	// WithIDs adds per-entity screen boxes to a capture.
	WithIDs bool `json:"with_ids,omitempty"`
	// Settle, on a capture, waits (within the request's deadline) until
	// no asset the capture draws is still loading and the renderer has
	// settled, instead of answering at once with pending_loads.
	Settle bool `json:"settle,omitempty"`
	// Screen, on a capture, draws a UI screen file of the project over the
	// world, as the player would see both: a slash-separated path relative
	// to the project, such as "screens/hud.screen". Values the file takes
	// from the program are placeholders.
	Screen string `json:"screen,omitempty"`
}

// ScreenBox is one entity's place on screen.
type ScreenBox struct {
	// Visible bounds the entity's surviving mesh samples in full capture
	// coordinates before cropping. Empty means fully masked or hidden.
	// Omitted for text-only describe and captures without mesh IDs.
	Visible *Rect     `json:"visible,omitempty"`
	Entity  uuid.UUID `json:"entity"`
	Box     Rect      `json:"box"`
	// Depth is the distance from the camera to the entity's centre along
	// the view direction, in metres.
	Depth float32 `json:"depth"`
	// Occlusion is "none", "partial" or "full", judged from the screen
	// boxes of nearer entities. One that goes on behind the camera, such as
	// the floor, counts where it stands between.
	Occlusion  string      `json:"occlusion"`
	OccludedBy []uuid.UUID `json:"occluded_by,omitempty"`

	// Grounding (blueprint §15.9), from a capture's ID buffer: Entity is
	// the leaf entity that drew the pixels; VisiblePixels counts them and
	// VisibleCentroid is their mean position in full capture coordinates.
	// PrefabRoot is the root of the prefab instance the leaf belongs to,
	// when the host knows one.
	VisiblePixels   int         `json:"visible_pixels,omitempty"`
	VisibleCentroid *[2]float32 `json:"visible_centroid,omitempty"`
	PrefabRoot      *uuid.UUID  `json:"prefab_root,omitempty"`
}

// DescribeResult is viewport.describe's result.
type DescribeResult struct {
	Width   int         `json:"width"`
	Height  int         `json:"height"`
	Camera  Camera      `json:"camera"`
	Visible []ScreenBox `json:"visible"`
	// Method says how the boxes were found: "bounds" (projected entity
	// bounds) until the ID buffer exists.
	Method    string `json:"method"`
	Truncated bool   `json:"truncated,omitempty"`
	Meta
}

// CaptureResult is viewport.capture's result.
type CaptureResult struct {
	PNG    []byte `json:"png"` // base64 in JSON
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Camera Camera `json:"camera"`
	// PendingLoads counts objects left out because an asset they use is
	// still loading: take the capture again after a few frames.
	PendingLoads int `json:"pending_loads"`
	// Settled is false when the renderer had not finished the capture's
	// frame within the capture's time limit: a pipeline still building, a
	// probe not captured. The image may be missing draws.
	Settled bool        `json:"settled"`
	Boxes   []ScreenBox `json:"boxes,omitempty"`
	Backend string      `json:"backend,omitempty"`
	// Cached is set when the image is the session's previous capture,
	// served again because nothing that draws it changed: the same
	// world, revision and epoch, camera, size, overlays, asset epoch and
	// animation time (blueprint §15.9). Only a complete capture (settled,
	// nothing pending) is kept.
	Cached bool `json:"cached,omitempty"`
	Meta
}

// --- sim.* ---

// StepParams are sim.step's parameters.
type StepParams struct {
	World string `json:"world"`
	Ticks int    `json:"ticks"`
}

// SimResult is the result of sim.reset, sim.step, sim.run_until,
// sim.inject_input, sim.snapshot, sim.restore and sim.state_hash.
type SimResult struct {
	Tick uint64 `json:"tick"`
	// StateHash is the world's state hash at Tick, 16 hex digits.
	StateHash string `json:"state_hash"`
	Queued    int    `json:"queued,omitempty"` // events queued by inject_input
	// Ran is the number of ticks sim.run_until ran.
	Ran int `json:"ran,omitempty"`
	// Met is set when sim.run_until stopped because its predicate held;
	// unset, it ran max_ticks without the predicate holding.
	Met bool `json:"met,omitempty"`
	// Snapshot is the checkpoint sim.snapshot kept, for sim.restore.
	Snapshot string `json:"snapshot,omitempty"`
	// Dropped is the oldest checkpoint sim.snapshot dropped to keep
	// Limits.MaxSnapshots.
	Dropped string `json:"dropped,omitempty"`
	Meta
}

// The predicate ops of [Predicate].
const (
	PredEq      = "eq"
	PredNe      = "ne"
	PredLt      = "lt"
	PredLe      = "le"
	PredGt      = "gt"
	PredGe      = "ge"
	PredExists  = "exists"  // the entity exists, with the component if one is named
	PredMissing = "missing" // the opposite of exists
)

// Predicate is a condition over entity fields, for sim.run_until and
// sim.query. It is either a combination (exactly one of All, Any and Not)
// or a leaf: Op over Entity, and for every op but exists and missing over
// one field, Component.Field, compared with Value.
//
// eq and ne compare a field's whole value, in the field's kind (a vector
// is an array of numbers). lt, le, gt and ge compare a number: an int,
// uint or float field, or with Index one element of a vector or
// quaternion field (0 is x). For a float32 field, and any vector, Value is
// rounded to float32 first. A comparison on an entity that does not
// exist, or lacks the component, is false; use exists and missing to ask
// about those.
type Predicate struct {
	All []Predicate `json:"all,omitempty"`
	Any []Predicate `json:"any,omitempty"`
	Not *Predicate  `json:"not,omitempty"`

	Op        string          `json:"op,omitempty"`
	Entity    uuid.UUID       `json:"entity,omitzero"`
	Component string          `json:"component,omitempty"`
	Field     string          `json:"field,omitempty"`
	Index     *int            `json:"index,omitempty"`
	Value     json.RawMessage `json:"value,omitempty"`
}

// ResetParams are sim.reset's parameters.
type ResetParams struct {
	World string `json:"world"`
}

// RunUntilParams are sim.run_until's parameters. The predicate is tested
// before the first tick and after each one; the run stops when it holds
// or after MaxTicks ticks. The session's tick bucket is charged MaxTicks.
type RunUntilParams struct {
	World    string    `json:"world"`
	Until    Predicate `json:"until"`
	MaxTicks int       `json:"max_ticks"`
}

// QueryParams are sim.query's parameters: the entities to read, by UUID,
// with a component mask as in world.tree, and an optional predicate to
// test at the same tick.
type QueryParams struct {
	World      string      `json:"world"`
	IDs        []uuid.UUID `json:"ids,omitempty"`
	Components []string    `json:"components,omitempty"`
	Where      *Predicate  `json:"where,omitempty"`
}

// QueryResult is sim.query's result.
type QueryResult struct {
	Tick      uint64   `json:"tick"`
	StateHash string   `json:"state_hash"`
	Entities  []Entity `json:"entities"`
	// Holds is whether the Where predicate holds; absent without one.
	Holds *bool `json:"holds,omitempty"`
	Meta
}

// SnapshotParams are sim.snapshot's parameters.
type SnapshotParams struct {
	World string `json:"world"`
}

// RestoreParams are sim.restore's parameters. A checkpoint is kept after
// it is restored, so one may be restored many times.
type RestoreParams struct {
	World    string `json:"world"`
	Snapshot string `json:"snapshot"`
}

// InputEvent is one injected input event. Kind is press, release, axis,
// pointer, motion, scroll, focus, connect, disconnect, touch or touch_cancel;
// Device is keyboard, mouse, gamepad or touch. Keyboard codes are USB HID usage
// IDs (0x04 is A), and those of touch are fingers, 0 to 9. Pad is the
// controller of a gamepad event, 1 to 8. Connect, disconnect, touch and
// touch_cancel need no device.
type InputEvent struct {
	Kind   string  `json:"kind"`
	Device string  `json:"device,omitempty"`
	Pad    uint8   `json:"pad,omitempty"`
	Code   uint16  `json:"code,omitempty"`
	X      float32 `json:"x,omitempty"`
	Y      float32 `json:"y,omitempty"`
}

// InjectParams are sim.inject_input's parameters. The events are applied
// by the next tick, in order, with source "agent".
type InjectParams struct {
	World  string       `json:"world"`
	Events []InputEvent `json:"events"`
}

// --- world.diagnostics ---

// DiagnosticsParams are world.diagnostics' parameters.
type DiagnosticsParams struct {
	World string `json:"world"`
	// Limit is the most diagnostics returned; 0 means the server's cap.
	Limit int `json:"limit,omitempty"`
}

// The diagnostic kinds of world.diagnostics. The first three come from
// the prefab expansion of the scene the world was built from (blueprint
// §15.7); the last from a keep_world reparent.
const (
	DiagOrphanOverride = "orphan_override" // an override whose entity, component or field is not in the prefab, or a parent that closes a loop: kept, not applied
	DiagOrphanRemoval  = "orphan_removal"  // a removal of an entity the prefab no longer has
	DiagRehomed        = "rehomed"         // an entity whose parent left the prefab, now under the instance root or its parent
	DiagShearResidual  = "shear_residual"  // a keep_world reparent a translate-rotate-scale could not hold exactly
)

// Diagnostic is something a world kept or repaired instead of failing.
type Diagnostic struct {
	Kind string `json:"kind"`
	// Entity is, for the prefab kinds, the entity's ID in the prefab, as
	// the scene's override or the prefab file names it (an instanced
	// entity's world ID is derived from the instance's and this one); for
	// shear_residual, the entity's world ID.
	Entity uuid.UUID `json:"entity,omitzero"`
	// Instance is the prefab instance, for the prefab kinds.
	Instance uuid.UUID `json:"instance,omitzero"`
	// Scene is the GUID of the scene asset the world was built from, for
	// the prefab kinds.
	Scene uuid.UUID `json:"scene,omitzero"`
	// Size is a shear_residual's size (see Warning).
	Size float64 `json:"size,omitempty"`
	// Batch is the batch that made a shear_residual.
	Batch uint64 `json:"batch,omitempty"`
	// Detail explains it; it may quote names from scene files, so it is
	// untrusted text.
	Detail Text `json:"detail,omitzero"`
}

// DiagnosticsResult is world.diagnostics' result: the prefab
// diagnostics first, in expansion order, then shear residuals by entity.
type DiagnosticsResult struct {
	Diagnostics []Diagnostic `json:"diagnostics"`
	Truncated   bool         `json:"truncated,omitempty"`
	Meta
}

// AssetEntry identifies a source file, not its individual baked outputs.
type AssetEntry struct {
	Asset    uuid.UUID `json:"asset"`
	Path     string    `json:"path"`
	Importer string    `json:"importer"`
}

// AssetListParams filters before pagination. The default page holds 100 entries.
type AssetListParams struct {
	Asset    uuid.UUID `json:"asset,omitempty"`
	Prefix   string    `json:"prefix,omitempty"`
	Importer string    `json:"importer,omitempty"`
	Offset   int       `json:"offset,omitempty"`
	Limit    int       `json:"limit,omitempty"`
}

type AssetListResult struct {
	Items []AssetEntry `json:"items"`
	Total int          `json:"total"`
}

type AssetMoveParams struct {
	Asset uuid.UUID `json:"asset"`
	To    string    `json:"to"`
}

// AssetDeleteParams requires the expected path as well as the GUID to
// reject stale selections after a move.
type AssetDeleteParams struct {
	Asset uuid.UUID `json:"asset"`
	Path  string    `json:"path"`
}

type AssetDeleteResult struct {
	Asset   uuid.UUID `json:"asset"`
	Archive string    `json:"archive"`
}

// --- assets.duplicate ---

// DuplicateParams are assets.duplicate's parameters.
type DuplicateParams struct {
	// Asset is the GUID of the source asset to copy, as its .meta holds
	// it (a sub-asset of a source, such as a glTF's mesh, cannot be
	// copied alone).
	Asset uuid.UUID `json:"asset"`
	// To is the copy's path in the asset root, slash-separated, with the
	// source's extension. Neither it nor its .meta may exist.
	To string `json:"to"`
}

// DuplicateResult is assets.duplicate's result.
type DuplicateResult struct {
	// Asset is the copy's new GUID, written to its new .meta.
	Asset uuid.UUID `json:"asset"`
	Path  string    `json:"path"`
	// From is the source's path.
	From string `json:"from"`
	// Reminted is the number of entity and prefab instance IDs a scene or
	// prefab copy was given anew; references inside the copy follow them.
	Reminted int `json:"reminted,omitempty"`
	Meta
}

// --- logs.tail ---

// LogsParams are logs.tail's parameters.
type LogsParams struct {
	// Cursor is a previous answer's next_cursor: the records that came
	// after it, oldest first. Without it, the newest records. A cursor is
	// valid for the server run that made it (Meta.server_epoch).
	Cursor string `json:"cursor,omitempty"`
	// Limit is the most records returned; 0 means Limits.MaxLogRecords.
	Limit int `json:"limit,omitempty"`
	// Level is the least level returned: debug, info, warn or error (as
	// slog parses it, so "warn+2" too); empty means every level kept.
	Level string `json:"level,omitempty"`
}

// LogRecord is one engine log record. Its text is untrusted: a log line
// may quote names from files or what another agent sent. Known secrets
// (every session token) and token-shaped strings are masked as
// "[REDACTED]" (blueprint §15.9).
type LogRecord struct {
	// Seq numbers the server's records in order.
	Seq uint64 `json:"seq"`
	// Time is RFC 3339 with nanoseconds.
	Time string `json:"time"`
	// Level is DEBUG, INFO, WARN or ERROR, perhaps with an offset
	// ("WARN+2").
	Level   string `json:"level"`
	Message Text   `json:"message"`
	// Attrs are the record's attributes in slog's text form ("k=v
	// g.k=v").
	Attrs Text `json:"attrs,omitzero"`
}

// LogsResult is logs.tail's result.
type LogsResult struct {
	Records []LogRecord `json:"records"`
	// NextCursor continues after the last record examined: pass it to
	// get only newer records.
	NextCursor string `json:"next_cursor"`
	// Truncated is set when records were left out at the limit or the
	// byte cap: without a cursor, older ones; after a cursor, newer ones,
	// which the next call with NextCursor returns.
	Truncated bool `json:"truncated,omitempty"`
	// Missed counts the records after the cursor that the server's
	// bounded buffer dropped before they were read.
	Missed uint64 `json:"missed,omitempty"`
	Meta
}

// FieldOverride identifies an authored field in prefab space before remapping.
type FieldOverride struct {
	Entity    uuid.UUID       `json:"entity"`
	Component string          `json:"component"`
	Field     string          `json:"field"`
	Value     json.RawMessage `json:"value"`
}
