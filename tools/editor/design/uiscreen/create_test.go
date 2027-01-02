package uiscreen

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/screen/game"
)

func TestCreate(t *testing.T) {
	root := t.TempDir()
	o := screen.Options{Look: game.Look(), Files: game.Files(os.DirFS(root))}
	if err := Create(root, "screens/menu.screen", o); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "screens", "menu.screen"))
	if err != nil || strings.TrimSpace(string(data)) == "" {
		t.Fatalf("%q %v", data, err)
	}
	t.Logf("%s", data)
	o.Files = game.Files(os.DirFS(filepath.Join(root, "screens")))
	o.Data.Preview = true
	if err := screen.Open("menu.screen", o).Err(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"screens/menu.screen", "../x.screen", "/x.screen", "a.scene"} {
		if Create(root, name, o) == nil {
			t.Error("made", name)
		}
	}
}
