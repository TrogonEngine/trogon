package agent

import (
	"encoding/json"
	"uuid"
)

// Sandbox workspaces and per-author history (blueprint §10, M5.2 and
// M5.3).
const (
	// MethodWorkspaceFork copies an edit world into a new workspace.
	MethodWorkspaceFork = "workspace.fork"
	// MethodWorkspaceDiff lists a forked workspace's authored changes.
	MethodWorkspaceDiff = "workspace.diff"
	// MethodWorkspaceMerge lands a forked workspace's authored changes in
	// its edit world as one step, or returns the conflicts.
	MethodWorkspaceMerge = "workspace.merge"
	// MethodWorkspaceDiscard destroys a workspace.
	MethodWorkspaceDiscard = "workspace.discard"
	// MethodHistoryUndo takes back one agent batch of an edit document.
	MethodHistoryUndo = "history.undo"
	// MethodHistoryRevertSession takes back one agent session's batches.
	MethodHistoryRevertSession = "history.revert_session"
)

// workspaceMethods are the methods this file adds; [Methods] lists them.
func workspaceMethods() []MethodInfo {
	return []MethodInfo{
		MethodInfo{MethodWorkspaceFork, AccessWrite, true, "Copy an edit world into a new workspace ws:<id> you own; the edit world is not touched."},
		MethodInfo{MethodWorkspaceDiff, AccessRead, false, "The authored and editor fields a forked workspace changed since its fork."},
		MethodInfo{MethodWorkspaceMerge, AccessWrite, true, "Land a forked workspace's authored changes in its edit world as one attributed undo step, or get the conflict list."},
		MethodInfo{MethodWorkspaceDiscard, AccessWrite, true, "Destroy a workspace you own."},
		MethodInfo{MethodHistoryUndo, AccessWrite, true, "Take back one agent batch of an edit world, if every field it wrote still holds what it left."},
		MethodInfo{MethodHistoryRevertSession, AccessWrite, true, "Take back, as one step, an agent session's batches still in effect; others' work stays."},
	}
}

// ForkParams are workspace.fork's parameters.
type ForkParams struct {
	World     string `json:"world"`     // edit:<doc>
	Workspace string `json:"workspace"` // ws:<id>, new
}

// WorkspaceParams name one workspace.
type WorkspaceParams struct {
	World string `json:"world"` // ws:<id>, made by workspace.fork
}

// WorkspaceChange is one authored field a workspace changed.
type WorkspaceChange struct {
	Entity    uuid.UUID       `json:"entity"`
	Component string          `json:"component"`
	Field     string          `json:"field"`
	After     json.RawMessage `json:"after"`
}

// MergeConflict is one reason a merge cannot land.
type MergeConflict struct {
	// Reason is "changed" or "deleted" (the entity, since the fork),
	// "reference" (a merged field names an entity gone from the edit
	// world, or the edit world still names one the merge takes out),
	// "cycle" (the moves of both sides make Entity its own ancestor),
	// "prefab" (a prefab document changed since the fork, or the workspace
	// took out or restructured Entity, a prefab's member) or "added" (the
	// new entity's ID is taken). workspace.diff lists what a merge would
	// do as "added", "removed" and "components".
	Reason string    `json:"reason"`
	Entity uuid.UUID `json:"entity,omitzero"`
	Prefab uuid.UUID `json:"prefab,omitzero"`
}

// WorkspaceDiffResult is workspace.diff's result.
type WorkspaceDiffResult struct {
	Changes []WorkspaceChange `json:"changes"`
	// Structural lists the entities the workspace added, removed or gave
	// other components.
	Structural []MergeConflict `json:"structural,omitempty"`
}

// MergeParams are workspace.merge's parameters.
type MergeParams struct {
	World          string `json:"world"` // ws:<id>, made by workspace.fork
	Label          string `json:"label,omitempty"`
	IdempotencyKey string `json:"idempotency_key"`
	// Discard destroys the workspace once the merge landed.
	Discard bool `json:"discard,omitempty"`
}

// MergeResult is workspace.merge's result: Applied with the document
// revision that names the step (for history.undo), or the conflicts.
type MergeResult struct {
	Applied   bool            `json:"applied"`
	Replayed  bool            `json:"replayed,omitempty"`
	Revision  uint64          `json:"revision,omitempty"`
	Fields    int             `json:"fields"`
	Conflicts []MergeConflict `json:"conflicts,omitempty"`
}

// HistoryUndoParams are history.undo's parameters.
type HistoryUndoParams struct {
	World string `json:"world"` // edit:<doc>
	// Revision names the batch: the revision workspace.merge returned, or
	// the undo_revision of cmd.batch and selection.transform.
	Revision uint64 `json:"revision"`
}

// RevertSessionParams are history.revert_session's parameters.
type RevertSessionParams struct {
	World string `json:"world"` // edit:<doc>
	// AgentID and Session name the work to take back; empty and 0 mean
	// the caller's own agent and current session. Session -1 is any
	// session of the agent.
	AgentID string `json:"agent_id,omitempty"`
	Session int64  `json:"session,omitempty"`
	// Since keeps batches before this document revision.
	Since uint64 `json:"since,omitempty"`
}

// HistoryResult is the result of history.undo and history.revert_session.
type HistoryResult struct {
	Reverted int `json:"reverted"`
	// Conflicts lists the entities changed since the batches, when the
	// revert was refused.
	Conflicts []uuid.UUID `json:"conflicts,omitempty"`
}
