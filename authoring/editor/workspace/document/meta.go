package document

import (
	"context"
	"os"
	"path/filepath"

	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// InspectAddedMeta compares two added sidecars without saving or resolving
// the conflict. Use InspectAddedMetaAt for a glTF or inferred importer.
// A scan failure leaves the conflict intact, without a proposed side.
func InspectAddedMeta(ctx context.Context, root *os.Root, ours, theirs []byte, docs ...*Document) (merge.Result, merge.Side, error) {
	return InspectAddedMetaAt(ctx, root, "", ours, theirs, docs...)
}

// InspectAddedMetaAt also checks subasset GUIDs from both candidate imports
// of source, a project-relative path without the .meta suffix. Call on the
// app thread with the project's open documents. Only a proposal is returned.
func InspectAddedMetaAt(ctx context.Context, root *os.Root, source string, ours, theirs []byte, docs ...*Document) (merge.Result, merge.Side, error) {
	return InspectAddedMetaRevisions(ctx, root, source, merge.MetaRevision{Root: root, Data: ours}, merge.MetaRevision{Root: root, Data: theirs}, docs...)
}

// InspectAddedMetaRevisions checks each sidecar against its own revision
// of source. Only project and its open documents supply references. Call
// on the app thread. An incomplete scan never proposes a side.
func InspectAddedMetaRevisions(ctx context.Context, project *os.Root, source string, ours, theirs merge.MetaRevision, docs ...*Document) (merge.Result, merge.Side, error) {
	// AddedMetaRevisions only asks for the lookup when both GUIDs are valid and
	// different. Avoid walking the project for a settings-only conflict.
	var lookup func(assets.GUID) bool
	var scanErr error
	result, proposal, err := merge.AddedMetaRevisions(ctx, source, ours, theirs, func(id assets.GUID) bool {
		if lookup == nil && scanErr == nil {
			lookup, scanErr = projectReferences(ctx, project, docs)
		}
		return scanErr == nil && lookup(id)
	})
	if scanErr != nil {
		return result, "", scanErr
	}
	return result, proposal, err
}

func projectReferences(ctx context.Context, root *os.Root, docs []*Document) (func(assets.GUID) bool, error) {
	if root == nil {
		return nil, os.ErrInvalid
	}
	var live []merge.ReferenceSnapshot
	for _, d := range docs {
		if !d.Dirty() {
			continue
		}
		var data []byte
		var err error
		if filepath.Ext(d.path) == ".material" {
			data, err = d.Opaque(d.original.Entities[0].ID, materialRecord)
		} else {
			data, err = d.Snapshot()
		}
		if err != nil {
			return nil, err
		}
		live = append(live, merge.ReferenceSnapshot{Name: d.path, Data: data})
	}
	return merge.ProjectReferences(ctx, root, live)
}
