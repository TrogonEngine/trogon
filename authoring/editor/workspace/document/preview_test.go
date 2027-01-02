package document

import (
	"bytes"
	"errors"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// The preview and its Go source are independent. Ordinary document and
// world commands should agree that the displayed copy is read-only.
func TestGoPreviewCommands(t *testing.T) {
	app, root, _ := fixture(t)
	source := openRoom(t, app, root, false)
	src, _ := world.StoreOf(source.World())
	original, err := source.Snapshot()
	must(t, err)
	preview, err := NewPreview(app, src)
	must(t, err)
	before := position(preview)
	if err := preview.Edit("preview move", move(7)); !errors.Is(err, ErrPreview) {
		t.Fatalf("document edit: %v", err)
	}
	batch := &core.Batch{Author: core.Author{Kind: core.AuthorEditor}, Commands: []core.Command{move(7)}}
	w := preview.World()
	_, applyErr := w.Commands().Apply(batch)
	_, submitErr := w.Commands().Submit(batch)
	if core.CodeOf(applyErr) != core.CodeDenied || core.CodeOf(submitErr) != core.CodeDenied || position(preview) != before || w.Commands().Pending() != 0 || !w.ReadOnly() {
		t.Errorf("preview read-only=%t, position=%g -> %g, dirty=%t, pending=%d, Apply=%v Submit=%v", w.ReadOnly(), before, position(preview), preview.Dirty(), w.Commands().Pending(), applyErr, submitErr)
	}
	ws, err := preview.Fork("preview workspace")
	must(t, err)
	play, err := ws.Play("preview play")
	must(t, err)
	batch.Commands[0] = move(11)
	_, err = play.Commands().Apply(batch)
	must(t, err)
	clone, _ := world.StoreOf(play)
	obj, ok := clone.Lookup(move(0).Field.Entity)
	if !ok || clone.Get(obj, world.TransformComponentID).(*world.Transform).Position[0] != 11 || position(preview) == 11 {
		t.Fatal("play copy is not independent")
	}
	after, err := source.Snapshot()
	must(t, err)
	if !bytes.Equal(original, after) || source.Dirty() {
		t.Fatal("authored source changed")
	}
	must(t, app.DestroyWorld(play))
	must(t, ws.Discard())
	must(t, preview.Close())
}
