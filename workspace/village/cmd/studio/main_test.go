package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/core"
	"github.com/trogonengine/core/world"
	"github.com/trogonengine/editor/document"
	"github.com/trogonengine/editor/extension"
	"github.com/trogonengine/editor/project"
	"github.com/trogonengine/village/campaign"
)

func TestPinefordStudio(t *testing.T) {
	app := core.NewApp(world.New(), provider{})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			t.Fatal(err)
		}
	}()
	pages := extension.Settings(app).List()
	if len(pages) != 1 || pages[0].ID != campaign.ID || len(pages[0].Fields) != 4 {
		t.Fatalf("registered %+v", pages)
	}
	dir := t.TempDir()
	for _, name := range []string{"campaign.scene", "campaign.scene.meta"} {
		data, err := os.ReadFile(filepath.Join("..", "..", "scenes", name))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := project.Open(app, dir, "campaign.scene", document.Recovery{}); err != nil {
		t.Fatal(err)
	}
}
