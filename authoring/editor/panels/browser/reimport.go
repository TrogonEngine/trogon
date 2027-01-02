package browser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"io"
	"os"
	"path"

	"github.com/trogonengine/trogon/authoring/editor/internal/materialfile"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

type importReader struct {
	ctx context.Context
	src io.Reader
}

func (r importReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p[:min(len(p), 64<<10)])
}

// ReimportMaterial runs on the caller's asset worker. Serialize it with moves
// and edits. The optional progress callback runs on that same worker. Only
// replace the displayed thumbnail on success. The source rename notifies the
// normal file watcher, and never changes the existing sidecar or GUID.
func ReimportMaterial(ctx context.Context, root *os.Root, item Item, src io.Reader, progress func(string)) (*image.RGBA, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	imp := importer(item.Path)
	if !valid(item.Path) || imp == nil || imp.Name() != (bake.MaterialImporter{}).Name() {
		return nil, fmt.Errorf("%s is not a material", item.Path)
	}
	dir, err := root.OpenRoot(path.Dir(item.Path))
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	name := path.Base(item.Path)
	side, err := read(dir, name+bake.MetaExt, 1<<20)
	if err != nil {
		return nil, err
	}
	m, err := bake.ParseMeta(side)
	if err != nil {
		return nil, err
	}
	if m.GUID != item.ID || m.Importer != "" && m.Importer != imp.Name() {
		return nil, fmt.Errorf("%s: %w", item.Path, document.ErrExternal)
	}
	before, err := digest(dir, name)
	if err != nil {
		return nil, err
	}
	if progress != nil {
		progress("reading")
	}
	limit := assets.DefaultLimits().MaxFileBytes
	data, err := io.ReadAll(io.LimitReader(importReader{ctx, src}, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, assets.ErrLimit
	}
	if progress != nil {
		progress("converting")
	}
	outputs, err := decode(ctx, root, imp, item.Path, m, data)
	if err != nil {
		return nil, err
	}
	if progress != nil {
		progress("previewing")
	}
	index, err := ListContext(ctx, root)
	if err != nil {
		return nil, err
	}
	preview, err := thumbnail(ctx, root, item, index, data, outputs)
	if err != nil {
		return nil, err
	}
	err = materialfile.Publish(ctx, dir, name, data, func() (bool, error) {
		if progress != nil {
			progress("publishing")
		}
		current, err := digest(dir, name)
		if err != nil {
			return false, err
		}
		meta, err := read(dir, name+bake.MetaExt, 1<<20)
		if err != nil {
			return false, err
		}
		if current != before || !bytes.Equal(side, meta) {
			return false, fmt.Errorf("%s: %w", item.Path, document.ErrExternal)
		}
		return before != sha256.Sum256(data), nil
	})
	if err != nil {
		return nil, err
	}
	return preview, nil
}
