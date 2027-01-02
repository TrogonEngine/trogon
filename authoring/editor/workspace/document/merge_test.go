package document

import (
	"bytes"
	"errors"
	"os"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
)

func TestExternalMergeBarrier(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	must(t, d.Edit("initial", move(4)))
	must(t, d.Save())
	disk, err := os.ReadFile(d.path)
	must(t, err)
	disk = bytes.Replace(disk, []byte("[1, 1, 1]"), []byte("[2, 3, 4]"), 1)
	disk = bytes.Replace(disk, []byte("red"), []byte("blue"), 1)
	must(t, os.WriteFile(d.path, disk, 0600))
	must(t, d.Edit("local", move(6)))
	must(t, d.Save())
	check := func(d *Document) {
		t.Helper()
		got, err := d.Snapshot()
		must(t, err)
		saved, err := os.ReadFile(d.path)
		must(t, err)
		if !bytes.Equal(got, saved) || !bytes.Contains(got, []byte("blue")) || !bytes.Contains(got, []byte("[2, 3, 4]")) || position(d) != 6 || d.Dirty() || !errors.Is(d.Undo(), ErrHistory) {
			t.Fatalf("bad merged state %s", got)
		}
	}
	check(d)
	must(t, d.Edit("next", move(7)))
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	if position(d) != 7 {
		t.Fatal("tail")
	}
	must(t, d.Undo())
	check(d)
}

func TestExternalMergeMarkers(t *testing.T) {
	a, root, orig := fixture(t)
	d := openRoom(t, a, root, false)
	must(t, d.Edit("local", move(6)))
	disk := append(orig, []byte("<<<<<<< HEAD\n=======\n>>>>>>> branch\n")...)
	must(t, os.WriteFile(d.path, disk, 0600))
	if err := d.Save(); !errors.Is(err, merge.ErrMarkers) || !errors.Is(err, ErrExternal) {
		t.Fatal(err)
	}
	got, err := os.ReadFile(d.path)
	must(t, err)
	if !bytes.Equal(got, disk) || !d.Dirty() {
		t.Fatal("overwrote markers")
	}
}
