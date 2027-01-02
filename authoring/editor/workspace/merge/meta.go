package merge

import (
	"bytes"
	"context"
	"os"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// AddedMeta handles two new sidecars at the same path. The caller supplies
// references by owner GUID, excluding the two declarations themselves.
// Use AddedMetaAt with a lookup that has not yet resolved subasset owners.
// A unique referenced GUID is a suggestion only, never an automatic choice.
func AddedMeta(ours, theirs []byte, referenced func(assets.GUID) bool) (Result, Side, error) {
	return addedMeta(ours, theirs, func(metas [2]*bake.Meta) ([2]bool, error) {
		var used [2]bool
		if referenced != nil {
			for i, m := range metas {
				used[i] = referenced(m.GUID)
			}
		}
		return used, nil
	})
}

// AddedMetaAt tests both source and emitted GUIDs against the same reference
// index. Source names the current source file (without ".meta") relative to
// root. An unavailable model leaves the conflict open with no suggestion.
func AddedMetaAt(ctx context.Context, root *os.Root, source string, ours, theirs []byte, referenced func(assets.GUID) bool) (Result, Side, error) {
	return AddedMetaRevisions(ctx, source, MetaRevision{root, ours}, MetaRevision{root, theirs}, referenced)
}

// MetaRevision pairs a proposed sidecar with the tree containing that
// revision's source and dependencies. The caller owns Root.
type MetaRevision struct {
	Root *os.Root
	Data []byte
}

// AddedMetaRevisions imports the same relative source path in two trees.
// Only the reference lookup is shared across distinct roots. Passing the
// same root handle twice reuses the same input bytes, as in AddedMetaAt.
func AddedMetaRevisions(ctx context.Context, source string, ours, theirs MetaRevision, referenced func(assets.GUID) bool) (Result, Side, error) {
	return addedMeta(ours.Data, theirs.Data, func(metas [2]*bake.Meta) ([2]bool, error) {
		return referencedSides(ctx, [2]*os.Root{ours.Root, theirs.Root}, source, metas, referenced)
	})
}

func addedMeta(ours, theirs []byte, lookup func([2]*bake.Meta) ([2]bool, error)) (Result, Side, error) {
	var sides [2][]byte
	var metas [2]*bake.Meta
	for i, data := range [][]byte{ours, theirs} {
		if err := CheckMarkers(data); err != nil {
			return Result{}, "", err
		}
		meta, err := bake.ParseMeta(data)
		if err != nil {
			return Result{}, "", err
		}
		metas[i] = meta
		sides[i], err = meta.Marshal()
		if err != nil {
			return Result{}, "", err
		}
	}
	r := Result{Data: sides[0]}
	if bytes.Equal(sides[0], sides[1]) {
		return r, "", nil
	}
	c := Conflict{Path: "/", Reason: "different metadata", Ours: sides[0], Theirs: sides[1]}
	r.Conflicts = []Conflict{c}
	if metas[0].GUID == metas[1].GUID {
		return r, "", nil
	}
	r.Conflicts[0].Reason = "different asset GUIDs"
	used, err := lookup(metas)
	if err != nil || used[0] == used[1] {
		return r, "", err
	}
	if used[0] {
		return r, Ours, nil
	}
	return r, Theirs, nil
}
