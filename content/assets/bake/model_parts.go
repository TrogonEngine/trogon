package bake

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// ModelPart records both the exporter's key and the identity used for
// sub-asset GUIDs. Name is the original display name, not an identifier.
type ModelPart struct {
	Source string `json:"source"`
	Name   string `json:"name,omitempty"`
	Target string `json:"target"`
	// Symbol optionally names an exported Go asset reference.
	Symbol string `json:"symbol,omitempty"`
}

// ModelParts reads the current export without applying the previous mapping.
// This remains usable when an ordinary bake refuses an out-of-date review.
func ModelParts(ctx context.Context, in *ImportContext) ([]ModelPart, error) {
	im, err := openGLTF(ctx, in)
	if err != nil {
		return nil, err
	}
	im.s.Parts = nil
	if err = im.nameParts(); err != nil {
		return nil, err
	}
	var out []ModelPart
	im.visitParts(func(p ModelPart, _ *string) { out = append(out, p) })
	return out, ctx.Err()
}

func (im *gltfImport) visitParts(fn func(ModelPart, *string)) {
	visit := func(kind string, id *string, name string) {
		key := kind + "/" + *id
		fn(ModelPart{Source: key, Name: name, Target: key}, id)
	}
	for i := range im.meshID {
		visit("mesh", &im.meshID[i], im.doc.Meshes[i].Name)
	}
	for i := range im.materialID {
		visit("material", &im.materialID[i], im.doc.Materials[i].Name)
	}
	for i, img := range im.doc.Images {
		if img != nil {
			visit("image", &im.imageID[i], img.Name)
		}
	}
}

func validPartID(id string) bool {
	if named, ok := strings.CutPrefix(id, "id/"); ok {
		return len(named) > 0 && len(named) <= 64 && strings.Trim(named, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_") == ""
	}
	n, err := strconv.ParseUint(id, 10, 32)
	return err == nil && strconv.FormatUint(n, 10) == id
}

// ValidateModelParts checks a one-to-one map. In particular, a remap
// cannot shadow an unmodified part or claim the generated default material.
func ValidateModelParts(parts []ModelPart) error {
	sources, targets := map[string]bool{}, map[string]bool{}
	for _, p := range parts {
		kind, from, _ := strings.Cut(p.Source, "/")
		toKind, to, _ := strings.Cut(p.Target, "/")
		if kind != toKind || (kind != "mesh" && kind != "material" && kind != "image") || !validPartID(from) || !validPartID(to) {
			return fmt.Errorf("%w: invalid model mapping %q to %q", assets.ErrUnsupported, p.Source, p.Target)
		}
		if sources[p.Source] || targets[p.Target] {
			return fmt.Errorf("%w: duplicate model mapping %q to %q", assets.ErrUnsupported, p.Source, p.Target)
		}
		sources[p.Source], targets[p.Target] = true, true
	}
	return nil
}

func (im *gltfImport) bindParts() error {
	if err := ValidateModelParts(im.s.Parts); err != nil {
		return err
	}
	byKey := make(map[string]ModelPart, len(im.s.Parts))
	for _, p := range im.s.Parts {
		byKey[p.Source] = p
	}
	stale := false
	im.visitParts(func(p ModelPart, id *string) {
		saved, ok := byKey[p.Source]
		if !ok || saved.Name != p.Name {
			stale = true
			return
		}
		_, *id, _ = strings.Cut(saved.Target, "/")
		delete(byKey, p.Source)
	})
	if stale || len(byKey) != 0 {
		return fmt.Errorf("%w: model parts changed, review the import settings again", assets.ErrUnsupported)
	}
	return nil
}
