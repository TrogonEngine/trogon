package starter

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestAnimationCheckpoint(t *testing.T) {
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := filepath.Join(t.TempDir(), "game")
	check(project.CreateFrom(root, "Game", "lift"))
	src := `{"schema_version":1,"entities":[{"id":"0193a000-0000-7000-8000-000000000001","components":{"world.transform":{},"gameplay.animation":{"clip":"travel","loop":true}}}]}`
	check(os.WriteFile(filepath.Join(root, project.FirstScene), []byte(src), 0600))
	a := core.NewApp(store.NewPlugin(), gameplay.Plugin{}, entity.Plugin{})
	check(a.Start())
	defer a.Shutdown()
	var file project.AnimationFile
	clip := entity.Clip{FPS: 60, Frames: 3, Tracks: []entity.Track{{Component: "world.transform", Field: "position", Keys: []entity.Key{{Value: []byte("[0,0,0]")}, {Frame: 2, Value: []byte("[0,4,0]")}}}}}
	check(file.Save(root, "travel", clip, a.MustResource[*world.Types]()))
	saved, err := project.ReadSaved(a, root, project.FirstScene)
	check(err)
	target := filepath.Join(t.TempDir(), "travel.mark")
	session, err := (checkpointPaths{output: target}).open(true, false)
	check(err)
	g := &game{root: root, scene: project.FirstScene, checkpoint: session}
	g.sceneDigest, err = g.sourceDigest(g.scene, saved.AnimationNames())
	check(err)
	g.world, err = saved.Play(a)
	check(err)
	driver := core.ManualDriver{}
	check(driver.Step(a))
	check(g.saveCheckpoint("start"))
	restore, err := g.mark()
	check(err)
	check(a.DestroyWorld(g.world))
	g.world = nil
	check(restore())
	advance := func() {
		t.Helper()
		check(driver.Step(a))
		st, _ := world.StoreOf(g.world)
		if y := st.Get(st.At(0), world.TransformComponentID).(*world.Transform).Position[1]; y != 2 {
			t.Fatalf("resumed at y=%g", y)
		}
	}
	advance()
	check(a.DestroyWorld(g.world))
	g.world = nil
	g.checkpoint, err = (checkpointPaths{input: target}).open(true, false)
	check(err)
	check(g.resumeCheckpoint(a, saved))
	advance()
	clip.FPS = 30
	check(file.Save(root, "travel", clip, a.MustResource[*world.Types]()))
	g.checkpoint.output = filepath.Join(t.TempDir(), "stale.mark")
	if err := g.saveCheckpoint("stale"); err == nil {
		t.Fatal("saved a checkpoint with a changed clip")
	}
	g.sceneDigest, err = g.sourceDigest(g.scene, saved.AnimationNames())
	check(err)
	check(a.DestroyWorld(g.world))
	g.world = nil
	if err := g.resumeCheckpoint(a, saved); err == nil {
		t.Fatal("resumed a checkpoint with a changed clip")
	}
}
