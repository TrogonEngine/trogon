package placement

import (
	"io/fs"
	"testing"
	"testing/fstest"
)

func TestSourceSnapshot(t *testing.T) {
	files := fstest.MapFS{
		"row/main.go":      {Data: []byte("package main")},
		"row/steps.go":     {Data: []byte("package main")},
		"row/demo_test.go": {},
		"other/main.go":    {},
	}
	src, err := readSources(files, "row")
	if err != nil || len(src) != 2 {
		t.Fatal(src, err)
	}
	if err := src.check(files, "row"); err != nil {
		t.Fatal(err)
	}
	files["row/extra.go"] = &fstest.MapFile{}
	if src.check(files, "row") == nil {
		t.Fatal("missed added source")
	}
	delete(files, "row/extra.go")
	delete(files, "row/steps.go")
	if src.check(files, "row") == nil {
		t.Fatal("missed removed source")
	}
	for _, name := range []string{"../row", "row/main.go", "missing"} {
		if _, err := readSources(files, name); err == nil {
			t.Error("accepted", name)
		}
	}
	for _, bad := range []*fstest.MapFile{
		{Data: []byte("main.go"), Mode: fs.ModeSymlink},
		{Data: make([]byte, maxSource)},
	} {
		files["row/steps.go"] = bad
		if _, err := readSources(files, "row"); err == nil {
			t.Error("accepted link or oversized source")
		}
	}
}
