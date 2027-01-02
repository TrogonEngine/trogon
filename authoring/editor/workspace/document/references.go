package document

import (
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/internal/filestamp"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// projectIndex keeps what the scenes of a project refer to between two checks,
// so that a check only parses the files that changed. There is one per app.
type projectIndex struct {
	root   string
	refs   *world.RefIndex
	scenes map[string]*indexedScene // by path in the project
	last   uint64                   // key given to a scene
	parsed int                      // files, for the tests
}

type indexedScene struct {
	key   uuid.UUID
	stamp filestamp.Stamp
	sum   [32]byte
	// indexed says that refs holds the file, with these prefabs in it. An
	// open scene is taken from its world each time.
	indexed bool
	prefabs map[uuid.UUID][32]byte
}

func (d *Document) projectIndex() *projectIndex {
	app := d.w.App()
	x, ok := app.Resource[*projectIndex]()
	if !ok {
		x = new(projectIndex)
		app.SetResource(x)
	}
	if x.root != d.root {
		*x = projectIndex{root: d.root, refs: world.NewRefIndex(), scenes: map[string]*indexedScene{}}
	}
	return x
}

// references indexes the project, with the scenes that are not loaded and
// with unsaved edits. owner is the index's key of this scene, or zero. The
// index is good until the next call, and not for changing.
func (d *Document) references() (index *world.RefIndex, owner uuid.UUID, err error) {
	if d.root == "" {
		return nil, owner, fmt.Errorf("select an authored project entity")
	}
	f, err := d.readPrefabs()
	if err != nil {
		return nil, owner, err
	}
	open := map[string]*Document{}
	for _, peer := range d.projectDocuments() {
		if err := peer.checkSources(f); err != nil {
			return nil, owner, err
		}
		path, err := filepath.Abs(peer.path)
		if err != nil {
			return nil, owner, err
		}
		open[path] = peer
	}
	x := d.projectIndex()
	root, err := os.OpenRoot(d.root)
	if err != nil {
		return nil, owner, err
	}
	defer root.Close()
	listed := make(map[string]bool, len(f.scenes))
	for _, name := range f.scenes {
		listed[name] = true
	}
	for name, s := range x.scenes {
		if !listed[name] {
			x.refs.RemoveScene(s.key)
			delete(x.scenes, name)
		}
	}
	sums := map[uuid.UUID][32]byte{} // of the prefabs as they are now
	for _, name := range f.scenes {
		s := x.scenes[name]
		if s == nil {
			// Distinct keys also cover files without sidecars. References
			// use the entities' stable UUIDs.
			s = new(indexedScene)
			x.last++
			binary.BigEndian.PutUint64(s.key[8:], x.last)
			x.scenes[name] = s
		}
		data, err := s.read(root, name)
		if err != nil {
			return nil, owner, err
		}
		if peer := open[filepath.Join(d.root, name)]; peer != nil {
			if s.sum != peer.base {
				return nil, owner, fmt.Errorf("%s: %w", name, ErrExternal)
			}
			store, _ := world.StoreOf(peer.w)
			x.refs.SetScene(s.key, world.Capture(store, core.ScenePersist), f.types)
			s.indexed = false
			if peer == d {
				owner = s.key
			}
			continue
		}
		if s.indexed && samePrefabs(s.prefabs, f, sums) {
			continue
		}
		if data == nil {
			if data, err = root.ReadFile(name); err != nil {
				return nil, owner, err
			}
			s.sum = sha256.Sum256(data)
		}
		s.indexed, s.prefabs = false, map[uuid.UUID][32]byte{}
		x.parsed++
		err = x.refs.IndexFile(s.key, data, f.types, world.SceneMigrations(), func(id uuid.UUID) (*world.Scene, bool) {
			p, ok := f.source(id)
			if ok {
				s.prefabs[id] = prefabSum(f, id, sums)
			}
			return p, ok
		})
		if err != nil {
			return nil, owner, fmt.Errorf("%s: %w", name, err)
		}
		s.indexed = true
	}
	return x.refs, owner, nil
}

// read brings sum up to date. It returns the content if it had to read it.
func (s *indexedScene) read(root *os.Root, name string) ([]byte, error) {
	info, err := root.Stat(name)
	if err != nil {
		return nil, err
	}
	if s.stamp.Holds(info) {
		return nil, nil
	}
	stamp := filestamp.New(info)
	data, err := root.ReadFile(name)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256(data)
	s.indexed = s.indexed && s.sum == sum
	s.stamp, s.sum = stamp, sum
	return data, nil
}

// samePrefabs reports whether the prefabs in a scene are as they were.
func samePrefabs(used map[uuid.UUID][32]byte, f *prefabFiles, sums map[uuid.UUID][32]byte) bool {
	for id, old := range used {
		if _, err := f.file(id); err != nil || prefabSum(f, id, sums) != old {
			return false
		}
	}
	return true
}

// prefabSum is the digest of a prefab that f has read, with unsaved edits.
func prefabSum(f *prefabFiles, id uuid.UUID, sums map[uuid.UUID][32]byte) [32]byte {
	sum, ok := sums[id]
	if !ok {
		sum = sha256.Sum256(f.assets[id].after)
		sums[id] = sum
	}
	return sum
}
