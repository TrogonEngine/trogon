package project

import (
	"os"
	"testing"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func TestAnimationFile(t *testing.T) {
	dir := t.TempDir()
	types := worldtest.NewTypes()
	var f AnimationFile
	c := entity.Clip{FPS: 30, Frames: 12, Tracks: []entity.Track{{Component: "worldtest.body", Field: "mass", Keys: []entity.Key{{Value: []byte("3")}}}}}
	if f.Save(dir, "../jump", c, types) == nil {
		t.Fatal("invalid filename")
	}
	if err := f.Save(dir, "jump", c, types); err != nil {
		t.Fatal(err)
	}
	loaded, got, err := OpenAnimation(dir, "jump")
	if err != nil || got.FPS != 30 {
		t.Fatal(err)
	}
	got.FPS = 60
	if err := loaded.Save(dir, "jump", got, types); err != nil {
		t.Fatal(err)
	}
	if f.Save(dir, "jump", c, types) == nil {
		t.Fatal("stale write")
	}
	if game, err := entity.Read(os.DirFS(dir), "animations/jump.clip"); err != nil || game.FPS != 60 {
		t.Fatal(err)
	}
}
