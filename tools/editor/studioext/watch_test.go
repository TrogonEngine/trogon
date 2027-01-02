package studioext

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestWatchLocalPlugin(t *testing.T) {
	root := t.TempDir()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	write := func(name, data string) {
		t.Helper()
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	remote := Source{Module: "github.com/example/tool", Version: "v1.2.3"}
	if _, err := inputs(ctx, []Source{remote}); err == nil {
		t.Fatal("watching only remote plugins")
	}
	list := []Source{remote, {Module: "example.com/brush", Dir: root}}
	write("go.mod", "module example.com/brush")
	write("view/brush.go", "first")
	read := func() inputStamp {
		t.Helper()
		stamp, err := inputs(ctx, list)
		if err != nil {
			t.Fatal(err)
		}
		return stamp
	}
	start := read()
	write("view/brush_test.go", "ignore")
	write(".git/ignored.go", "ignored")
	write("view/brush.go.tmp", "other")
	if read() != start {
		t.Fatal("temporary files triggered a rebuild")
	}
	if err := os.Rename(filepath.Join(root, "view/brush.go.tmp"), filepath.Join(root, "view/brush.go")); err != nil {
		t.Fatal(err)
	}
	stamp, err := waitForEdit(ctx, list, start, time.Millisecond)
	if err != nil || stamp == start || stamp != read() {
		t.Fatal("missed atomic save", err)
	}
	write("go.mod", "module example.com/brush\ngo 1.27.0")
	if read() == stamp {
		t.Fatal("missed module change")
	}
	cancel()
	if _, err := waitForEdit(ctx, list, start, time.Hour); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
