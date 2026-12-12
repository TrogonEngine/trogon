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
	"slices"
	"strings"

	"github.com/trogonengine/trogon/contracts/assets"
	"github.com/trogonengine/trogon/plugins/assets/bake"
	"github.com/trogonengine/trogon/plugins/assets/bake/vfs"
)

type Item struct {
	Path     string
	ID       assets.GUID
	Importer string
}

func importer(name string) bake.Importer {
	for _, imp := range bake.DefaultImporters() {
		if slices.Contains(imp.Extensions(), strings.ToLower(path.Ext(name))) {
			return imp
		}
	}
	return nil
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
		m, err := meta(root, name)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if other, ok := seen[m.GUID]; ok {
			return fmt.Errorf("duplicate GUID in %s and %s", name, other)
		}
		seen[m.GUID] = name
		if imp := importer(name); imp != nil && m.Importer == "" {
			m.Importer = imp.Name()
		}
		out = append(out, Item{name, m.GUID, m.Importer})
		return nil
	})
	return out, err
}

func decode(ctx context.Context, root *os.Root, imp bake.Importer, name string, m *bake.Meta, data []byte) (outputs []bake.Output, err error) {
	defer func() {
		if v := recover(); v != nil {
			outputs = nil
			err = fmt.Errorf("import %s panicked: %v", name, v)
		}
	}()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	lim := assets.DefaultLimits()
	if int64(len(data)) > lim.MaxFileBytes {
		return nil, fmt.Errorf("%s exceeds import limit", name)
	}
	in := bake.NewImportContext(name, m.GUID, data, m.Settings, lim, func(p string) ([]byte, error) {
		if !valid(p) {
			return nil, fs.ErrInvalid
		}
		return read(root, p, lim.MaxFileBytes)
	})
	if err := imp.Import(ctx, in); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return in.Outputs(), nil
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
	if _, err := decode(ctx, root, imp, name, m, data); err != nil {
		return Item{}, err
	}
	side, err := m.Marshal()
	if err != nil {
		return Item{}, err
	}
	stage := ".import-" + m.GUID.String()
	if err := root.Mkdir(stage, 0700); err != nil {
		return Item{}, err
	}
	defer root.RemoveAll(stage)
	src := stage + "/source"
	if err := root.WriteFile(src, data, 0644); err != nil {
		return Item{}, err
	}
	if err := root.WriteFile(src+bake.MetaExt, side, 0644); err != nil {
		return Item{}, err
	}
	if err := ctx.Err(); err != nil {
		return Item{}, err
	}
	item := Item{name, m.GUID, m.Importer}
	if err := publish(root, src, name); err != nil {
		return Item{}, err
	}
	return item, nil
}

func publish(root *os.Root, from, to string) error {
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
