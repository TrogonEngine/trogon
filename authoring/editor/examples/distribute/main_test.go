package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestDistributeFromAnotherDirectory(t *testing.T) {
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
	result, err := run(source)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		"post 0  [0 0 0] -> [0 0 0]",
		"post 1  [1 0 0.5] -> [2 0 1]",
		"post 2  [1.5 0 2] -> [4 0 2]",
		"post 3  [5 0 1] -> [6 0 3]",
		"post 4  [8 0 4] -> [8 0 4]",
	} {
		if !strings.Contains(result, line) {
			t.Errorf("result lacks %q:\n%s", line, result)
		}
	}
	if !bytes.Equal(scene, read(scenePath)) || !bytes.Equal(meta, read(scenePath+".meta")) {
		t.Fatal("example modified its source project")
	}
}

// open loads a scratch copy of the fence scene with the tool in the app.
func open(t *testing.T) (*Distribute, *document.Document) {
	t.Helper()
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "scenes"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{scenePath, scenePath + ".meta"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, file), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	app := core.NewApp(store.NewPlugin(), &Distribute{})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	scene, err := project.Open(app, root, scenePath, document.Recovery{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := errors.Join(scene.Document.Close(), app.Shutdown()); err != nil {
			t.Error(err)
		}
	})
	tool, ok := app.Resource[*Distribute]()
	if !ok {
		t.Fatal("distribute plugin is not in the app")
	}
	return tool, scene.Document
}

func TestDistributeRefusesFewerThanThree(t *testing.T) {
	tool, doc := open(t)
	before, _, err := placement(doc.World(), posts)
	if err != nil {
		t.Fatal(err)
	}
	for n := range 3 {
		if err := tool.Apply(doc, posts[:n]); err == nil {
			t.Errorf("Apply accepted %d entities", n)
		}
	}
	if err := check(doc.World(), before); err != nil {
		t.Error(err)
	}
	if doc.Dirty() {
		t.Error("a refused Apply left the document dirty")
	}
}

func TestDistributeRefusesMixedParents(t *testing.T) {
	tool, doc := open(t)
	// Post C becomes a child of post A; the other posts stay at the root.
	if _, err := doc.Reparent(posts[2:3], posts[0]); err != nil {
		t.Fatal(err)
	}
	before, parent, err := placement(doc.World(), posts)
	if err != nil {
		t.Fatal(err)
	}
	if parent[2] != posts[0] {
		t.Fatalf("post C has parent %s, want %s", parent[2], posts[0])
	}
	err = tool.Apply(doc, posts)
	if err == nil || !strings.Contains(err.Error(), "different parents") {
		t.Fatalf("Apply returned %v, want a different-parents refusal", err)
	}
	if err := check(doc.World(), before); err != nil {
		t.Error(err)
	}
	// The refusal added no step: one undo reaches the reparent itself.
	if err := doc.Undo(); err != nil {
		t.Fatal(err)
	}
	if _, parent, err = placement(doc.World(), posts); err != nil {
		t.Fatal(err)
	}
	if parent[2] != (uuid.UUID{}) {
		t.Errorf("after one undo post C still has parent %s", parent[2])
	}
}
