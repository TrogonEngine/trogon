package document

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSaveAllLateConflict(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "first.scene"), filepath.Join(dir, "second.scene")
	must(t, os.WriteFile(a, []byte("a"), 0600))
	must(t, os.WriteFile(b, []byte("external"), 0600))
	err := publishScenes([]sceneWrite{{a, []byte("a"), []byte("edited")}, {b, []byte("b"), []byte("edited")}})
	if !errors.Is(err, ErrExternal) {
		t.Fatal(err)
	}
	for name, want := range map[string]string{a: "a", b: "external"} {
		got, err := os.ReadFile(name)
		must(t, err)
		if string(got) != want {
			t.Fatal(name, string(got))
		}
	}
}
