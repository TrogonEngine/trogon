package plugin

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/preview/gotool"
	"github.com/trogonengine/trogon/foundation/core"
)

func TestLiveHelperHiddenEmbeds(t *testing.T) {
	t.Setenv("GOWORK", "off")
	t.Setenv("GOPROXY", "off")
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("go.mod", "module helper.test\n\ngo 1.27\n")
	write("helper.go", "package helper\n")
	write(".settings", "a")
	write("extras/.levels/first.txt", "one")
	write("save.tmp", "zero")
	l := Live{tasks: core.NewTaskGroup(t.Context(), "test-live-helper", nil), changed: make(chan struct{}, 1)}
	defer func() {
		if err := l.tasks.Shutdown(5 * time.Second); err != nil {
			t.Error(err)
		}
	}()
	// Re-resolve the real package after each save, like the live builder.
	watch := func() {
		t.Helper()
		graph, err := gotool.List(t.Context(), dir, ".")
		if err != nil {
			t.Fatal(err)
		}
		pkg := graph["helper.test"]
		if pkg == nil {
			t.Fatal("missing local helper")
		}
		if err := l.watchHelpers(t.Context(), gotool.EmbedIndex{dir: pkg.Embeds()}); err != nil {
			t.Fatal(err)
		}
	}
	changed := func(label string) {
		t.Helper()
		select {
		case <-l.changed:
			watch()
		case <-time.After(5 * time.Second):
			t.Fatalf("missed %s", label)
		}
	}
	watch()
	write("helper.go", `package helper
import "embed"
//go:embed .settings all:extras save.tmp
var data embed.FS
`)
	changed("new directives in an existing helper")
	write(".other", "ignored")
	write("extras/.git/HEAD", "ignored")
	select {
	case <-l.changed:
		t.Fatal("unrelated hidden data queued a worker build")
	case <-time.After(200 * time.Millisecond):
	}
	write(".settings", "edited")
	changed("explicit hidden file")
	write("extras/.levels/first.txt", "edited")
	changed("file in existing hidden directory")
	write("extras/.new/.nested/new.txt", "created")
	changed("new hidden subtree")
	write("save.tmp", "edited")
	changed("explicit backup")
	if err := os.Remove(filepath.Join(dir, ".settings")); err != nil {
		t.Fatal(err)
	}
	changed("deleted required file")
	write(".settings", "restored")
	changed("recovery after a failed embed")
}
