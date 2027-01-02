package document

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// writeWhileEditing prepares a save after move(1), then edits on this
// goroutine while Write runs on another, as Studio's autosave does. It
// returns the scene the save was prepared with.
func writeWhileEditing(t *testing.T, d *Document, edits ...float32) []byte {
	t.Helper()
	must(t, d.Edit("move", move(1)))
	p, err := PrepareSave([]*Document{d})
	must(t, err)
	want, err := d.Snapshot()
	must(t, err)
	done := make(chan error)
	go func() { done <- p.Write() }()
	for _, x := range edits {
		must(t, d.Edit("move", move(x)))
	}
	must(t, <-done)
	must(t, p.Finish())
	return want
}

func TestSavePlanKeepsEditsMadeWhileWriting(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	g := core.NewTaskGroup(context.Background(), "journal", nil)
	must(t, d.StartJournalWriter(g))
	want := writeWhileEditing(t, d, 2, 3)
	disk, err := os.ReadFile(filepath.Join(root, "room.scene"))
	must(t, err)
	if !bytes.Equal(disk, want) {
		t.Fatalf("saved %s, want the scene as prepared %s", disk, want)
	}
	if !d.Dirty() || position(d) != 3 {
		t.Fatalf("dirty %v at %v, want the later edits unsaved", d.Dirty(), position(d))
	}
	// The next round saves them; undo still crosses the first save.
	must(t, SaveResolved([]*Document{d}, nil))
	if d.Dirty() {
		t.Fatal("dirty after the second save")
	}
	must(t, d.Undo())
	if position(d) != 2 {
		t.Fatal("undo after two saves:", position(d))
	}
	must(t, g.Shutdown(time.Second))
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	defer d.Close()
	if position(d) != 2 || !d.Dirty() {
		t.Fatal("reopened at", position(d), d.Dirty())
	}
}

// The records written after the sealed point belong to the next journal
// file, so recovery replays them over the scene the save wrote.
func TestSavePlanRecoversEditsMadeWhileWriting(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	g := core.NewTaskGroup(context.Background(), "journal", nil)
	must(t, d.StartJournalWriter(g))
	writeWhileEditing(t, d, 2, 3)
	must(t, g.Shutdown(time.Second))
	must(t, d.Close())
	if _, err := Open(a, root, "room.scene", false); !errors.Is(err, ErrRecovery) {
		t.Fatal("unsaved tail not found:", err)
	}
	d = openRoom(t, a, root, true)
	defer d.Close()
	if position(d) != 3 || !d.Dirty() {
		t.Fatal("recovered at", position(d), d.Dirty())
	}
	must(t, d.Undo())
	must(t, d.Undo())
	if position(d) != 1 || d.Dirty() {
		t.Fatal("undo to the saved state:", position(d), d.Dirty())
	}
}

// Without a writer every edit flushes on its own goroutine; the records
// held back by the seal are written by the next flush after Finish.
func TestSavePlanWithoutJournalWriter(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	writeWhileEditing(t, d, 2)
	if d.PendingJournal() != 1 {
		t.Fatal("pending records:", d.PendingJournal())
	}
	must(t, SaveResolved([]*Document{d}, nil))
	must(t, d.Close())
	d = openRoom(t, a, root, false)
	defer d.Close()
	if position(d) != 2 || d.Dirty() {
		t.Fatal("reopened at", position(d), d.Dirty())
	}
}

func TestSavePlanLeavesMergeToTheDocumentThread(t *testing.T) {
	a, root, b := fixture(t)
	d := openRoom(t, a, root, false)
	defer d.Close()
	must(t, d.Edit("move", move(1)))
	path := filepath.Join(root, "room.scene")
	external := []byte(strings.Replace(string(b), `"key": "red"`, `"key": "blue"`, 1))
	must(t, os.WriteFile(path, external, 0600))
	p, err := PrepareSave([]*Document{d})
	must(t, err)
	if err := p.Write(); !errors.Is(err, ErrForeground) {
		t.Fatal(err)
	}
	if err := p.Finish(); !errors.Is(err, ErrForeground) {
		t.Fatal(err)
	}
	disk, err := os.ReadFile(path)
	must(t, err)
	if !bytes.Equal(disk, external) || !d.Dirty() {
		t.Fatal("a background save published a merge")
	}
	must(t, SaveResolved([]*Document{d}, nil))
	disk, err = os.ReadFile(path)
	must(t, err)
	if !strings.Contains(string(disk), `"blue"`) || position(d) != 1 || d.Dirty() {
		t.Fatalf("merge: %s", disk)
	}
}

func TestSavePlanOneAtATime(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	defer d.Close()
	must(t, d.Edit("move", move(1)))
	p, err := PrepareSave([]*Document{d})
	must(t, err)
	if _, err := PrepareSave([]*Document{d}); err == nil {
		t.Fatal("second save prepared while one is in flight")
	}
	if err := SaveResolved([]*Document{d}, nil); err == nil {
		t.Fatal("explicit save ran while one is in flight")
	}
	must(t, p.Write())
	must(t, p.Finish())
	if err := p.Finish(); err == nil {
		t.Fatal("finished twice")
	}
	if d.Dirty() {
		t.Fatal("dirty")
	}
	must(t, d.Edit("move", move(2)))
	must(t, SaveResolved([]*Document{d}, nil))
}
