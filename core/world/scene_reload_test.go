package world

import (
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/assets"
	"github.com/trogonengine/trogon/core/contracts/world"
)

func TestSceneRebuildDiscardsBufferedDeletesOnlyOnSuccess(t *testing.T) {
	app := core.NewApp(New())
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = app.Shutdown() })
	w, err := app.CreateWorld(core.WorldConfig{Name: "scene", Mode: core.WorldPlay})
	if err != nil {
		t.Fatal(err)
	}
	r := app.MustResource[*registry]()
	l := &r.worlds[0]
	l.scene = &sceneBinding{}
	defer func() { l.scene = nil }()
	id := uuid.UUID{1}
	if _, err := l.s.Spawn(id); err != nil {
		t.Fatal(err)
	}
	buf, _ := world.BufferOf(w)
	buf.Destroy(world.RefID(id))
	scene := &assets.Scene{Container: &assets.Container{
		Kind: assets.KindScene, FormatVersion: SceneFormatVersion,
		Chunks: []assets.Chunk{{Tag: ChunkWorld()}},
	}}
	if err := r.rebuild(l, scene); err == nil || buf.Len() != 1 {
		t.Fatalf("invalid scene: err = %v, buffered = %d", err, buf.Len())
	}
	scene.Container.Chunks[0].Data = world.AppendWorld(nil, l.s, core.BakedPersist)
	if err := r.rebuild(l, scene); err != nil {
		t.Fatal(err)
	}
	buf.Flush(l.s, 0)
	if _, ok := l.s.Lookup(id); !ok {
		t.Fatal("buffered deletion removed the replacement entity")
	}
}
