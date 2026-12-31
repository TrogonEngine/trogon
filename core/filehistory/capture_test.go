package filehistory

import (
	"errors"
	"os"
	"testing"
)

// Reproduce a watcher reading metadata while a file is truncated, then
// opening it after the writer has completed the save.
func TestChangedDuringCapture(t *testing.T) {
	const path = "gate.prefab"
	f := history(t, kept(t), map[string]string{path: "original"})
	root, err := os.OpenRoot(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	f.write(path, "")
	truncated, err := root.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	f.write(path, "complete update")
	if err := f.observe(root, path, false, truncated); !errors.Is(err, errFileChanging) {
		t.Fatalf("stale capture %v", err)
	}
	if len(f.records) != 0 || f.known[path].hash == "" {
		t.Fatal("published a partial version")
	}
	seq := f.see(path)
	if seq != 1 || !f.records[0].Kept {
		t.Fatal(f.records)
	}
	if _, err = f.Restore(seq-1, path, 1, false); err != nil {
		t.Fatal(err)
	}
	if got := f.files()[path]; got != "original" {
		t.Fatal(got)
	}
}
