package studio

import (
	"image"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
)

func TestWindowControls(t *testing.T) {
	e, click := projectPanel(t)
	for _, view := range []platform.Key{0, keyFlat, keyCanvas, keyCanvas, platform.KeyComma, platform.KeyPeriod} {
		if view != 0 {
			e.execute(view, view == platform.KeyComma || view == platform.KeyPeriod)
		}
		for _, size := range []image.Point{{960, 600}, {1159, 620}, {1160, 720}, {1440, 900}} {
			e.paint(size)
			found := map[string]bool{}
			for i, b := range e.buttons {
				if !strings.HasPrefix(b.field, "window/") {
					continue
				}
				found[b.field] = true
				if b.bounds.Dy() < 24 || !b.bounds.In(e.layer.Rect) || b.do == nil {
					t.Fatal(size, b.field, b.bounds)
				}
				for j, other := range e.buttons {
					if i != j && b.bounds.Overlaps(other.bounds) {
						t.Fatal(size, b.field, b.bounds, other.field, other.bounds)
					}
				}
			}
			if !found["window/minimize"] || !found["window/maximize"] || !found["window/close"] {
				t.Fatal(size, found)
			}
		}
	}
	click("window/close")
	if !e.finishClose() || e.closing != nil {
		t.Fatal("untouched project should close directly")
	}
}

func TestWindowCloseCancelAndSave(t *testing.T) {
	e, click := projectPanel(t)
	closeRequest := e.windowConfig(nil).OnCloseRequest
	if closeRequest == nil || closeRequest() {
		t.Fatal("native close must wait for queued input")
	}
	e.execute(platform.KeyN, true)
	e.execute(platform.KeyTab, true)
	e.execute(platform.KeyN, true)
	e.design.s.SetText("// changed\n" + e.design.s.Text())
	if e.finishClose() || e.closing == nil || !e.busy() {
		t.Fatal("unsaved work skipped confirmation")
	}
	for _, name := range []string{"marker.scene", "platform.scene", "hud.screen"} {
		if !strings.Contains(e.pendingFiles(), name) {
			t.Fatal(name, e.pendingFiles())
		}
	}
	original := e.closing
	if closeRequest() || e.finishClose() || e.closing != original {
		t.Fatal("duplicate close bypassed confirmation")
	}
	e.prefs.SaveOnBlur = true
	e.prefs.Autosave = true
	e.saveDue = time.Now().Add(-time.Minute)
	e.lostFocus()
	e.autoSave(time.Now(), false)
	e.execute(platform.KeyZ, true)
	if !e.open[0].Document.Dirty() || !e.open[1].Document.Dirty() || !e.design.s.Edited() {
		t.Fatal("edited behind the prompt")
	}
	e.execute(platform.KeyEscape, false)
	if e.closing != nil || e.finishClose() || !e.unsaved() {
		t.Fatal("cancel lost edits")
	}
	click("window/close")
	if e.finishClose() {
		t.Fatal("unexpected close")
	}
	click("close/save")
	if !e.finishClose() || e.unsaved() {
		t.Fatal(e.closing)
	}
	data, err := os.ReadFile(filepath.Join(e.root, e.design.s.Path()))
	if err != nil || string(data) != e.design.s.Text() {
		t.Fatal("missing screen edit", err)
	}
}

func TestWindowCloseProjectDraft(t *testing.T) {
	e, click := projectPanel(t)
	e.openProjectPanel()
	click("project/name")
	for _, r := range "Rainstorm" {
		e.searchText(r)
	}
	click("window/close")
	if e.finishClose() || e.closing == nil {
		t.Fatal("pending project change lost")
	}
	click("close/cancel")
	if !e.projectChanged() || !e.panelOpen {
		t.Fatal("lost draft")
	}
	click("window/close")
	e.finishClose()
	e.execute(platform.KeyEnter, false)
	if !e.finishClose() || e.draft != nil {
		t.Fatal(e.closing)
	}
	data, err := os.ReadFile(filepath.Join(e.root, project.SettingsFile))
	if err != nil || !strings.Contains(string(data), "Rainstorm") {
		t.Fatal("missing project edit", err)
	}
}

func TestWindowCloseConflictAndDiscard(t *testing.T) {
	e, click := projectPanel(t)
	e.execute(platform.KeyN, true)
	s := e.design.s
	s.SetText("// edited\n" + s.Text())
	path := filepath.Join(e.root, s.Path())
	other := "// changed outside\n" + s.SavedText()
	if err := os.WriteFile(path, []byte(other), 0600); err != nil {
		t.Fatal(err)
	}
	e.deferClose()
	if e.finishClose() {
		t.Fatal("unexpected close")
	}
	for range 2 {
		click("close/save")
		if e.finishClose() || e.closing.failure == "" || !s.Edited() {
			t.Fatal("failed save closed the window or overwrote a changed screen")
		}
	}
	// Saving the scenes can succeed before the conflict in the screen.
	// Add another change and discard it together with the screen.
	click("close/cancel")
	saved, err := os.ReadFile(filepath.Join(e.root, e.scene.Path))
	if err != nil {
		t.Fatal(err)
	}
	e.execute(platform.KeyN, true)
	e.deferClose()
	e.finishClose()
	click("close/discard")
	if !e.finishClose() {
		t.Fatal(e.closing)
	}
	for name, want := range map[string]string{e.scene.Path: string(saved), s.Path(): other} {
		got, err := os.ReadFile(filepath.Join(e.root, name))
		if err != nil || string(got) != want {
			t.Fatal("discard wrote source", name, err)
		}
	}
	for _, sc := range e.open {
		if err := sc.Document.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	again := openForUpdate(t, e.root, nil)
	if again.unsaved() || again.design.s.Text() != other {
		t.Fatal("discarded changes reappeared")
	}
	again.execute(platform.KeyZ, true)
	if !again.unsaved() {
		t.Fatal("discard removed saved undo history")
	}
}

func TestWindowCloseCharacter(t *testing.T) {
	root := t.TempDir()
	if err := os.CopyFS(root, os.DirFS("../panels/character/testdata")); err != nil {
		t.Fatal(err)
	}
	a := core.NewApp(store.NewPlugin(), previewTypes{})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Shutdown() })
	e := &studio{root: root, path: "level.scene", charPath: "guide.character"}
	if err := e.Init(a); err != nil {
		t.Fatal(err)
	}
	if _, err := e.char.ed.Swap("hair", "parts/hair_b.gltf#HairB"); err != nil {
		t.Fatal(err)
	}
	e.deferClose()
	if e.finishClose() || !strings.Contains(e.pendingFiles(), "guide.character") {
		t.Fatal("lost inactive character")
	}
	e.confirmClose(false)
	if !e.finishClose() || e.unsaved() {
		t.Fatal(e.closing)
	}
}

// The question about unsaved work takes the release of the keys that asked
// for it, such as Alt+F4.
func TestCloseQuestionDropsModifiers(t *testing.T) {
	e := hierarchyStudio(t)
	e.execute(platform.KeyN, true)
	e.ctrl, e.access.shift, e.alt, e.design.mods = true, true, true, event.ModAlt
	e.deferClose()
	if e.finishClose() || e.closing == nil {
		t.Fatal("no question")
	}
	e.closeInput(core.InputEvent{Kind: core.InputRelease, Device: core.DeviceKeyboard, Code: platform.KeyLeftAlt}, 0, 0)
	e.closeInput(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: platform.KeyEscape}, 0, 0)
	if e.closing != nil || e.ctrl || e.access.shift || e.alt || e.design.mods != 0 {
		t.Fatal("a key is still held", e.ctrl, e.access.shift, e.alt, e.design.mods)
	}
}
