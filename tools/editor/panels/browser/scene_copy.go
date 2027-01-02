package browser

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path"

	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// CopyScene writes data, the content of the scene from, as the new scene to.
// It gets a GUID and entity IDs of its own, as Duplicate gives them, and
// keeps the import settings. An empty to picks a free name beside from.
func CopyScene(ctx context.Context, root *os.Root, from, to string, data []byte, types *world.Types) (Item, error) {
	var err error
	if to == "" {
		if to, err = freeName(root, from, "copy"); err != nil {
			return Item{}, err
		}
	}
	if !valid(from) || !valid(to) || path.Ext(from) != ".scene" || path.Ext(to) != ".scene" || types == nil {
		return Item{}, fs.ErrInvalid
	}
	m, err := meta(root, from)
	if err != nil {
		return Item{}, err
	}
	if data, err = remint(ctx, root, data, types); err != nil {
		return Item{}, fmt.Errorf("%s: %w", from, err)
	}
	if err := root.MkdirAll(path.Dir(to), 0o755); err != nil {
		return Item{}, err
	}
	m.GUID = assets.NewGUID()
	return publishNew(ctx, root, importer(to), to, m, data)
}
