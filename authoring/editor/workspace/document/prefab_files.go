package document

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Resolve GUIDs from existing project sidecars. Opening or inspecting a
// prefab never imports it or creates a sidecar for it.
type prefabFiles struct {
	root   string
	assets map[uuid.UUID]sceneWrite
	types  *world.Types
	scenes []string
	parsed map[uuid.UUID]*world.Scene
	err    error
}

func (d *Document) projectDocuments() []*Document {
	var docs []*Document
	for _, w := range d.w.App().Worlds() {
		if peer, ok := Of(w); ok && peer.root == d.root && peer.w.Alive() {
			docs = append(docs, peer)
		}
	}
	return docs
}

func (d *Document) readPrefabs() (*prefabFiles, error) {
	return readPrefabFiles(d.root, d.w.App().MustResource[*world.Types](), d.peerPrefabWrites())
}

// pendingPrefab is a prefab write of an open document of the project.
type pendingPrefab struct {
	id    uuid.UUID
	write sceneWrite
}

func (d *Document) peerPrefabWrites() []pendingPrefab {
	var writes []pendingPrefab
	for _, peer := range d.projectDocuments() {
		for id, change := range peer.prefabWrites {
			writes = append(writes, pendingPrefab{id, change})
		}
	}
	return writes
}

// readPrefabFiles only reads files, so a background save can call it
// with the pending writes taken on the document thread.
func readPrefabFiles(dir string, types *world.Types, pending []pendingPrefab) (*prefabFiles, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	f := &prefabFiles{root: dir, assets: map[uuid.UUID]sceneWrite{}, parsed: map[uuid.UUID]*world.Scene{}, types: types}
	err = fs.WalkDir(root.FS(), ".", func(name string, e fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.IsDir() {
			if name != "." && strings.HasPrefix(e.Name(), ".") {
				return fs.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() {
			return nil
		}
		if filepath.Ext(name) == ".scene" {
			f.scenes = append(f.scenes, name)
			return nil
		}
		if filepath.Ext(name) != ".prefab" {
			return nil
		}
		meta := name + bake.MetaExt
		info, err := root.Lstat(meta)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s: expected a regular sidecar", meta)
		}
		raw, err := root.ReadFile(meta)
		if err != nil {
			return err
		}
		m, err := bake.ParseMeta(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", meta, err)
		}
		id := m.GUID.UUID()
		if old, ok := f.assets[id]; ok {
			return fmt.Errorf("duplicate prefab %s in %s and %s", id, old.path, name)
		}
		f.assets[id] = sceneWrite{path: filepath.Join(dir, name)}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, p := range pending {
		id, change := p.id, p.write
		disk, err := f.file(id)
		if err != nil {
			return nil, err
		}
		if disk.path != change.path || !bytes.Equal(disk.before, change.before) {
			return nil, fmt.Errorf("%s: %w", change.path, ErrExternal)
		}
		f.assets[id] = change
	}
	return f, nil
}

// Only read source bodies reached by expansion. An edit world retains
// one image per dependency, regardless of the size of the project.
func (f *prefabFiles) file(id uuid.UUID) (sceneWrite, error) {
	w, ok := f.assets[id]
	if !ok {
		return w, fmt.Errorf("missing prefab %s: %w", id, ErrExternal)
	}
	if w.before != nil {
		return w, nil
	}
	name, err := filepath.Rel(f.root, w.path)
	if err != nil {
		return w, err
	}
	data, err := os.OpenInRoot(f.root, name)
	if err != nil {
		return w, err
	}
	defer data.Close()
	w.before, err = io.ReadAll(data)
	if err != nil {
		return w, err
	}
	w.after = w.before
	f.assets[id] = w
	return w, nil
}

func (f *prefabFiles) source(id uuid.UUID) (*world.Scene, bool) {
	if p := f.parsed[id]; p != nil {
		return p, true
	}
	file, err := f.file(id)
	if err != nil {
		f.err = err
		return nil, false
	}
	p, err := f.parse(file.path, file.after)
	if err != nil {
		f.err = err
		return nil, false
	}
	f.parsed[id] = p
	return p, true
}

func (f *prefabFiles) parse(name string, data []byte) (*world.Scene, error) {
	if err := merge.CheckMarkers(data); err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	p, err := world.ParseScene(data, f.types, world.SceneMigrations())
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return p, nil
}

// CheckPrefabs reports [ErrExternal] if a prefab that the scene uses
// changed on disk since the document read it.
func (d *Document) CheckPrefabs() error {
	if d.files == nil {
		return nil
	}
	f, err := d.readPrefabs()
	if err != nil {
		return err
	}
	return d.checkSources(f)
}

// Check the sources that actually contributed to the edit world. A
// changed or missing source must not silently turn stale values into edits.
// One that only moved is the same: scenes name it by its GUID.
func (d *Document) checkSources(f *prefabFiles) error {
	return checkSources(d.usedSources(), f)
}

// usedSources copies the sources that contributed to the edit world:
// expansion adds to d.files on the document thread.
func (d *Document) usedSources() map[uuid.UUID]sceneWrite {
	if d.files == nil {
		return nil
	}
	used := make(map[uuid.UUID]sceneWrite, len(d.files.parsed))
	for id := range d.files.parsed {
		used[id] = d.files.assets[id]
	}
	return used
}

func checkSources(used map[uuid.UUID]sceneWrite, f *prefabFiles) error {
	for id, old := range used {
		now, err := f.file(id)
		if err != nil {
			return err
		}
		if !bytes.Equal(old.after, now.after) {
			return fmt.Errorf("prefab %s (%s) changed or missing: %w", id, now.path, ErrExternal)
		}
	}
	return nil
}
