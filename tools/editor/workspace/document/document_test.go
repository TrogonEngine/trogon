package document

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func fixture(t *testing.T) (*core.App, string, []byte) {
	t.Helper()
	a := core.NewApp(store.NewPlugin())
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := a.Shutdown(); err != nil {
			t.Error(err)
		}
	})
	root := t.TempDir()
	b, err := os.ReadFile("testdata/room.scene")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "room.scene"), b, 0600); err != nil {
		t.Fatal(err)
	}
	return a, root, b
}
func openRoom(t *testing.T, a *core.App, root string, recoverEdits bool) *Document {
	t.Helper()
	d, err := Open(a, root, "room.scene", recoverEdits)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func move(x float32) core.Command {
	return core.SetField(uuid.MustParse("605d5733-5305-8f06-ac0d-941349190ef3"), world.TransformComponentID, 1, core.Vec3Value([3]float32{x, 0, 0}))
}
func position(d *Document) float32 {
	s, _ := world.StoreOf(d.World())
	e, _ := s.Lookup(move(0).Field.Entity)
	return s.Get(e, world.TransformComponentID).(*world.Transform).Position[0]
}
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func TestOpaqueIntegerPrecision(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	id := move(0).Field.Entity
	v := []byte(`{"seed":9007199254740993}`)
	must(t, d.SetOpaque("seed", id, "game.door", v))
	must(t, d.Save())
	must(t, d.Close())
	d = openRoom(t, a, root, false)
	defer d.Close()
	got, err := d.Opaque(id, "game.door")
	must(t, err)
	if !bytes.Equal(got, v) {
		t.Fatalf("stored %s, want %s", got, v)
	}
}

func TestEditorRoomRoundTrip(t *testing.T) {
	a, root, orig := fixture(t)
	d := openRoom(t, a, root, false)
	if d.World().Name() != "edit:room.scene" || d.Dirty() {
		t.Fatal("bad initial state")
	}
	must(t, d.Edit("drag", move(2), move(3)))
	if !d.Dirty() || d.Revision() != 1 || position(d) != 3 {
		t.Fatal("edit")
	}
	must(t, d.Undo())
	if d.Dirty() || position(d) != 1.5 || !errors.Is(d.Undo(), ErrHistory) {
		t.Fatal("undo")
	}
	must(t, d.Save())
	got, err := os.ReadFile(d.path)
	must(t, err)
	if !bytes.Equal(got, orig) {
		t.Fatal("round trip changed scene")
	}
	must(t, d.Redo())
	must(t, d.Save())
	got, err = os.ReadFile(d.path)
	must(t, err)
	if !bytes.Contains(got, []byte("game.door")) || d.Dirty() {
		t.Fatal("missing unknown component or dirty after save")
	}
	must(t, d.Undo())
	must(t, d.Edit("fork", move(4)))
	if !errors.Is(d.Redo(), ErrHistory) || !d.Dirty() {
		t.Fatal("redo branch or save marker crossed")
	}
}
func TestEditorExternalChange(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	must(t, d.Edit("move", move(3)))
	other := []byte("external changes")
	must(t, os.WriteFile(d.path, other, 0600))
	if !errors.Is(d.Save(), ErrExternal) || !d.Dirty() {
		t.Fatal("overwrote disk changes")
	}
	got, err := os.ReadFile(d.path)
	must(t, err)
	if !bytes.Equal(got, other) {
		t.Fatal("external bytes changed")
	}
	must(t, d.Close())
	if _, err := Open(a, root, "room.scene", true); err == nil {
		t.Fatal("opened invalid file")
	}
}
func TestEditorJournal(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	bad := move(5)
	bad.Field.Field = 999
	if err := d.Edit("bad", move(4), bad); err == nil || d.Dirty() || position(d) != 1.5 {
		t.Fatal("partial batch")
	}
	must(t, d.Edit("drag", move(2)))
	must(t, d.Save())
	must(t, d.Edit("move", move(3)))
	must(t, d.Edit("again", move(4)))
	must(t, d.Undo())
	must(t, d.Close())
	if _, err := Open(a, root, "room.scene", false); !errors.Is(err, ErrRecovery) {
		t.Fatalf("expected recovery prompt, got %v", err)
	}
	d = openRoom(t, a, root, true)
	if !d.Dirty() || position(d) != 3 {
		t.Fatal("recovery")
	}
	must(t, d.Undo())
	if d.Dirty() || position(d) != 2 {
		t.Fatal("lost marker")
	}
	must(t, d.Redo())
	must(t, d.Save())
	must(t, d.Close())
	d = openRoom(t, a, root, false)
	if d.Dirty() || position(d) != 3 {
		t.Fatal("reopened saved edit")
	}
}

func TestEditorReloadBarrier(t *testing.T) {
	a, root, original := fixture(t)
	d := openRoom(t, a, root, false)
	must(t, d.Edit("drag", move(2)))
	must(t, d.Save())
	must(t, d.Close())
	must(t, os.WriteFile(d.path, original, 0600))
	for range 2 {
		d = openRoom(t, a, root, false)
		if !errors.Is(d.Undo(), ErrHistory) {
			t.Fatal("undo crossed external reload")
		}
		must(t, d.Close())
	}
}

func TestEditorJournalWriteFailure(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	path := d.journal.path
	d.journal.path = filepath.Join(root, "missing", "journal")
	if d.Edit("drag", move(3)) == nil || !d.Dirty() || position(d) != 3 {
		t.Fatal("lost edit")
	}
	if d.Save() == nil || !d.Dirty() {
		t.Fatal("ignored journal failure")
	}
	d.journal.path = path
	must(t, d.Save())
	must(t, d.Undo())
	if position(d) != 1.5 {
		t.Fatal("failed to replay pending record")
	}
}

func TestUndoSpillsByBytes(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	limit := len(d.history.page)
	for i := range limit + 4 {
		must(t, d.Edit("drag", move(float32(i+2))))
	}
	must(t, d.Save())
	must(t, d.Close())
	d = openRoom(t, a, root, false)
	if d.history.first == 0 || d.Dirty() {
		t.Fatal("did not load last page")
	}
	first := d.history.first
	for range limit/2 + 10 {
		must(t, d.Undo())
	}
	if d.history.first >= first || position(d) != float32(limit/2-5) {
		t.Fatal("spill", d.history.first, position(d))
	}
	must(t, d.Redo())
	must(t, d.Edit("fork", move(9)))
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	if !errors.Is(d.Redo(), ErrHistory) || position(d) != 9 || !d.Dirty() {
		t.Fatal("fork after reload")
	}
	must(t, d.Undo())
	if position(d) != float32(limit/2-4) {
		t.Fatal("undo after fork", position(d))
	}
}
