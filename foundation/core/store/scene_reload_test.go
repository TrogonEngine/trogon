package store

import (
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestSceneRebuildDiscardsBufferedDeletesOnlyOnSuccess(t *testing.T) {
	app := core.NewApp(NewPlugin())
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

// TestSceneRebuildKeepsCheckpoints: a world that shows a baked scene can
// be checkpointed and restored like any other.
func TestSceneRebuildKeepsCheckpoints(t *testing.T) {
	app := core.NewApp(NewPlugin())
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
	if _, err := l.s.Spawn(uuid.UUID{1}); err != nil {
		t.Fatal(err)
	}
	if err := r.rebuild(l, &assets.Scene{Container: &assets.Container{
		Kind: assets.KindScene, FormatVersion: SceneFormatVersion,
		Chunks: []assets.Chunk{{Tag: ChunkWorld(), Data: world.AppendWorld(nil, l.s, core.BakedPersist)}},
	}}); err != nil {
		t.Fatal(err)
	}
	hash := w.StateHash()
	c, err := w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.s.Spawn(uuid.UUID{2}); err != nil {
		t.Fatal(err)
	}
	if err := w.RestoreResources(c); err != nil {
		t.Fatal(err)
	}
	if w.StateHash() != hash {
		t.Fatal("the restored world differs from the scene's")
	}
}
