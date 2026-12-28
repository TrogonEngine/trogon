package character

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"testing"
)

// readCounter notes which files are read. A look at the size is no read.
type readCounter struct {
	fs.FS
	read []string
}

func (c *readCounter) Stat(name string) (fs.FileInfo, error) { return fs.Stat(c.FS, name) }

func (c *readCounter) ReadFile(name string) ([]byte, error) {
	c.read = append(c.read, path.Base(name))
	return fs.ReadFile(c.FS, name)
}

// The list of parts is asked for on each repaint. It reads a file only when
// that has changed.
func TestLibraryReadsChangesOnly(t *testing.T) {
	root := project(t)
	e := open(t, root)
	files := &readCounter{FS: e.fsys}
	e.fsys = files
	list := func(reads ...string) []string {
		t.Helper()
		files.read = nil
		cands, err := e.Candidates("hair")
		must(t, err)
		if _, err := e.LibrarySlots(); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(files.read, reads) {
			t.Fatal("read", files.read, "want", reads)
		}
		var ids []string
		for _, c := range cands {
			ids = append(ids, c.ID)
		}
		return ids
	}
	all := list("body.gltf", "clothing.gltf", "glasses.gltf", "hair_a.gltf", "hair_b.gltf", "hair_loose.gltf", "hair_tall.gltf", "head.gltf")
	if again := list(); !slices.Equal(again, all) {
		t.Fatal(again, "want", all)
	}

	parts := filepath.Join(root, "parts")
	data, err := os.ReadFile(filepath.Join(parts, "hair_a.gltf"))
	must(t, err)
	must(t, os.WriteFile(filepath.Join(parts, "hair_a.gltf"), data[:len(data)/2], 0o600)) // half written
	if got := list("hair_a.gltf"); slices.Contains(got, "parts/hair_a.gltf#HairA") || len(got) != len(all)-1 {
		t.Fatal(got)
	}
	list()
	must(t, os.WriteFile(filepath.Join(parts, "hair_a.gltf"), data, 0o600))
	must(t, os.WriteFile(filepath.Join(parts, "hair_c.gltf"), data, 0o600))
	if got := list("hair_a.gltf", "hair_c.gltf"); !slices.Contains(got, "parts/hair_c.gltf#HairA") || len(got) != len(all)+1 {
		t.Fatal(got)
	}
	must(t, os.Remove(filepath.Join(parts, "hair_c.gltf")))
	if got := list(); !slices.Equal(got, all) {
		t.Fatal(got, "want", all)
	}
}
