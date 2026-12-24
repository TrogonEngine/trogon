package project

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSceneName(t *testing.T) {
	for in, want := range map[string]string{"cave": "scenes/cave.scene", " cave.scene ": "scenes/cave.scene", "levels/one": "levels/one.scene", "": "", "a/": "", "../a": "", "/a": "", ".hidden": "", "a:b": "", "a,b": "", "a//b": ""} {
		if got, err := SceneName(in, "scenes"); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	if got, _ := SceneName("cave", "."); got != "cave.scene" {
		t.Error(got)
	}
}

func TestCreate(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "game")
	if Is(dir) {
		t.Fatal("empty")
	}
	if err := Create(dir, "Game"); err != nil {
		t.Fatal(err)
	}
	ready, bare, err := SceneFiles(dir)
	if err != nil || len(ready) != 1 || ready[0] != FirstScene || len(bare) != 0 || !Is(dir) {
		t.Fatal(ready, bare, err)
	}
	before, err := os.ReadFile(filepath.Join(dir, FirstScene))
	if err != nil {
		t.Fatal(err)
	}
	if Create(dir, "Game") == nil || CreateScene(dir, FirstScene) == nil {
		t.Fatal("wrote over a project")
	}
	if after, err := os.ReadFile(filepath.Join(dir, FirstScene)); err != nil || string(after) != string(before) {
		t.Fatal("changed", err)
	}
}
