package studio

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/studioext"
)

func TestManageGoExtensions(t *testing.T) {
	e := openForUpdate(t, sampleProject(t), nil)
	src := studioext.Source{Module: "github.com/example/brush", Version: "v1.2.3"}
	e.extensions = &ExtensionHost{Cache: t.TempDir(), Sources: []studioext.Source{src}, Prepare: func(studioext.Installation, Resume) error { t.Fatal("started before confirmation"); return nil }}
	choose := func(name string) { t.Helper(); e.paint(testSize); e.runRow(toolRow(t, e, name)) }
	e.manageExtensions()
	choose("Rebuild Studio")
	e.leaveSheet()
	choose(src.Module)
	choose("Change pinned version")
	for _, bad := range []string{"github.com/other/tool@v1.2.4", src.Module + "@latest"} {
		if e.sheet.enter(bad) == nil {
			t.Fatal(bad)
		}
	}
	logicCheck(t, e.sheet.enter(src.Module+"@v1.1.0"))
	if toolRow(t, e, src.Module).note != "v1.1.0" || e.extensions.Sources[0] != src {
		t.Fatal("version change leaked into running plugins")
	}
	choose("Add GitHub plugin")
	if e.sheet.enter(src.Module+"@v1.0.0") == nil {
		t.Fatal("duplicate")
	}
	e.leaveSheet()
	choose("Review and build")
	if toolRow(t, e, src.Module).note != "v1.1.0" {
		t.Fatal("reviewed incorrect pin")
	}
	e.leaveSheet()
	choose(src.Module)
	choose("Remove from next build")
	choose("Review and build")
	toolRow(t, e, "This build contains no optional plugins.")
	e.leaveSheet()
	choose("Reset to running build")
	choose("Add local plugin")
	dir := e.root
	logicCheck(t, os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/local\n"), 0600))
	e.sheet.foot[0].do()
	choose("Review and build")
	toolRow(t, e, dir)
	toolRow(t, e, "example.com/local")
	e.leaveSheet()
	choose("Installed builds")
	toolRow(t, e, "No Studio builds have been installed here yet.")
	e.leaveSheet()
	e.closeSheet()
	if files, err := os.ReadDir(e.extensions.Cache); err != nil || len(files) != 0 {
		t.Fatal("unexpected build", files, err)
	}
}

func TestExtensionBuildLifecycle(t *testing.T) {
	e := openForUpdate(t, sampleProject(t), nil)
	app := e.view.w.App()
	var launches int
	e.extensions = &ExtensionHost{Cache: t.TempDir(), Prepare: func(b studioext.Installation, r Resume) error {
		launches++
		return errors.New("unable to open")
	}}
	src := studioext.Source{Module: "github.com/example/brush", Version: "v1.2.3"}
	d := &extensionManager{e: e, next: []studioext.Source{src}}
	d.show()
	result := studioext.Installation{ID: strings.Repeat("a", 64), Sources: []studioext.Source{src}}
	d.startBuild(func(ctx context.Context, _ string, _ []studioext.Source, _ io.Writer) (studioext.Installation, error) {
		<-ctx.Done()
		return result, nil
	})
	e.leaveSheet()
	until(t, e, app, "cancelled build", func() bool { return len(e.flow.build.jobs.Running()) == 0 })
	if e.sheet.name != "go-extensions" || launches != 0 {
		t.Fatal("late build stole the window")
	}
	d.startBuild(func(context.Context, string, []studioext.Source, io.Writer) (studioext.Installation, error) {
		return studioext.Installation{}, errors.New("test compile failed")
	})
	until(t, e, app, "build error", func() bool { return e.sheet.title == "Studio build failed" })
	toolRow(t, e, "test compile failed")
	e.leaveSheet()
	cache := e.extensions.Cache
	d.startBuild(func(_ context.Context, dir string, sources []studioext.Source, _ io.Writer) (studioext.Installation, error) {
		if dir != cache || len(sources) != 1 || sources[0] != src {
			return studioext.Installation{}, errors.New("different sources")
		}
		return result, nil
	})
	d.next[0].Version = "v1.2.4"
	until(t, e, app, "Studio build", func() bool { return e.sheet.name == "extension-ready" || e.sheet.title == "Studio build failed" })
	if toolRow(t, e, src.Module).note != src.Version || launches != 0 {
		t.Fatal("wrong source or automatic launch")
	}
	e.runRow(toolRow(t, e, "Delete saved build"))
	if e.sheet.name != "extension-remove" {
		t.Fatal("expected confirmation")
	}
	e.leaveSheet()
	e.sheet.foot[0].do()
	if e.sheet == nil || e.sheet.problem != "Unable to open" || launches != 1 {
		t.Fatal("lost failed launch", launches, e.status)
	}
	e.runRow(toolRow(t, e, "Use this plugin list"))
	if d.next[0] != src {
		t.Fatal("failed to restore build list")
	}
}
