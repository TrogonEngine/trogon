package project

import (
	"errors"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/content/mods/scripting"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// Saved is a scene as it was last saved, for a program that plays it.
type Saved struct {
	GUID       assets.GUID
	data       []byte // the snapshot that Scene.Play would take
	scripts    []sceneScript
	animations entity.Library
}

// AnimationNames lists the prepared clip dependencies for checkpoints.
func (s *Saved) AnimationNames() []string { return s.animations.Names() }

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
		s.scripts, err = readSceneScripts(root, st)
		if err == nil {
			s.animations, err = readSceneAnimations(root, st)
		}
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
	if err := s.BindAnimations(w); err != nil {
		return nil, errors.Join(err, app.DestroyWorld(w))
	}
	if len(s.scripts) > 0 {
		set, ok := w.Resource[*scripting.Bindings]()
		if !ok {
			return nil, errors.Join(errors.New("scene scripts require scripting.NewPlugin()"), app.DestroyWorld(w))
		}
		if err := bindScripts(set, s.scripts); err != nil {
			return nil, errors.Join(err, app.DestroyWorld(w))
		}
		st.Propagate()
	}
	return w, nil
}

// BindAnimations installs a fresh player over the prepared clip library.
// Restored component clocks are preserved when resuming a checkpoint.
func (s *Saved) BindAnimations(w *core.World) error {
	if len(s.animations) == 0 {
		return nil
	}
	if !w.HasResource[*entity.Player]() {
		return errors.New("scene animations require animation/entity.Plugin")
	}
	w.SetDerivedResource(s.animations.NewPlayer())
	return nil
}
