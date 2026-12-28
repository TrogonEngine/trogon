package project

import (
	"errors"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/editor/document"
)

// Saved is a scene as it was last saved, for a program that plays it.
type Saved struct {
	GUID assets.GUID
	data []byte // the snapshot that Scene.Play would take
}

// ReadSaved reads the scene name of the project in root for playing. Unlike
// [Open] it keeps no document and writes nothing, so the project may be in a
// folder that can only be read, or open in Studio with unsaved edits. It
// takes the same names as Open, and finds what is wrong with the scene, so
// that a game can keep its world when it fails.
func ReadSaved(app *core.App, root, name string) (*Saved, error) {
	root, meta, err := findScene(app, root, name)
	if err != nil {
		return nil, err
	}
	sc, err := document.ReadSaved(app.MustResource[*world.Types](), root, name)
	if err != nil {
		return nil, err
	}
	w, err := app.CreateWorld(core.WorldConfig{Name: "saved:" + name, Mode: core.WorldEdit})
	if err != nil {
		return nil, err
	}
	s := &Saved{GUID: meta.GUID}
	st, _ := world.StoreOf(w)
	if _, err = world.Instantiate(st, sc, core.ScenePersist); err == nil {
		s.data = world.AppendWorld(nil, st, core.SnapshotPersist)
	}
	if err = errors.Join(err, app.DestroyWorld(w)); err != nil {
		return nil, err
	}
	return s, nil
}

// Play makes a world of the scene, like [Scene.Play]. The caller drives the
// app and destroys the world.
func (s *Saved) Play(app *core.App) (*core.World, error) {
	w, err := app.CreateWorld(core.WorldConfig{Name: PlayWorld(s.GUID), Mode: core.WorldPlay})
	if err != nil {
		return nil, err
	}
	st, _ := world.StoreOf(w)
	if err := world.LoadWorld(st, s.data, core.SnapshotPersist); err != nil {
		return nil, errors.Join(err, app.DestroyWorld(w))
	}
	return w, nil
}
