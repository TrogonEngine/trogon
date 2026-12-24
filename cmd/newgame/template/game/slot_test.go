package game

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	modruntime "github.com/trogonengine/mods/runtime"
	"github.com/trogonengine/trogon"
)

// TestSaveFolder checks that a game that could not save its progress on
// exit fails at launch, and that a launch leaves nothing in the folder.
func TestSaveFolder(t *testing.T) {
	o := ModOptions(t.TempDir())
	dir := t.TempDir()
	start := func(path string) error {
		app := trogon.NewSimulation(&Game{SavePath: path}, modruntime.NewPlugin(o))
		err := app.Start()
		return errors.Join(err, app.Shutdown())
	}
	if err := start(filepath.Join(dir, "missing", "ferry.json")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("started without the save folder: %v", err)
	}
	if err := start(filepath.Join(dir, "ferry.json")); err != nil {
		t.Error(err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Errorf("the launch left %v in the save folder, %v", files, err)
	}
}
