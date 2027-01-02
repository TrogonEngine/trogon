package studio

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/studioext"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestExtensionReloadWhenIdle(t *testing.T) {
	e := openForUpdate(t, sampleProject(t), nil)
	a := e.view.w.App()
	src := studioext.Source{Module: "example.com/tool", Dir: t.TempDir()}
	launched := 0
	e.extensions = &ExtensionHost{Sources: []studioext.Source{src}, Cache: t.TempDir(), Prepare: func(b studioext.Installation, r Resume) error {
		launched++
		if b.ID != "ready" || r.Scenes != e.path {
			t.Fatal("wrong session")
		}
		return nil
	}}
	e.manageExtensions()
	e.runRow(toolRow(t, e, "Reload on next change"))
	if e.sheet.name != "extension-watch" || e.extensionReload != nil {
		t.Fatal("missing opt-in")
	}
	e.sheet.foot[0].do()
	if e.sheet != nil || e.extensionReload == nil {
		t.Fatal("watch did not start")
	}
	e.manageExtensions()
	e.runRow(toolRow(t, e, "Stop automatic reload"))
	e.closeSheet()
	until(t, e, a, "watch cancellation", func() bool { return len(e.flow.build.jobs.Running()) == 0 })
	if e.extensionReload != nil {
		t.Fatal("still watching")
	}

	logicCheck(t, e.watchExtensions(func(context.Context, string, []studioext.Source, io.Writer) (studioext.Installation, error) {
		return studioext.Installation{}, errors.New("bad plugin")
	}))
	until(t, e, a, "failed watch", func() bool { return e.extensionReload == nil })
	if !strings.Contains(e.status, "bad plugin") || launched != 0 {
		t.Fatal("missing build error", e.status)
	}

	e.execute(platform.KeyN, true)
	logicCheck(t, e.watchExtensions(func(_ context.Context, _ string, sources []studioext.Source, _ io.Writer) (studioext.Installation, error) {
		return studioext.Installation{ID: "ready", Sources: sources}, nil
	}))
	until(t, e, a, "pending reload", func() bool { return e.extensionReload.ready != nil })
	now := time.Now()
	e.tryExtensionReload(now, false)
	e.tryExtensionReload(now.Add(time.Minute), false)
	if launched != 0 || !e.unsaved() {
		t.Fatal("restarted with unsaved work")
	}
	e.execute(platform.KeyS, true)
	e.waitSave()
	e.manageExtensions()
	e.tryExtensionReload(now.Add(2*time.Minute), false)
	e.closeSheet()
	e.tryExtensionReload(now.Add(3*time.Minute), true)
	e.tryExtensionReload(now.Add(3*time.Minute+2*time.Second), false)
	if launched != 0 {
		t.Fatal("restarted while busy")
	}
	e.tryExtensionReload(now.Add(3*time.Minute+4*time.Second), false)
	e.tryExtensionReload(now.Add(4*time.Minute), false)
	if launched != 1 || e.extensionReload != nil {
		t.Fatal("expected exactly one reload", launched, e.status)
	}
}
