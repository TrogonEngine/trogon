// Package project opens an authored scene in a caller's editor application.
// A project is a directory of source files and their existing .meta sidecars.
package project

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/content/assets/bake"
	"github.com/trogonengine/trogon/content/assets/bake/vfs"
	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Scene binds an edit document to its source identity. Close the Document
// before shutting down the application.
type Scene struct {
	Root     string // Absolute project directory.
	Path     string // Slash-separated name relative to Root.
	GUID     assets.GUID
	Document *document.Document
}

// Open resolves root once, even when relative, so later saves and recovery
// stay in the same project. The caller starts app with the world plugin.
// name must identify a standalone .scene with an existing .meta sidecar.
func Open(app *core.App, root, name string, recovery document.Recovery) (*Scene, error) {
	root, meta, err := findScene(app, root, name)
	if err != nil {
		return nil, err
	}
	doc, err := document.OpenWithRecovery(app, root, name, recovery)
	if err != nil {
		return nil, err
	}
	return &Scene{Root: root, Path: name, GUID: meta.GUID, Document: doc}, nil
}

// findScene checks the name of a scene, and returns the absolute folder of
// the project and what the .meta file of the scene says.
func findScene(app *core.App, root, name string) (string, *bake.Meta, error) {
	if root == "" || path.Ext(name) != ".scene" || strings.Contains(name, "\\") || !filepath.IsLocal(name) {
		return "", nil, errors.New("expected a project root and a relative .scene path")
	}
	if app == nil || !app.HasResource[*world.Types]() {
		return "", nil, errors.New("project requires a started app with the world plugin")
	}
	root, err := filepath.Abs(root)
	if err != nil {
		return "", nil, err
	}
	dir, err := os.OpenRoot(root)
	if err != nil {
		return "", nil, err
	}
	defer dir.Close()
	tree := vfs.New(dir.FS())
	if err := tree.Check(name); err != nil {
		return "", nil, err
	}
	info, err := dir.Lstat(name)
	if err != nil {
		return "", nil, err
	}
	if !info.Mode().IsRegular() {
		return "", nil, fmt.Errorf("expected a regular scene file at %q", name)
	}
	meta, err := sceneMeta(dir, name)
	return root, meta, err
}

func sceneMeta(dir *os.Root, name string) (*bake.Meta, error) {
	info, err := dir.Lstat(name + bake.MetaExt)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("expected a regular .meta for %q", name)
	}
	data, err := vfs.New(dir.FS()).ReadFile(name + bake.MetaExt)
	if err != nil {
		return nil, err
	}
	meta, err := bake.ParseMeta(data)
	if err != nil {
		return nil, fmt.Errorf("%s.meta: %w", name, err)
	}
	if meta.Importer != "" && meta.Importer != "scene" && meta.Importer != "world.scene" {
		return nil, fmt.Errorf("%s.meta: unexpected importer %q", name, meta.Importer)
	}
	return meta, nil
}

// Play forks the current edit world, including unsaved changes, through the
// snapshot codec. The caller drives the app and destroys the returned world.
func (s *Scene) Play() (*core.World, error) {
	edit := s.Document.World()
	src, ok := world.StoreOf(edit)
	if !ok {
		return nil, errors.New("scene is closed")
	}
	app := edit.App()
	play, err := app.CreateWorld(core.WorldConfig{Name: PlayWorld(s.GUID), Mode: core.WorldPlay})
	if err != nil {
		return nil, err
	}
	dst, _ := world.StoreOf(play)
	if _, err := world.Clone(dst, src, core.SnapshotPersist, nil); err != nil {
		return nil, errors.Join(err, app.DestroyWorld(play))
	}
	clips, err := readSceneAnimations(s.Root, dst)
	if err != nil {
		return nil, errors.Join(err, app.DestroyWorld(play))
	}
	if len(clips) != 0 {
		play.SetDerivedResource(clips.NewPlayer())
	}
	if set, ok := play.Resource[*scripting.Bindings](); ok {
		scripts, err := readSceneScripts(s.Root, dst)
		if err == nil {
			err = bindScripts(set, scripts)
		}
		if err != nil {
			return nil, errors.Join(err, app.DestroyWorld(play))
		}
		if len(scripts) != 0 {
			dst.Propagate()
		}
	}
	return play, nil
}
