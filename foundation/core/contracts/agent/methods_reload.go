package agent

import "uuid"

// Reloading after on-disk edits (blueprint §10 "Documents", M5.1). Open
// documents with unsaved changes are never reloaded.
const (
	// MethodSceneReload reads an open document's file again.
	MethodSceneReload = "scene.reload"
	// MethodAssetsReload reads changed asset sources again.
	MethodAssetsReload = "assets.reload"
)

// reloadMethods are the methods this file adds; [Methods] lists them.
func reloadMethods() []MethodInfo {
	return []MethodInfo{
		{MethodSceneReload, AccessWrite, true, "Read an open edit document again after its file or a prefab in it changed on disk (needs edit:<doc> and files); conflict if it has unsaved changes."},
		{MethodAssetsReload, AccessFiles, true, "Import changed asset sources again and swap them into the running engine: the named ones, or all."},
	}
}

// SceneReloadParams are scene.reload's parameters.
type SceneReloadParams struct {
	World string `json:"world"` // edit:<doc>
	// Hash is the content hash (SHA-256, hex) of the file the agent
	// wrote; a different file on disk is a conflict.
	Hash string `json:"hash,omitempty"`
}

// SceneReloadResult is scene.reload's result.
type SceneReloadResult struct {
	World string `json:"world"`
	Path  string `json:"path"` // project-relative
	Hash  string `json:"hash"` // content hash of the file the document now holds
	// Reloaded is false when the document already held the bytes of its file
	// and of the prefabs in it: nothing changed. A reload replaces every entity's revision, clears
	// the undo history, and makes world.diff from before it
	// resync_required.
	Reloaded bool `json:"reloaded"`
	Entities int  `json:"entities"`
	Meta
}

// AssetsReloadParams are assets.reload's parameters.
type AssetsReloadParams struct {
	// Assets are the GUIDs of the sources to reload, at most 1000. Empty
	// means every source of the asset root.
	Assets []uuid.UUID `json:"assets,omitempty"`
}

// AssetsReloadResult is assets.reload's result.
type AssetsReloadResult struct {
	// Sources is the number of source files the host was asked to read
	// again.
	Sources int `json:"sources"`
	// Reloaded are the assets whose contents the host is replacing, the
	// first 1000 of Total in GUID order: sources, their sub-assets and
	// what depends on them. They are swapped in over the next frames.
	Reloaded []uuid.UUID `json:"reloaded"`
	Total    int         `json:"total"`
	// Skipped are the paths left out of a reload of everything, the first
	// 1000, because they are open documents with unsaved changes. Naming
	// one in Assets gets conflict.
	Skipped []string `json:"skipped,omitempty"`
	Meta
}
