package browser

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Complete reports why the index may miss links: a file it could not read.
// Deleting with an incomplete index could drop a file still in use.
func (g *Dependencies) Complete() error { return g.incomplete }

// copied are files without an importer that a project still lists: their
// links are paths, so a plain copy works.
func copied(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".character", ".screen":
		return true
	}
	return false
}

// freeName returns name, or "stem 2.ext", "stem 3.ext" and so on: the first
// that no file or sidecar takes, compared as the baker folds names.
func freeName(root *os.Root, name, tag string) (string, error) {
	dir, base := path.Split(name)
	ext := path.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	for n := 1; n < 1000; n++ {
		try := name
		switch {
		case tag != "" && n == 1:
			try = dir + stem + " " + tag + ext
		case tag != "":
			try = fmt.Sprintf("%s%s %s %d%s", dir, stem, tag, n, ext)
		case n > 1:
			try = fmt.Sprintf("%s%s %d%s", dir, stem, n, ext)
		}
		err := checkDestination(root, "", try)
		if !errors.Is(err, fs.ErrExist) {
			return try, err
		}
	}
	return "", fmt.Errorf("%s: no free name", name)
}

// createNew writes a file that must not exist yet.
func createNew(root *os.Root, name string, data []byte) error {
	f, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, root.Remove(name))
	}
	return nil
}

// publishNew validates data as the source name with sidecar m and then
// publishes both, as Import does: the pair appears only once complete.
func publishNew(ctx context.Context, root *os.Root, imp bake.Importer, name string, m *bake.Meta, data []byte) (Item, error) {
	if imp != nil {
		if _, err := decode(ctx, root, imp, name, m, data); err != nil {
			return Item{}, err
		}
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
	if err := publish(root, src, name); err != nil {
		return Item{}, err
	}
	return Item{name, m.GUID, m.Importer}, nil
}

// readHost reads a file outside the project, up to the import limit.
func readHost(name string) ([]byte, error) {
	f, err := os.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	limit := assets.DefaultLimits().MaxFileBytes
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	if info.Size() > limit {
		return nil, fmt.Errorf("%s exceeds the import limit", name)
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("%s grew beyond the import limit", name)
	}
	return data, err
}

// ImportFile copies the file src from outside the project into the project
// folder dir and imports it: the copy gets a sidecar with a new GUID once
// its importer accepts it. A glTF's relative buffers and images are copied
// first, to the same relative paths; one already there with the same bytes
// is shared. Character presets and screens, which have no importer, are
// copied as they are. A taken name gets a number: "crate 2.png".
//
// It runs on an asset worker, serialized with the baker and other moves.
func ImportFile(ctx context.Context, root *os.Root, dir, src string) (Item, error) {
	base := filepath.Base(src)
	name := path.Join(dir, base)
	if !valid(name) || importer(name) == nil && !copied(name) {
		return Item{}, fmt.Errorf("%s: cannot import this kind of file", base)
	}
	data, err := readHost(src)
	if err != nil {
		return Item{}, err
	}
	if err := ctx.Err(); err != nil {
		return Item{}, err
	}
	if name, err = freeName(root, name, ""); err != nil {
		return Item{}, err
	}
	var made []string
	undo := func(err error) error {
		for _, f := range made {
			err = errors.Join(err, root.Remove(f))
		}
		return err
	}
	if character.IsSource(name) {
		links, err := pathLinks(name, data)
		if err != nil {
			return Item{}, fmt.Errorf("%s: %w", base, err)
		}
		folder := path.Dir(name)
		for _, l := range links {
			rel, ok := strings.CutPrefix(l.Target, folder+"/")
			if folder == "." {
				rel, ok = l.Target, true
			}
			if !ok {
				return Item{}, undo(fmt.Errorf("%s: %s is outside the model's folder", base, l.Target))
			}
			b, err := readHost(filepath.Join(filepath.Dir(src), filepath.FromSlash(rel)))
			if err != nil {
				return Item{}, undo(err)
			}
			if have, err := read(root, l.Target, assets.DefaultLimits().MaxFileBytes); err == nil {
				if !bytes.Equal(have, b) {
					return Item{}, undo(fmt.Errorf("%s: a different %s is already there", base, l.Target))
				}
				continue
			}
			if err := root.MkdirAll(path.Dir(l.Target), 0o755); err != nil {
				return Item{}, undo(err)
			}
			if err := createNew(root, l.Target, b); err != nil {
				return Item{}, undo(err)
			}
			made = append(made, l.Target)
		}
	}
	if copied(name) {
		if err := createNew(root, name, data); err != nil {
			return Item{}, err
		}
		return Item{Path: name}, nil
	}
	item, err := Import(ctx, root, name, data)
	if err != nil {
		return Item{}, undo(err)
	}
	return item, nil
}

// Duplicate copies a source next to itself as "name copy.ext" (then
// "name copy 2.ext"). A tracked copy gets a new GUID and keeps the
// importer and its settings, so the copy is imported the same way.
// References inside the copy are kept: GUIDs of other assets and paths
// relative to the folder resolve the same, and a glTF's subassets derive
// new GUIDs from the new one. A scene or prefab gets new entity and instance
// IDs when types is given (world.Scene.RemintChecked), so a copy can be
// instanced beside the original.
func Duplicate(ctx context.Context, root *os.Root, item Item, types *world.Types) (Item, error) {
	if !valid(item.Path) {
		return Item{}, fs.ErrInvalid
	}
	data, err := read(root, item.Path, assets.DefaultLimits().MaxFileBytes)
	if err != nil {
		return Item{}, err
	}
	to, err := freeName(root, item.Path, "copy")
	if err != nil {
		return Item{}, err
	}
	if item.ID.IsZero() {
		if _, err := root.Lstat(item.Path + bake.MetaExt); !errors.Is(err, fs.ErrNotExist) {
			return Item{}, fmt.Errorf("%s changed identity", item.Path)
		}
		if err := createNew(root, to, data); err != nil {
			return Item{}, err
		}
		return Item{Path: to}, nil
	}
	m, err := meta(root, item.Path)
	if err != nil {
		return Item{}, err
	}
	if m.GUID != item.ID {
		return Item{}, fmt.Errorf("%s changed identity", item.Path)
	}
	switch strings.ToLower(path.Ext(item.Path)) {
	case ".scene", ".prefab":
		if types != nil {
			if data, err = remint(ctx, root, data, types); err != nil {
				return Item{}, fmt.Errorf("%s: %w", item.Path, err)
			}
		}
	}
	m.GUID = assets.NewGUID()
	// Duplicates keep the tags and part assignments, but exported names
	// must remain unique across the project.
	m.Symbol = ""
	if item.Importer == "gltf" && len(m.Settings) > 0 {
		var settings bake.GLTFSettings
		if err = json.Unmarshal(m.Settings, &settings); err != nil {
			return Item{}, err
		}
		if len(settings.Parts) > 0 {
			for i := range settings.Parts {
				settings.Parts[i].Symbol = ""
			}
			if m.Settings, err = json.Marshal(settings); err != nil {
				return Item{}, err
			}
		}
	}
	return publishNew(ctx, root, importer(item.Path), to, m, data)
}

// remint gives a scene's entities and instances new IDs; see Duplicate.
func remint(ctx context.Context, root *os.Root, data []byte, types *world.Types) ([]byte, error) {
	sc, err := world.ParseScene(data, types, world.SceneMigrations())
	if err != nil {
		return nil, err
	}
	items, err := ListContext(ctx, root)
	if err != nil {
		return nil, err
	}
	paths := map[uuid.UUID]string{}
	for _, it := range items {
		paths[it.ID.UUID()] = it.Path
	}
	prefab := func(g uuid.UUID) (*world.Scene, bool) {
		p, ok := paths[g]
		if !ok {
			return nil, false
		}
		b, err := read(root, p, assets.DefaultLimits().MaxFileBytes)
		if err != nil {
			return nil, false
		}
		ps, err := world.ParseScene(b, types, world.SceneMigrations())
		return ps, err == nil
	}
	ids := func(g uuid.UUID) ([]uuid.UUID, bool) {
		ps, ok := prefab(g)
		if !ok {
			return nil, false
		}
		flat, _, err := world.Expand(ps, prefab, types)
		if err != nil {
			return nil, false
		}
		out := make([]uuid.UUID, len(flat.Entities))
		for i, e := range flat.Entities {
			out[i] = e.ID
		}
		return out, true
	}
	if _, err := sc.RemintChecked(uuid.NewV4, ids); err != nil {
		return nil, err
	}
	return world.MarshalScene(sc, types)
}

// Trashed is a source in the project's trash: a .trash-<id> folder at the
// root of the project, which the index and the baker skip.
type Trashed struct {
	Item Item   // where it was
	Path string // the source in the trash; its sidecar is beside it
}

// Trash moves a source and its sidecar into the trash, where [Restore] can
// bring them back. Nothing is deleted for good. It refuses while index, a
// fresh [Inspect] of root, lists a consumer of the source or could not read
// every file. A tracked source also goes through [Archive], which looks for
// its GUID and its subassets' in every document once more.
func Trash(ctx context.Context, root *os.Root, item Item, index *Dependencies) (Trashed, error) {
	if err := index.Complete(); err != nil {
		return Trashed{}, err
	}
	if users := index.Consumers[item.Path]; len(users) > 0 {
		return Trashed{}, fmt.Errorf("%s is used by %s", item.Path, users[0].From)
	}
	if !item.ID.IsZero() {
		dst, err := Archive(ctx, root, item, nil)
		return Trashed{item, dst}, err
	}
	if !valid(item.Path) {
		return Trashed{}, fs.ErrInvalid
	}
	if _, err := root.Lstat(item.Path + bake.MetaExt); !errors.Is(err, fs.ErrNotExist) {
		return Trashed{}, fmt.Errorf("%s changed identity", item.Path)
	}
	info, err := root.Lstat(item.Path)
	if err != nil {
		return Trashed{}, err
	}
	if !info.Mode().IsRegular() {
		return Trashed{}, fs.ErrInvalid
	}
	dir := ".trash-" + uuid.NewV4().String()
	if err := root.Mkdir(dir, 0700); err != nil {
		return Trashed{}, err
	}
	dst := dir + "/" + path.Base(item.Path)
	if err := root.Link(item.Path, dst); err != nil {
		return Trashed{}, errors.Join(err, root.Remove(dir))
	}
	if err := root.Remove(item.Path); err != nil {
		return Trashed{}, errors.Join(err, root.Remove(dst), root.Remove(dir))
	}
	return Trashed{item, dst}, nil
}

// Restore puts a trashed source and its sidecar back at their old path,
// if the folder is still there and nothing took the name since, and then
// removes the emptied trash folder. The GUID is the same as before.
func Restore(root *os.Root, t Trashed) (Item, error) {
	dir := path.Dir(t.Path)
	if !strings.HasPrefix(dir, ".trash-") || strings.Contains(dir, "/") || path.Base(t.Path) != path.Base(t.Item.Path) || !valid(t.Item.Path) {
		return Item{}, fs.ErrInvalid
	}
	side := !t.Item.ID.IsZero()
	if side {
		m, err := meta(root, t.Path)
		if err != nil {
			return Item{}, err
		}
		if m.GUID != t.Item.ID {
			return Item{}, fmt.Errorf("the trashed %s changed identity", t.Item.Path)
		}
	}
	if err := checkDestination(root, "", t.Item.Path); err != nil {
		return Item{}, err
	}
	if err := publishLinks(root, t.Path, t.Item.Path, side); err != nil {
		return Item{}, err
	}
	// The source is back. A link left in the trash does no harm.
	if root.Remove(t.Path) == nil && (!side || root.Remove(t.Path+bake.MetaExt) == nil) {
		_ = root.Remove(dir)
	}
	return t.Item, nil
}
