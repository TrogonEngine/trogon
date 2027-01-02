package studio

import (
	"errors"
	"testing"

	"github.com/trogonengine/trogon/authoring/editor/studioext"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestExtensionSwitch(t *testing.T) {
	e := openForUpdate(t, sampleProject(t), nil)
	e.execute(platform.KeyN, true)
	e.view.distance = 17
	if e.canManageExtensions() == nil {
		t.Fatal("embedded hosts are opt-in")
	}
	fail := errors.New("could not start")
	var calls int
	e.extensions = &ExtensionHost{Cache: t.TempDir(), Prepare: func(b studioext.Installation, r Resume) error {
		calls++
		if b.ID != "selected" || r.Distance != 17 || r.Scenes != e.path || e.scene.Document.Dirty() {
			t.Fatal(b, r)
		}
		return fail
	}}
	b := studioext.Installation{ID: "selected"}
	e.showSheet(&sheet{name: "another-tool"})
	if e.switchExtensions(b) == nil || calls != 0 {
		t.Fatal("busy editor restarted")
	}
	e.closeSheet()
	if err := e.switchExtensions(b); !errors.Is(err, fail) || calls != 1 || e.extensions == nil {
		t.Fatal(err, calls)
	}
	fail = nil
	if err := e.switchExtensions(b); err != nil || calls != 2 {
		t.Fatal(err, calls)
	}
	if e.switchExtensions(b) == nil || calls != 2 {
		t.Fatal("started two replacements")
	}
}
