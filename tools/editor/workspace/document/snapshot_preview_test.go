package document

import (
	"bytes"
	"errors"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestSnapshotPreviewKeepsUnknownComponentsAndUndoHistory(t *testing.T) {
	app, root, _ := fixture(t)
	d := openRoom(t, app, root, false)
	must(t, d.Edit("unsaved", move(2)))
	revision := d.Revision()
	tmp, err := app.CreateWorld(core.WorldConfig{Name: "preview", Mode: core.WorldEdit})
	must(t, err)
	src, _ := world.StoreOf(d.World())
	dst, _ := world.StoreOf(tmp)
	_, err = world.Clone(dst, src, core.ScenePersist, nil)
	must(t, err)
	cmds := []core.Command{move(4)}
	_, err = tmp.Commands().Apply(&core.Batch{Author: core.Author{Kind: core.AuthorAgent}, Commands: cmds})
	must(t, err)
	preview, err := d.SnapshotPreview(tmp, cmds)
	must(t, err)
	if d.Revision() != revision || position(d) != 2 || !bytes.Contains(preview, []byte("game.door")) {
		t.Fatal("preview changed source or lost an unknown component")
	}
	must(t, app.DestroyWorld(tmp))
	for _, invalid := range []*core.World{nil, tmp, d.World()} {
		if _, err := d.SnapshotPreview(invalid, cmds); err == nil {
			t.Fatal("accepted invalid preview source")
		}
	}
	must(t, d.Undo())
	if d.Dirty() || !errors.Is(d.Undo(), ErrHistory) {
		t.Fatal("preview added history")
	}
	must(t, d.Redo())
	must(t, d.Edit("approve", cmds...))
	accepted, err := d.Snapshot()
	must(t, err)
	if !bytes.Equal(preview, accepted) {
		t.Fatal("preview and accepted snapshots differ")
	}
}
