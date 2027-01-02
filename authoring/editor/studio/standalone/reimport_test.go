package standalone

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
)

func TestReimportCommand(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets", "room"), 0700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(filepath.Join(dir, "assets"))
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	old := []byte(`{"schema_version":1}`)
	item, err := browser.Import(t.Context(), root, "room/wall.material", old)
	if err != nil {
		t.Fatal(err)
	}
	next := []byte(`{"schema_version":1,"metallic":0.2}`)
	src := filepath.Join(dir, "next.material")
	if err := os.WriteFile(src, next, 0600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := reimportMaterial(ctx, dir, item.Path, src); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := reimportMaterial(t.Context(), dir, "../next.material", src); err == nil {
		t.Fatal("accepted external target")
	}
	if data, err := root.ReadFile(item.Path); err != nil || !bytes.Equal(data, old) {
		t.Fatal("changed old material", err)
	}
	if err := reimportMaterial(t.Context(), dir, item.Path, src); err != nil {
		t.Fatal(err)
	}
	if data, err := root.ReadFile(item.Path); err != nil || !bytes.Equal(data, next) {
		t.Fatal("wrong replacement", err)
	}
	if list, err := browser.List(root); err != nil || len(list) != 1 || list[0] != item {
		t.Fatal("changed asset identity", list, err)
	}
}
