// Package browser indexes source assets without running a mutating bake scan.
// Paths are slash separated and relative to the project's assets directory.
package browser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"
	"sync"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/vfs"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

type Item struct {
	Path     string
	ID       assets.GUID
	Importer string
}

// importers maps a lower-case extension to the first default importer
// that claims it. Importers are stateless values, built once.
var importers = sync.OnceValue(func() map[string]bake.Importer {
	m := map[string]bake.Importer{}
	for _, imp := range bake.DefaultImporters() {
		for _, ext := range imp.Extensions() {
			if _, ok := m[ext]; !ok {
				m[ext] = imp
			}
		}
	}
	return m
})

func importer(name string) bake.Importer {
	return importers()[strings.ToLower(path.Ext(name))]
}

func valid(name string) bool {
	return fs.ValidPath(name) && !strings.Contains(name, "\\") && !strings.HasPrefix(name, ".") && !strings.Contains(name, "/.") && !strings.HasSuffix(strings.ToLower(name), bake.MetaExt)
}

func read(root *os.Root, name string, maxSize int64) ([]byte, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSize {
		return nil, fmt.Errorf("invalid asset file %q", name)
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, maxSize+1))
	if int64(len(b)) > maxSize {
		return nil, fmt.Errorf("asset %q grew beyond limit", name)
	}
	return b, err
}

func meta(root *os.Root, name string) (*bake.Meta, error) {
	data, err := read(root, name+bake.MetaExt, 1<<20)
	if err != nil {
		return nil, err
	}
	return bake.ParseMeta(data)
}

// List never creates sidecars. Untracked sources stay available for import.
func List(root *os.Root) ([]Item, error) {
	return ListContext(context.Background(), root)
}

// ListContext bounds the traversal for both UI workers and agent requests.
func ListContext(ctx context.Context, root *os.Root) ([]Item, error) {
	return listItems(ctx, root, tracked)
}

// Lister reuses unchanged sidecars between listings. It is not safe for concurrent use.
type Lister struct{ items Memo[Item] }

// List is like ListContext, but remembers the last listing.
func (l *Lister) List(ctx context.Context, root *os.Root) ([]Item, error) {
	l.items.Next()
	return listItems(ctx, root, func(root *os.Root, name string) (Item, bool, error) {
		it, err := l.items.Get(root, name+bake.MetaExt, func() (Item, error) {
			item, _, err := tracked(root, name)
			return item, err
		})
		return it, it.Path != "", err
	})
}

func listItems(ctx context.Context, root *os.Root, lookup func(*os.Root, string) (Item, bool, error)) ([]Item, error) {
	n := 0
	var out []Item
	seen := map[assets.GUID]string{}
	err := fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		n++
		if n > 100000 {
			return fmt.Errorf("too many files")
		}
		if d.IsDir() && name != "." && strings.HasPrefix(d.Name(), ".") {
			return fs.SkipDir
		}
		if !d.Type().IsRegular() || !valid(name) {
			return nil
		}
		it, ok, err := lookup(root, name)
		if !ok || err != nil {
			return err
		}
		if other, ok := seen[it.ID]; ok {
			return fmt.Errorf("duplicate GUID in %s and %s", name, other)
		}
		seen[it.ID] = name
		out = append(out, it)
		return nil
	})
	return out, err
}

// tracked reads the item of the regular file name from its sidecar. It
// reports false for a file without one.
func tracked(root *os.Root, name string) (Item, bool, error) {
	m, err := meta(root, name)
	if errors.Is(err, fs.ErrNotExist) {
		return Item{}, false, nil
	}
	if err != nil {
		return Item{}, false, fmt.Errorf("%s: %w", name, err)
	}
	if imp := importer(name); imp != nil && m.Importer == "" {
		m.Importer = imp.Name()
	}
	return Item{name, m.GUID, m.Importer}, true, nil
}

// Find returns the item ListContext lists for name without walking the
// tree: false for a name that is not a tracked regular file. It does not
// look for another file with the same GUID.
func Find(root *os.Root, name string) (Item, bool, error) {
	if !valid(name) {
		return Item{}, false, nil
	}
	info, err := root.Lstat(name)
	if errors.Is(err, fs.ErrNotExist) {
		return Item{}, false, nil
	}
	if err != nil {
		return Item{}, false, err
	}
	if !info.Mode().IsRegular() {
		return Item{}, false, nil
	}
	return tracked(root, name)
}

// WalkOrder compares two slash-separated paths in the order ListContext
// lists them: directory by directory, each sorted by name.
func WalkOrder(a, b string) int {
	for {
		ah, at, amore := strings.Cut(a, "/")
		bh, bt, bmore := strings.Cut(b, "/")
		if c := strings.Compare(ah, bh); c != 0 || !amore || !bmore {
			if c == 0 && amore != bmore {
				if amore {
					return 1
				}
				return -1
			}
			return c
		}
		a, b = at, bt
	}
}

func decode(ctx context.Context, root *os.Root, imp bake.Importer, name string, m *bake.Meta, data []byte) ([]bake.Output, error) {
	outputs, _, err := decodeWarn(ctx, root, imp, name, m, data)
	return outputs, err
}

// decodeWarn is decode that also returns what the importer warns of. Paths
// in a file of assets/ start there, as they do for the baker.
func decodeWarn(ctx context.Context, root *os.Root, imp bake.Importer, name string, m *bake.Meta, data []byte) (outputs []bake.Output, warnings []string, err error) {
	defer func() {
		if v := recover(); v != nil {
			outputs = nil
			err = fmt.Errorf("import %s panicked: %v", name, v)
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	lim := assets.DefaultLimits()
	if int64(len(data)) > lim.MaxFileBytes {
		return nil, nil, fmt.Errorf("%s exceeds import limit", name)
	}
	file := name
	if assetRoot(name) == "assets" {
		if root, err = root.OpenRoot("assets"); err != nil {
			return nil, nil, err
		}
		defer root.Close()
		file = strings.TrimPrefix(name, "assets/")
	}
	in := bake.NewImportContext(file, m.GUID, data, m.Settings, lim, func(p string) ([]byte, error) {
		if !valid(p) {
			return nil, fs.ErrInvalid
		}
		return read(root, p, lim.MaxFileBytes)
	})
	if err := imp.Import(ctx, in); err != nil {
		return nil, nil, fmt.Errorf("%s: %w", name, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	return in.Outputs(), in.Warnings(), nil
}

// Import validates the complete source before publishing its GUID. A reader
// can only discover the pair after the source appears. Links are exclusive,
// so another writer winning the name cannot be overwritten.
func Import(ctx context.Context, root *os.Root, name string, data []byte) (Item, error) {
	imp := importer(name)
	if !valid(name) || imp == nil {
		return Item{}, fmt.Errorf("unsupported import path %q", name)
	}
	m := &bake.Meta{SchemaVersion: bake.MetaSchemaVersion, GUID: assets.NewGUID(), Importer: imp.Name()}
	return publishNew(ctx, root, imp, name, m, data)
}

func publish(root *os.Root, from, to string) error {
	if err := checkDestination(root, from, to); err != nil {
		return err
	}
	return publishLinks(root, from, to, true)
}

func checkDestination(root *os.Root, from, to string) error {
	if problems := bake.PathProblems([]string{to}); len(problems) > 0 {
		return fmt.Errorf("%s", problems[0].String())
	}
	entries, err := fs.ReadDir(root.FS(), path.Dir(to))
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := path.Join(path.Dir(to), entry.Name())
		if name == from || name == from+bake.MetaExt {
			continue
		}
		key := vfs.FoldKey(name)
		if key == vfs.FoldKey(to) || key == vfs.FoldKey(to+bake.MetaExt) {
			return fmt.Errorf("%s: %w", name, fs.ErrExist)
		}
	}
	return nil
}

func publishLinks(root *os.Root, from, to string, side bool) error {
	if !side {
		return root.Link(from, to)
	}
	if err := root.Link(from+bake.MetaExt, to+bake.MetaExt); err != nil {
		return err
	}
	if err := root.Link(from, to); err != nil {
		return errors.Join(err, root.Remove(to+bake.MetaExt))
	}
	return nil
}

// Move transfers both files without changing a sidecar byte. The caller
// serializes moves and refreshes the index only after success.
func Move(root *os.Root, item Item, to string) (Item, error) {
	from := item.Path
	if !valid(from) || !valid(to) || !strings.EqualFold(path.Ext(from), path.Ext(to)) {
		return item, fs.ErrInvalid
	}
	m, err := meta(root, from)
	if err != nil {
		return item, err
	}
	if m.GUID != item.ID {
		return item, fmt.Errorf("%s changed identity", from)
	}
	info, err := root.Lstat(from)
	if err != nil {
		return item, err
	}
	if !info.Mode().IsRegular() {
		return item, fs.ErrInvalid
	}
	if from == to {
		return item, nil
	}
	if err := publish(root, from, to); err != nil {
		return item, err
	}
	rollback := func(err error) error { return errors.Join(err, root.Remove(to), root.Remove(to+bake.MetaExt)) }
	if err := root.Remove(from); err != nil {
		return item, rollback(err)
	}
	if err := root.Remove(from + bake.MetaExt); err != nil {
		if restore := root.Link(to, from); restore != nil {
			return item, errors.Join(err, restore)
		}
		return item, rollback(err)
	}
	item.Path = to
	return item, nil
}
