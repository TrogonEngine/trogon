package document

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
)

func TestReplayExternalMerge(t *testing.T) {
	for _, rotated := range []bool{false, true} {
		a, root, _ := fixture(t)
		d := openRoom(t, a, root, false)
		if rotated {
			must(t, d.Edit("prior", move(3)))
			must(t, d.Save())
		}
		base, err := os.ReadFile(d.path)
		must(t, err)
		must(t, d.Edit("local", move(5)))
		must(t, d.Close())
		disk := bytes.Replace(base, []byte("red"), []byte("blue"), 1)
		must(t, os.WriteFile(d.path, disk, 0600))
		if _, err := Open(a, root, "room.scene", false); !errors.Is(err, ErrRecovery) {
			t.Fatal(err)
		}
		d = openRoom(t, a, root, true)
		if !d.PendingMerge() || position(d) != 5 || !d.Dirty() {
			t.Fatal("no isolated replay")
		}
		if got, err := os.ReadFile(d.path); err != nil || !bytes.Equal(got, disk) {
			t.Fatal("replay wrote to scene", err)
		}
		must(t, d.Save())
		got, err := os.ReadFile(d.path)
		must(t, err)
		if d.PendingMerge() || d.Dirty() || position(d) != 5 || !bytes.Contains(got, []byte("blue")) {
			t.Fatal("lost external change")
		}
		must(t, d.Close())
		d = openRoom(t, a, root, false)
		if position(d) != 5 || !errors.Is(d.Undo(), ErrHistory) {
			t.Fatal("merge barrier")
		}
	}
}

func TestReplayExternalConflict(t *testing.T) {
	a, root, base := fixture(t)
	d := openRoom(t, a, root, false)
	must(t, d.Edit("local", move(5)))
	must(t, d.Close())
	disk := bytes.Replace(base, []byte("[1.5, 0, -2.25]"), []byte("[9, 0, 0]"), 1)
	must(t, os.WriteFile(d.path, disk, 0600))
	snapshot := d.journal.path + ".snapshot"
	must(t, os.WriteFile(snapshot, disk, 0600))
	if _, err := Open(a, root, "room.scene", true); !errors.Is(err, ErrExternal) {
		t.Fatal("bad snapshot", err)
	}
	must(t, os.WriteFile(snapshot, base, 0600))
	d = openRoom(t, a, root, true)
	var c *Conflict
	if !errors.As(d.Save(), &c) || len(c.Fields) != 1 {
		t.Fatal("missing conflict")
	}
	c.Resolution.Choices[c.Fields[0].Path] = merge.Theirs
	must(t, SaveResolved([]*Document{d}, map[*Document]Resolution{d: c.Resolution}))
	if d.Dirty() || position(d) != 9 {
		t.Fatal("failed resolution")
	}
}

func TestReplayMovedExternal(t *testing.T) {
	a, root, base := fixture(t)
	d := openRoom(t, a, root, false)
	must(t, d.Edit("local", move(7)))
	must(t, d.Close())
	moved := filepath.Join(root, "moved.scene")
	must(t, os.Rename(d.path, moved))
	d, err := OpenWithRecovery(a, root, "moved.scene", Recovery{From: "room.scene"})
	must(t, err)
	must(t, d.Close())
	must(t, os.WriteFile(moved, bytes.Replace(base, []byte("red"), []byte("blue"), 1), 0600))
	d, err = Open(a, root, "moved.scene", true)
	must(t, err)
	if position(d) != 7 || !d.PendingMerge() {
		t.Fatal("orphan base lost")
	}
	must(t, d.Save())
	if !bytes.Contains(readPart(t, moved), []byte("blue")) {
		t.Fatal("external edit lost")
	}
}
