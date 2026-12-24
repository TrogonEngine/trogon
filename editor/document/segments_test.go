package document

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func readPart(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	must(t, err)
	return b
}

func TestJournalRotation(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	j := &d.journal
	must(t, d.Edit("one", move(2)))
	must(t, d.Save())
	first := readPart(t, j.path)
	second := j.path + partSuffix(j.end)
	must(t, d.Edit("two", move(3)))
	must(t, SaveAll([]*Document{d}))
	must(t, d.Save())
	if len(j.segments) != 2 || j.segments[1].Revision != d.current || j.segments[1].Base != d.base || j.segments[1].Count != 2 {
		t.Fatal(j.segments)
	}
	saved := d.current
	tail := j.path + partSuffix(j.end)
	if _, err := os.Stat(tail); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("empty tail created", err)
	}
	two := readPart(t, second)
	must(t, d.Undo())
	must(t, d.Undo())
	must(t, d.Redo())
	must(t, d.Close())
	if !bytes.Equal(first, readPart(t, j.path)) || !bytes.Equal(two, readPart(t, second)) {
		t.Fatal("sealed bytes changed")
	}
	d = openRoom(t, a, root, true)
	if position(d) != 2 || !d.Dirty() {
		t.Fatal("replay crossed the wrong revision")
	}
	must(t, d.Redo())
	if d.Dirty() || d.current != saved || position(d) != 3 {
		t.Fatal("redo lost saved revision")
	}
	must(t, d.Undo())
	must(t, d.Edit("branch", move(4)))
	must(t, d.Save())
	must(t, d.Close())
	d = openRoom(t, a, root, false)
	if position(d) != 4 || d.Dirty() {
		t.Fatal("reopen after branch")
	}
	must(t, d.Undo())
	if position(d) != 2 {
		t.Fatal("wrong branch")
	}
	must(t, d.Close())
}

func TestJournalRotatedOrphanAndTornTail(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	for i := 2; i <= 3; i++ {
		must(t, d.Edit("save", move(float32(i))))
		must(t, d.Save())
	}
	j := &d.journal
	start := j.tail()
	must(t, d.Edit("four", move(4)))
	must(t, d.Edit("five", move(5)))
	must(t, d.Close())
	tail := j.path + partSuffix(start)
	must(t, os.Truncate(tail, j.end-start-12))
	must(t, os.Rename(d.path, filepath.Join(root, "other.scene")))
	d, err := OpenWithRecovery(a, root, "other.scene", Recovery{From: "room.scene", Safe: true})
	must(t, err)
	if position(d) != 4 || d.report.Record != 4 {
		t.Fatal(position(d), d.report)
	}
	archive := readPart(t, filepath.Join(filepath.Dir(j.path), "archive", d.report.Archive))
	original := append(readPart(t, j.path), readPart(t, j.path+partSuffix(j.segments[0].End))...)
	original = append(original, readPart(t, tail)...)
	if !bytes.Equal(archive, original) {
		t.Fatal("archive missing saved history or torn record")
	}
	must(t, d.Undo())
	if d.Dirty() || position(d) != 3 {
		t.Fatal("lost last save")
	}
	must(t, d.Undo())
	if position(d) != 2 {
		t.Fatal("lost earlier save")
	}
	must(t, d.Close())
}

func TestJournalRotationConflict(t *testing.T) {
	a, root, original := fixture(t)
	d := openRoom(t, a, root, false)
	must(t, d.Edit("one", move(2)))
	future := d.journal.path + partSuffix(d.journal.end)
	must(t, os.WriteFile(future, []byte("external"), 0600))
	if err := d.Save(); !errors.Is(err, ErrExternal) || !d.Dirty() || !bytes.Equal(readPart(t, d.path), original) {
		t.Fatal("save consumed stale successor", err)
	}
	must(t, os.Remove(future))
	must(t, d.Save())
	must(t, d.Close())
	data := readPart(t, d.journal.path)
	must(t, os.WriteFile(d.journal.path, append(data, '\n'), 0600))
	if _, err := OpenWithRecovery(a, root, "room.scene", Recovery{Safe: true}); !errors.Is(err, ErrExternal) {
		t.Fatal("sealed file changed", err)
	}
}

func TestJournalLegacyRotation(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	must(t, d.Edit("old", move(2)))
	must(t, d.Save())
	must(t, d.Close())
	legacy, err := json.Marshal(marker{Base: d.base, Count: 1})
	must(t, err)
	must(t, os.WriteFile(d.journal.path+".base", legacy, 0600))
	d = openRoom(t, a, root, false)
	must(t, d.Edit("second", move(3)))
	must(t, d.Save())
	if len(d.journal.segments) != 1 || d.journal.segments[0].Count != 2 {
		t.Fatal("failed legacy adoption")
	}
	must(t, d.Edit("third", move(4)))
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	for _, want := range []float32{3, 2, 1.5} {
		must(t, d.Undo())
		if position(d) != want {
			t.Fatal("legacy undo", want)
		}
	}
	must(t, d.Close())
}

func TestSaveAllSealsCleanUndo(t *testing.T) {
	a, root, original := fixture(t)
	d := openRoom(t, a, root, false)
	must(t, d.Edit("temporary", move(2)))
	must(t, d.Undo())
	must(t, SaveAll([]*Document{d}))
	must(t, d.Close())
	if !bytes.Equal(original, readPart(t, d.path)) {
		t.Fatal("rewrote clean document")
	}
	d = openRoom(t, a, root, false)
	must(t, d.Redo())
	if position(d) != 2 || !d.Dirty() {
		t.Fatal("lost redo")
	}
	must(t, d.Close())
}

func TestDiscardChangesRollback(t *testing.T) {
	a, root, _ := fixture(t)
	first := openRoom(t, a, root, false)
	other, dir, _ := fixture(t)
	second := openRoom(t, other, dir, false)
	must(t, first.Edit("save", move(2)))
	must(t, first.Save())
	must(t, first.Edit("discard", move(3)))
	must(t, second.Edit("discard", move(4)))
	tail := first.journal.path + partSuffix(first.journal.tail())
	pending := readPart(t, tail)
	changing := second.journal.path
	before := readPart(t, changing)
	beforePublish = func(path string) {
		if path == changing {
			must(t, os.WriteFile(path, []byte("another writer"), 0600))
		}
	}
	t.Cleanup(func() { beforePublish = nil })
	if err := DiscardChanges(first, second); !errors.Is(err, ErrExternal) {
		t.Fatal("did not catch concurrent modification", err)
	}
	beforePublish = nil
	if !bytes.Equal(readPart(t, tail), pending) || string(readPart(t, changing)) != "another writer" {
		t.Fatal("lost pending records or overwrote a concurrent change")
	}
	must(t, os.WriteFile(changing, before, 0600))
	must(t, DiscardChanges(first, second))
	must(t, first.Close())
	must(t, second.Close())
	if len(readPart(t, tail)) != 0 || len(readPart(t, changing)) != 0 {
		t.Fatal("pending records remain")
	}
	archives, err := filepath.Glob(filepath.Join(filepath.Dir(tail), "archive", "*.log"))
	must(t, err)
	if len(archives) != 1 || !bytes.HasSuffix(readPart(t, archives[0]), pending) {
		t.Fatal("missing archive", archives)
	}
	if d := openRoom(t, a, root, false); position(d) != 2 || d.Dirty() {
		t.Fatal("discard affected the saved revision")
	}
}
