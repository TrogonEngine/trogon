package studio

import (
	"context"
	"errors"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// Use Studio's real Init lifecycle so the export task belongs to the app.
type exportHost struct {
	core.BasePlugin
	editor *studio
}

func (exportHost) ID() string                  { return "test.export" }
func (exportHost) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (h exportHost) Init(a *core.App) error    { return h.editor.Init(a) }

func TestGameExportButton(t *testing.T) {
	e := &studio{root: t.TempDir(), path: "marker.scene"}
	for _, suffix := range []string{"", ".meta"} {
		file := e.path + suffix
		data, err := os.ReadFile(filepath.Join("../examples/minimal/scenes", file))
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(e.root, file), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	settings, err := project.ReadSettings(e.root)
	if err != nil {
		t.Fatal(err)
	}
	e.shared = settings
	e.game.snapshot = func(w *core.World, cfg project.Settings) ([]byte, error) {
		if w != e.scene.Document.World() {
			return nil, errors.New("wrong scene")
		}
		return []byte{byte(len(e.nodes))}, nil
	}
	release := make(chan struct{})
	e.game.export = func(ctx context.Context, snapshot []byte) (string, error) {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-release:
		}
		if snapshot[0] != 2 {
			return "", errors.New("wrong entity count")
		}
		return "demo.zip", nil
	}
	app := core.NewApp(store.NewPlugin(), previewTypes{}, exportHost{editor: e})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := errors.Join(e.scene.Document.Close(), app.Shutdown()); err != nil {
			t.Error(err)
		}
	}()
	click := func() {
		t.Helper()
		size := image.Pt(1280, 800)
		e.paint(size)
		for _, b := range e.buttons {
			if b.extend != nil && b.extend.ID == "studio.game.export" {
				e.hit(center(b.bounds), size, false)
				return
			}
		}
		t.Fatal("missing export button")
	}
	wait := func(want string) {
		t.Helper()
		until := time.Now().Add(5 * time.Second)
		for e.game.exporting && time.Now().Before(until) {
			if err := (core.ManualDriver{}).Step(app); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Millisecond)
		}
		if e.game.exporting || e.status != want {
			t.Fatalf("exporting %v, status %q, want %q", e.game.exporting, e.status, want)
		}
	}
	e.execute(platform.KeyN, true)
	click()
	if !e.game.exporting {
		t.Fatal(e.status)
	}
	click()
	if e.status != "a package is already being built" {
		t.Fatal(e.status)
	}
	e.execute(platform.KeyN, true)
	// Delay the next frame with a saturated UI queue. Completion must be
	// retried on the worker so the next export is still available.
	for {
		err := app.Post(func() {})
		if errors.Is(err, core.ErrDoQueueFull) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	close(release)
	time.Sleep(20 * time.Millisecond)
	wait("Exported demo.zip")
	if len(e.nodes) != 3 || !e.scene.Document.Dirty() {
		t.Fatal("export changed or persisted the open document")
	}
	click()
	wait("wrong entity count")
}
