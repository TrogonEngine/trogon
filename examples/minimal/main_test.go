package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestMinimalFromAnotherDirectory(t *testing.T) {
	source, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	read := func(file string) []byte {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(source, file))
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	scene, meta := read(scenePath), read(scenePath+".meta")
	if err := run(source); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(scene, read(scenePath)) || !bytes.Equal(meta, read(scenePath+".meta")) {
		t.Fatal("example modified its source project")
	}
}
