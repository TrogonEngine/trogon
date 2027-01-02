package browser

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// ReferenceKinds returns the schema reference types of assets in the
// project's assets directory. Refresh this snapshot when the asset index
// changes. No source or sidecar is written.
func ReferenceKinds(root *os.Root) (map[uuid.UUID]string, error) {
	return ReferenceKindsContext(context.Background(), root)
}

// ReferenceKindsContext allows a browser worker to cancel a refresh.
// A failed refresh never yields a partial index.
func ReferenceKindsContext(ctx context.Context, root *os.Root) (map[uuid.UUID]string, error) {
	items, err := ListContext(ctx, root)
	if err != nil {
		return nil, err
	}
	return ReferenceKindsFromList(ctx, root, items)
}

// ReferenceKindsFromList shares a complete ListContext snapshot with
// thumbnail and history jobs. Include off-page sources in items, since
// any one of them can collide with a derived GUID.
func ReferenceKindsFromList(ctx context.Context, root *os.Root, items []Item) (map[uuid.UUID]string, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(items) > 100000 { // ListContext traversal limit
		return nil, fmt.Errorf("too many files")
	}
	// Reserve all source IDs first, even for unsupported importers. A
	// copied sidecar must not shadow an embedded asset sorted before it.
	owners := make(map[assets.GUID]string, len(items))
	paths := make([]string, len(items))
	seen := make(map[string]bool, len(items))
	for i, item := range items {
		if !valid(item.Path) || item.ID.IsZero() {
			return nil, fmt.Errorf("invalid source %q", item.Path)
		}
		if other, ok := owners[item.ID]; ok {
			return nil, fmt.Errorf("duplicate GUID %s in %s and %s", item.ID, other, item.Path)
		}
		if seen[item.Path] {
			return nil, fmt.Errorf("duplicate asset path %q", item.Path)
		}
		seen[item.Path] = true
		owners[item.ID] = item.Path
		paths[i] = item.Path
	}
	if problems := bake.PathProblems(paths); len(problems) != 0 {
		return nil, errors.New(problems[0].String())
	}

	kinds := make(map[uuid.UUID]string, len(items))
	for _, item := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		kind, err := sourceKind(item)
		if err != nil {
			return nil, err
		}
		if kind == assets.KindInvalid {
			continue
		}
		kinds[item.ID.UUID()] = "asset:" + kind.String()
		if kind != assets.KindModel {
			continue
		}
		// The importer can omit empty meshes, generate a default material
		// and emit several texture classes for one image. Use its actual
		// outputs, retaining no decoded data between files.
		outputs, err := modelOutputs(ctx, root, item)
		if err != nil {
			return nil, err
		}
		for _, out := range outputs {
			if out.Name == "" {
				continue // the model owns the source GUID
			}
			if other, ok := owners[out.GUID]; ok {
				return nil, fmt.Errorf("duplicate GUID %s in %s#%s and %s", out.GUID, item.Path, out.Name, other)
			}
			owners[out.GUID] = item.Path + "#" + out.Name
			kinds[out.GUID.UUID()] = "asset:" + out.Kind.String()
		}
	}
	return kinds, nil
}

// Empty sources, LFS pointers and missing dependencies keep the editor's
// proxy. Their source GUID is known but we cannot infer any subasset IDs.
func modelOutputs(ctx context.Context, root *os.Root, item Item) ([]bake.Output, error) {
	imp, m, err := checkedImporter(root, item)
	if err != nil {
		return nil, err
	}
	data, err := read(root, item.Path, assets.DefaultLimits().MaxFileBytes)
	if err != nil {
		return nil, err
	}
	if len(data) == 0 || bytes.HasPrefix(data, []byte("version https://git-lfs")) {
		return nil, nil
	}
	out, err := decode(ctx, root, imp, item.Path, m, data)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return out, err
}

// Single-output sources need only the importer identity. Do not read
// every texture and audio file just to validate a reference.
func sourceKind(item Item) (assets.Kind, error) {
	imp := importer(item.Path)
	if imp == nil {
		switch item.Importer {
		case "raw":
			return assets.KindBlob, nil
		case "scene", "world.scene":
			switch strings.ToLower(path.Ext(item.Path)) {
			case ".scene", ".prefab":
				return assets.KindScene, nil
			}
		}
		return assets.KindInvalid, nil
	}
	if imp.Name() != item.Importer {
		return assets.KindInvalid, fmt.Errorf("%s: expected importer %q, got %q", item.Path, imp.Name(), item.Importer)
	}
	switch item.Importer {
	case "material":
		return assets.KindMaterial, nil
	case "texture":
		return assets.KindTexture, nil
	case "wgsl":
		return assets.KindShader, nil
	case "wav":
		return assets.KindBlob, nil
	case "gltf":
		return assets.KindModel, nil
	}
	return assets.KindInvalid, nil
}
