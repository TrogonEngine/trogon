package agent

import "strings"

// Method names. Tools are grouped (blueprint §10, "Small tool surface"):
// the part before the dot is the group, which is also the bridge's MCP
// tool name.
const (
	MethodHelpGuide = "help.guide"

	MethodSessionOpen  = "session.open"
	MethodSessionClose = "session.close"
	MethodSessionList  = "session.list"

	MethodSchemaComponents = "schema.components"
	MethodSchemaCommands   = "schema.commands"

	MethodWorldList     = "world.list"
	MethodWorldCreate   = "world.create"
	MethodWorldDestroy  = "world.destroy"
	MethodWorldRevision = "world.revision"
	MethodWorldTree     = "world.tree"
	MethodWorldDiff     = "world.diff"

	MethodCmdBatch = "cmd.batch"

	MethodViewportDescribe = "viewport.describe"
	MethodViewportCapture  = "viewport.capture"

	MethodSimReset       = "sim.reset"
	MethodSimStep        = "sim.step"
	MethodSimRunUntil    = "sim.run_until"
	MethodSimInjectInput = "sim.inject_input"
	MethodSimQuery       = "sim.query"
	MethodSimSnapshot    = "sim.snapshot"
	MethodSimRestore     = "sim.restore"
	MethodSimStateHash   = "sim.state_hash"

	MethodWorldDiagnostics = "world.diagnostics"

	MethodAssetsList      = "assets.list"
	MethodAssetsMove      = "assets.move"
	MethodAssetsDelete    = "assets.delete"
	MethodAssetsDuplicate = "assets.duplicate"

	MethodLogsTail = "logs.tail"
)

// Access says which scope a method needs. Some needs depend on the world
// the call names.
type Access uint8

// The access kinds.
const (
	// AccessOpen needs no session: help.guide and session.open.
	AccessOpen Access = iota + 1
	// AccessSession needs a session and no scope.
	AccessSession
	// AccessRead needs [ScopeRead].
	AccessRead
	// AccessWrite needs edit:<doc> for an edit world, and [ScopeSim] for a
	// workspace of the session's own or "pie". It is refused in read-only
	// mode.
	AccessWrite
	// AccessSim needs [ScopeSim]; refused on edit worlds.
	AccessSim
	// AccessCapture needs [ScopeCapture].
	AccessCapture
	// AccessFiles needs [ScopeFiles]: the project's files, such as the
	// asset root. It is refused in read-only mode for a method that
	// mutates.
	AccessFiles
)

// MethodInfo describes one method.
type MethodInfo struct {
	Name   string
	Access Access
	// Mutates is true for a method that changes a world or creates one;
	// read-only mode refuses it with denied.
	Mutates bool
	// Doc is one short line, for tool lists and help.guide.
	Doc string
}

// Group returns the part of the name before the dot: the MCP tool name.
func (m MethodInfo) Group() string {
	g, _, _ := strings.Cut(m.Name, ".")
	return g
}

// Op returns the part of the name after the dot.
func (m MethodInfo) Op() string {
	_, op, _ := strings.Cut(m.Name, ".")
	return op
}

// Methods returns every method of this API version, in a fixed order:
// the M2 methods, then those of later milestones, one list per feature
// file. The lists are named here: no registration in init.
func Methods() []MethodInfo {
	var ms []MethodInfo
	for _, part := range [][]MethodInfo{baseMethods(), sessionMethods(), workspaceMethods(), selectionMethods(), scenarioMethods(), farmMethods(),
		queryMethods(), perfMethods(), jobMethods(), reloadMethods(), audioMethods(), filesMethods(), playMethods()} {
		ms = append(ms, part...)
	}
	return ms
}

// baseMethods are the methods of M2.
func baseMethods() []MethodInfo {
	return []MethodInfo{
		{MethodHelpGuide, AccessOpen, false, "Concise, versioned guide: units, axes, naming, error codes, how to test. Read it first."},
		{MethodSessionOpen, AccessOpen, false, "Open a session: agent_id and token. Returns scopes, limits and the API version."},
		{MethodSessionClose, AccessSession, false, "Close the session; its leases and workspaces are released."},
		{MethodSessionList, AccessRead, false, "Sessions connected now (presence)."},
		{MethodSchemaComponents, AccessRead, false, "JSON Schema of every component: fields, kinds, ranges, units, persistence classes."},
		{MethodSchemaCommands, AccessRead, false, "JSON Schema of cmd.batch commands."},
		{MethodWorldList, AccessRead, false, "Live worlds with their mode and revision."},
		{MethodWorldCreate, AccessWrite, true, "Create a named world: edit:<doc>, ws:<id> (your workspace) or pie."},
		{MethodWorldDestroy, AccessWrite, true, "Destroy a world you created."},
		{MethodWorldRevision, AccessRead, false, "The world's revision: the number of batches applied."},
		{MethodWorldTree, AccessRead, false, "Entities in UUID order, paginated, with a component mask and a byte cap."},
		{MethodWorldDiff, AccessRead, false, "What changed since a revision, with the author of each change."},
		{MethodCmdBatch, AccessWrite, true, "Apply commands atomically: all or nothing, one attributed step; preconditions, dry_run, idempotency_key."},
		{MethodViewportDescribe, AccessRead, false, "Visible entities with screen boxes, depth and occlusion, as JSON. Prefer it to a capture."},
		{MethodViewportCapture, AccessCapture, false, "PNG of the world from the session's camera; low resolution by default, crop supported; screen draws a .screen file of the project over it."},
		{MethodSimReset, AccessSim, true, "Return a workspace to where its simulation started: the state before its first tick."},
		{MethodSimStep, AccessSim, true, "Run exact ticks in a workspace and return the tick and state hash."},
		{MethodSimRunUntil, AccessSim, true, "Run ticks until a predicate over entity fields holds, at most max_ticks."},
		{MethodSimInjectInput, AccessSim, true, "Queue input events for the next tick, tagged as agent input."},
		{MethodSimQuery, AccessSim, false, "Read entities' fields in a workspace at the current tick, and test a predicate."},
		{MethodSimSnapshot, AccessSim, false, "Keep a checkpoint of the workspace (entities and tick) on the server; returns its ID."},
		{MethodSimRestore, AccessSim, true, "Return the workspace to a checkpoint: the same inputs then give the same state hashes."},
		{MethodSimStateHash, AccessSim, false, "The workspace's state hash now."},
		{MethodWorldDiagnostics, AccessRead, false, "What the world kept or repaired instead of failing: orphaned prefab overrides, re-homed children, keep_world shear."},
		{MethodAssetsList, AccessFiles, false, "List indexed sources in path order, filtered by GUID, path prefix or importer."},
		{MethodAssetsMove, AccessFiles, true, "Move an asset and its sidecar within the source root, preserving its GUID and correcting the paths of files that link to it."},
		{MethodAssetsDelete, AccessFiles, true, "Archive an unreferenced source and its sidecar under the asset root."},
		{MethodAssetsDuplicate, AccessFiles, true, "Copy a source asset to a new path with a new GUID; a scene or prefab copy gets new entity IDs."},
		{MethodLogsTail, AccessRead, false, "Recent engine log records, oldest first, secrets masked; poll on with next_cursor."},
	}
}

// Method returns the method named name.
func Method(name string) (MethodInfo, bool) {
	for _, m := range Methods() {
		if m.Name == name {
			return m, true
		}
	}
	return MethodInfo{}, false
}
