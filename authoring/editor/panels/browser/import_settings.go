package browser

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"fmt"
	"maps"
	"os"
	"path"

	"github.com/trogonengine/trogon/authoring/editor/internal/materialfile"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

// ImportSettings is what the sidecar of a source tells its importer. Values
// hold JSON; a missing one has the importer's default.
type ImportSettings struct {
	Values   map[string]jsontext.Value
	sidecar  []byte    // as it was read
	reviewed *[32]byte // source version shown in the part review
}

// Changed reports whether both would import a source in another way.
func (s ImportSettings) Changed(values map[string]jsontext.Value) bool {
	return !maps.EqualFunc(s.Values, values, func(a, b jsontext.Value) bool { return bytes.Equal(a, b) })
}

// ReadImportSettings reads the settings of an imported file.
func ReadImportSettings(root *os.Root, item Item) (ImportSettings, error) {
	if item.ID.IsZero() {
		return ImportSettings{}, fmt.Errorf("%s was never imported", path.Base(item.Path))
	}
	_, m, err := checkedImporter(root, item)
	if err != nil {
		return ImportSettings{}, err
	}
	side, err := read(root, item.Path+bake.MetaExt, 1<<20)
	if err != nil {
		return ImportSettings{}, err
	}
	out := ImportSettings{Values: map[string]jsontext.Value{}, sidecar: side}
	if len(m.Settings) > 0 {
		if err := json.Unmarshal(m.Settings, &out.Values); err != nil {
			return ImportSettings{}, err
		}
	}
	return out, nil
}

// Reimport imports the source with other settings and then keeps them in its
// sidecar. The GUID stays, so scenes go on using the file. When the importer
// refuses them nothing changes. The new sidecar tells the asset watcher to
// bake the file, also when the settings are the old ones. It returns what the
// importer warns of, and the settings to go back to are old.
func Reimport(ctx context.Context, root *os.Root, item Item, old ImportSettings, values map[string]jsontext.Value) (now ImportSettings, warnings []string, err error) {
	imp, m, err := checkedImporter(root, item)
	if err != nil {
		return now, nil, err
	}
	m.Settings = nil
	if len(values) > 0 {
		if m.Settings, err = json.Marshal(values, json.Deterministic(true)); err != nil {
			return now, nil, err
		}
	}
	side, err := m.Marshal()
	if err != nil {
		return now, nil, err
	}
	if len(side) > 1<<20 {
		return now, nil, fmt.Errorf("%s.meta: %w", item.Path, assets.ErrLimit)
	}
	data, err := read(root, item.Path, assets.DefaultLimits().MaxFileBytes)
	if err != nil {
		return now, nil, err
	}
	if old.reviewed != nil && sha256.Sum256(data) != *old.reviewed {
		return now, nil, fmt.Errorf("%s: %w", item.Path, document.ErrExternal)
	}
	if _, warnings, err = decodeWarn(ctx, root, imp, item.Path, m, data); err != nil {
		return now, nil, err
	}
	dir, err := root.OpenRoot(path.Dir(item.Path))
	if err != nil {
		return now, nil, err
	}
	defer dir.Close()
	base := path.Base(item.Path) + bake.MetaExt
	err = materialfile.Publish(ctx, dir, base, side, func() (bool, error) {
		if old.reviewed != nil {
			current, err := digest(dir, path.Base(item.Path))
			if err != nil {
				return false, err
			}
			if current != *old.reviewed {
				return false, fmt.Errorf("%s: %w", item.Path, document.ErrExternal)
			}
		}
		have, err := read(dir, base, 1<<20)
		if err == nil && !bytes.Equal(have, old.sidecar) {
			err = fmt.Errorf("%s: %w", item.Path+bake.MetaExt, document.ErrExternal)
		}
		return true, err
	})
	return ImportSettings{Values: values, sidecar: side, reviewed: old.reviewed}, warnings, err
}
