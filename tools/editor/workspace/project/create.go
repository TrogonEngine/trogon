package project

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"
	"uuid"

	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// FirstScene is the scene of a project made by Create.
const FirstScene = "scenes/main.scene"

// A new scene has something to see and to move: a floor, a cube and the sun.
// The meshes are the engine's own. The floor is dark, because the sun makes a
// light one white.
const (
	starterFloor = `    {
      "id": "%s",
      "components": {
        "world.name": {
          "text": "Floor"
        },
        "world.transform": {
          "position": [0, 0, 0],
          "scale": [5, 1, 5]
        },
        "gfx.mesh_instance": {
          "mesh": "0193a000-0000-7000-8000-000000000003",
          "color": [0.2, 0.21, 0.22, 1]
        }
      }
    }`
	starterSun = `    {
      "id": "%s",
      "components": {
        "world.name": {
          "text": "Sun"
        },
        "world.transform": {
          "position": [0, 4, 0],
          "rotation": [-0.4777144, -0.1591048, -0.08897131, 0.8593767]
        },
        "gfx.sun": {
          "shadows": true
        }
      }
    }`
	starterCube = `    {
      "id": "%s",
      "components": {
        "world.name": {
          "text": "Cube"
        },
        "world.transform": {
          "position": [0, 0.5, 0],
          "scale": [0.5, 0.5, 0.5]
        },
        "gfx.mesh_instance": {
          "mesh": "0193a000-0000-7000-8000-000000000001",
          "color": [0.7, 0.7, 0.7, 1]
        }
      }
    }`
)

// SceneName turns what a person types into the path of a scene. A bare name
// goes into the folder dir.
func SceneName(text, dir string) (string, error) {
	name := strings.TrimSpace(filepath.ToSlash(text))
	name = strings.TrimSuffix(name, ".scene")
	if name == "" || strings.HasSuffix(name, "/") {
		return "", errors.New("type a name")
	}
	if !strings.Contains(name, "/") {
		name = path.Join(dir, name)
	}
	name += ".scene"
	if strings.ContainsAny(name, "\\:*?\"<>|,") || strings.ContainsFunc(name, unicode.IsControl) || !filepath.IsLocal(name) || path.Clean(name) != name {
		return "", errors.New("use letters, digits, spaces, - and _ in the name")
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") {
			return "", errors.New("a name cannot start with a dot")
		}
	}
	return name, nil
}

// CreateScene writes a new scene with a floor, a cube and the sun, and its
// .meta file. It never replaces a file.
func CreateScene(root, name string) error {
	if path.Ext(name) != ".scene" || !filepath.IsLocal(name) {
		return fmt.Errorf("invalid scene name %q", name)
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer dir.Close()
	meta := bake.Meta{SchemaVersion: bake.MetaSchemaVersion, GUID: assets.GUID(uuid.New()), Importer: "world.scene"}
	side, err := meta.Marshal()
	if err != nil {
		return err
	}
	parts := []string{starterFloor, starterCube, starterSun}
	for i, part := range parts {
		parts[i] = fmt.Sprintf(part, uuid.NewV7())
	}
	data := "{\n  \"schema_version\": 1,\n  \"entities\": [\n" + strings.Join(parts, ",\n") + "\n  ]\n}\n"
	if _, err := dir.Lstat(name); err == nil {
		return fmt.Errorf("%s exists already", name)
	}
	if err := dir.MkdirAll(path.Dir(name), 0o755); err != nil {
		return err
	}
	// The .meta comes first: a scene without one cannot be opened.
	if err := createFile(dir, name+bake.MetaExt, side); err != nil {
		return err
	}
	if err := createFile(dir, name, []byte(data)); err != nil {
		return errors.Join(err, dir.Remove(name+bake.MetaExt))
	}
	return nil
}

// createFile writes a file that must not exist, or leaves nothing.
func createFile(dir *os.Root, name string, data []byte) error {
	f, err := dir.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return fmt.Errorf("%s exists already", name)
	}
	if err != nil {
		return err
	}
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return errors.Join(err, dir.Remove(name))
	}
	return nil
}

// newFolder reports whether dir can hold a new project.
func newFolder(dir string) error {
	files, err := os.ReadDir(dir)
	if err == nil && len(files) > 0 {
		return fmt.Errorf("the folder %s is not empty", filepath.Base(dir))
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Create makes a small project in dir, which must be new or empty: its
// settings, an assets folder and one scene to start from.
func Create(dir, name string) error {
	if err := newFolder(dir); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		return err
	}
	if err := CreateScene(dir, FirstScene); err != nil {
		return err
	}
	f, err := ReadSettings(dir)
	if err != nil {
		return err
	}
	s := f.Values
	s.Name, s.Startup.Scenes = name, []string{FirstScene}
	return f.Save(s)
}

// Is reports whether dir looks like a project: it has the settings file, or
// scenes in it or in its scenes folder.
func Is(dir string) bool {
	if info, err := os.Lstat(filepath.Join(dir, SettingsFile)); err == nil && info.Mode().IsRegular() {
		return true
	}
	for _, pattern := range []string{"*.scene", "scenes/*.scene"} {
		if found, _ := fs.Glob(os.DirFS(dir), pattern); len(found) > 0 {
			return true
		}
	}
	return false
}

// SceneFiles lists the scenes of the project in root that can be opened,
// sorted, and apart from them those without a .meta file.
func SceneFiles(root string) (ready, bare []string, err error) {
	dir, err := os.OpenRoot(root)
	if err != nil {
		return nil, nil, err
	}
	defer dir.Close()
	names, err := world.SceneFiles(dir, ".scene")
	if err != nil {
		return nil, nil, err
	}
	for _, name := range names {
		if info, err := dir.Lstat(name); err != nil || !info.Mode().IsRegular() {
			continue
		}
		if info, err := dir.Lstat(name + bake.MetaExt); err != nil || !info.Mode().IsRegular() {
			bare = append(bare, name)
			continue
		}
		ready = append(ready, name)
	}
	return ready, bare, nil
}
