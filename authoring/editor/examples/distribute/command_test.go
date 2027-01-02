package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/extension"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// An editor only knows the registry: it lists the command, then runs it
// with its document and selection.
func TestDistributeIsAnEditorCommand(t *testing.T) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	must(os.Mkdir(filepath.Join(root, "scenes"), 0700))
	for _, file := range []string{scenePath, scenePath + ".meta"} {
		data, err := os.ReadFile(file)
		must(err)
		must(os.WriteFile(filepath.Join(root, file), data, 0600))
	}
	app := core.NewApp(store.NewPlugin(), &Distribute{})
	must(app.Start())
	defer func() { must(app.Shutdown()) }()
	scene, err := project.Open(app, root, scenePath, document.Recovery{})
	must(err)
	doc := scene.Document
	defer func() { must(doc.Close()) }()

	commands := extension.Commands(app)
	list := commands.List()
	if len(list) != 1 || list[0].ID != "example.distribute" || list[0].Label != "Distribute" {
		t.Fatal(list)
	}
	before, _, err := placement(doc.World(), posts)
	must(err)
	must(commands.Run(list[0].ID, extension.Context{Document: doc, Selection: posts}))
	after, _, err := placement(doc.World(), posts)
	must(err)
	if after[2] != [3]float32{4, 0, 2} || after[0] != before[0] || after[4] != before[4] {
		t.Fatal("not distributed", after)
	}
	must(doc.Undo())
	must(check(doc.World(), before))

	// Too small a selection is the command's error, and edits nothing.
	err = commands.Run(list[0].ID, extension.Context{Document: doc, Selection: posts[:2]})
	if err == nil || !strings.Contains(err.Error(), "at least three") {
		t.Fatal(err)
	}
	must(check(doc.World(), before))
}
