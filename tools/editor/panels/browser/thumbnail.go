package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"os"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// Size is the width and height of a preview, enough for a sharp picture on a
// screen with two pixels for each point.
const Size = 96

// Thumbnail uses the actual importer to validate the source and its settings.
// Rasterization is CPU-only and runs on the browser worker.
func Thumbnail(ctx context.Context, root *os.Root, item Item) (*image.RGBA, error) {
	return ThumbnailFromList(ctx, root, item, nil)
}

// ThumbnailFromList reuses the full browser index for off-page dependencies.
// Pass nil to resolve the index lazily for a single standalone thumbnail.
func ThumbnailFromList(ctx context.Context, root *os.Root, item Item, index []Item) (*image.RGBA, error) {
	data, outputs, err := load(ctx, root, item)
	if err != nil {
		return nil, err
	}
	return thumbnail(ctx, root, item, index, data, outputs)
}

func thumbnail(ctx context.Context, root *os.Root, item Item, index []Item, data []byte, outputs []bake.Output) (*image.RGBA, error) {
	lim := assets.DefaultLimits()
	dst := image.NewRGBA(image.Rect(0, 0, Size, Size))
	for _, o := range outputs {
		switch {
		case o.Kind == assets.KindMaterial && o.GUID == item.ID:
			_, mat, err := assets.DecodeMaterial(o.Data, lim)
			if err != nil {
				return nil, err
			}
			maps, err := sampleMaps(ctx, root, mat, index)
			if err != nil {
				return nil, err
			}
			return maps.render(ctx, mat, dst)
		case o.Kind == assets.KindTexture && o.GUID == item.ID:
			src, _, err := image.Decode(bytes.NewReader(data))
			if err != nil {
				return nil, err
			}
			return fit(src), nil
		case o.Kind == assets.KindModel, o.Kind == assets.KindMesh:
			parts, err := modelParts(outputs)
			if errors.Is(err, errNoMesh) {
				return nil, ErrNoPreview
			}
			if err != nil {
				return nil, err
			}
			return dst, drawParts(ctx, dst, parts)
		}
	}
	return nil, fmt.Errorf("no preview for %s", item.Path)
}

func checkedImporter(root *os.Root, item Item) (bake.Importer, *bake.Meta, error) {
	if !valid(item.Path) {
		return nil, nil, fmt.Errorf("invalid asset path")
	}
	m, err := meta(root, item.Path)
	if err != nil {
		return nil, nil, err
	}
	imp := importer(item.Path)
	if imp == nil || m.GUID != item.ID || m.Importer != "" && m.Importer != imp.Name() {
		return nil, nil, fmt.Errorf("unsupported or changed asset %s", item.Path)
	}
	return imp, m, nil
}

func load(ctx context.Context, root *os.Root, item Item) ([]byte, []bake.Output, error) {
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	imp, m, err := checkedImporter(root, item)
	if err != nil {
		return nil, nil, err
	}
	data, err := read(root, item.Path, assets.DefaultLimits().MaxFileBytes)
	if err != nil {
		return nil, nil, err
	}
	outputs, err := decode(ctx, root, imp, item.Path, m, data)
	if err != nil {
		return nil, nil, err
	}
	return data, outputs, nil
}

// Mesh rechecks the sidecar before resolving the first glTF subasset.
func Mesh(ctx context.Context, root *os.Root, item Item) ([]bake.Output, assets.AABB, error) {
	_, outputs, err := load(ctx, root, item)
	if err == nil {
		for _, o := range outputs {
			if o.Kind == assets.KindMesh && o.GUID == assets.DeriveGUID(item.ID, assets.KindMesh, "mesh/0") {
				_, m, err := assets.DecodeMesh(o.Data, assets.DefaultLimits())
				if err != nil {
					return nil, assets.AABB{}, err
				}
				return outputs, m.Bounds, nil
			}
		}
		err = fmt.Errorf("no mesh/0 for %s", item.Path)
	}
	return nil, assets.AABB{}, err
}
