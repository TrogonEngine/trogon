package project_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	anim "github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestSceneAnimationPlayback(t *testing.T) {
	t.Run("loop", func(t *testing.T) { scenePlayback(t, `{"clip":"travel","loop":true}`, []float32{0, 2, 4, 0, 2}) })
	t.Run("ping-pong", func(t *testing.T) {
		scenePlayback(t, `{"clip":"travel","loop":true,"ping_pong":true}`, []float32{0, 2, 4, 2, 0, 2})
	})
}

func scenePlayback(t *testing.T, link string, heights []float32) {
	root := filepath.Join(t.TempDir(), "game")
	must(t, project.CreateFrom(root, "Travel", "lift"))
	name := filepath.Join(root, project.FirstScene)
	src, err := os.ReadFile(name)
	must(t, err)
	src = bytes.Replace(src, []byte(`"gameplay.script": {"file": "scripts/lift.tmod"}`), []byte(`"gameplay.animation": `+link), 1)
	must(t, os.WriteFile(name, src, 0600))
	studio := core.NewApp(store.NewPlugin(), liftTypes{manual: true})
	game := core.NewApp(store.NewPlugin(), liftTypes{}, gameplay.Plugin{}, anim.Plugin{})
	for _, app := range []*core.App{studio, game} {
		must(t, app.Start())
		t.Cleanup(func() { must(t, app.Shutdown()) })
	}
	s, err := project.Open(studio, root, project.FirstScene, document.Recovery{})
	must(t, err)
	t.Cleanup(func() { must(t, s.Document.Close()) })
	if _, err := s.StartPreview(nil); err == nil || !strings.Contains(err.Error(), "travel") {
		t.Fatal("missing animation", err)
	}
	clip := anim.Clip{FPS: 60, Frames: 3, Tracks: []anim.Track{{Component: "world.transform", Field: "position", Keys: []anim.Key{{Value: []byte("[0,0,0]")}, {Frame: 2, Value: []byte("[0,4,0]")}}}}}
	var file project.AnimationFile
	must(t, file.Save(root, "travel", clip, game.MustResource[*world.Types]()))
	preview, err := s.StartPreview(nil)
	must(t, err)
	t.Cleanup(func() { must(t, preview.Stop()) })
	saved, err := project.ReadSaved(game, root, project.FirstScene)
	must(t, err)
	must(t, os.WriteFile(filepath.Join(root, "animations/travel.clip"), []byte("unfinished"), 0600))
	if _, err := project.ReadSaved(game, root, project.FirstScene); err == nil || len(game.Worlds()) != 0 {
		t.Fatal("accepted invalid clip or leaked world", err)
	}
	w, err := saved.Play(game)
	must(t, err)
	st, _ := world.StoreOf(w)
	read := func(st world.Store) float32 {
		for i := range st.Len() {
			h := st.At(i)
			if st.Has(h, gameplay.AnimationComponentID) {
				return st.Get(h, world.TransformComponentID).(*world.Transform).Position[1]
			}
		}
		t.Fatal("no linked object")
		return 0
	}
	driver := core.ManualDriver{}
	for i, want := range heights {
		must(t, preview.Step())
		must(t, driver.Step(game))
		if a, b := read(preview.Store()), read(st); a != want || b != want {
			t.Fatalf("tick %d preview %g game %g want %g", i+1, a, b, want)
		}
	}
	ed, _ := world.StoreOf(s.Document.World())
	if y := read(ed); y != .26 {
		t.Fatal("changed scene", y)
	}
}
