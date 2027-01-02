package studio

import (
	"bytes"
	"errors"
	"image"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestSettingsPanel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "Studio", "settings.json")
	opts, err := ReadSettings(path)
	if err != nil || opts != DefaultSettings() {
		t.Fatal(opts, err)
	}
	e := openForUpdate(t, sampleProject(t), nil)
	e.prefs = &opts
	e.apply = func(s Settings) (Feeds, error) { return Feeds{}, s.Write(path) }
	e.setIdle()
	size := image.Pt(960, 600)
	click := func(id string) {
		t.Helper()
		e.paint(size)
		for _, b := range e.buttons {
			if b.field == id {
				e.hit(b.bounds.Min.Add(b.bounds.Max).Div(2), size, false)
				return
			}
		}
		t.Fatal("missing button", id)
	}
	click("menu")
	click("sheet/menu/studio.settings")
	e.execute(platform.KeyN, true)
	e.hit(image.Pt(480, 300), size, false)
	if !e.panelOpen || e.unsaved() || !e.busy() {
		t.Fatal("settings did not capture input")
	}
	click("settings/save")
	click("settings/save-time/minus")
	click("settings/autosave")
	click("settings/restore")
	click("settings/refresh")
	click("settings/check-time/add")
	click("settings/idle-time/add")
	if e.idle != 2*time.Minute {
		t.Fatal(e.idle)
	}
	click("settings/restart")
	if e.idle != 0 {
		t.Fatal("restart still enabled")
	}
	e.updateVersion = "pending"
	click("settings/update")
	click("settings/live")
	click("settings/camera")
	click("settings/orbit/add")
	click("settings/grid-snap")
	click("settings/move/add")
	if e.snap(.42) != .5 {
		t.Fatal(e.snap(.42))
	}
	click("settings/snap")
	click("settings/light")
	click("settings/hints")
	click("settings/done")
	want := DefaultSettings()
	want.SaveSeconds, want.CheckMinutes, want.RestartSeconds, want.MoveCM, want.OrbitPercent = 120, 120, 120, 50, 125
	want.Autosave, want.RestoreSession, want.AutoUpdate, want.AutoRestart = false, false, false, false
	want.LiveReload, want.GridSnap, want.ShortcutHints = false, false, false
	got, err := ReadSettings(path)
	if err != nil || got != want || e.options() != want || e.panelOpen || e.snap(.42) != .42 || e.updateVersion != "" {
		t.Fatal(got, e.options(), err)
	}
	before := e.current().local
	e.execute(platform.KeyRight, false)
	if e.current().local[0] != before[0]+.5 {
		t.Fatal("incorrect move step")
	}
	e.execute(platform.KeyComma, true)
	click("settings/reset")
	e.execute(platform.KeyEscape, false)
	if e.panelOpen || e.options() != DefaultSettings() || e.idle != time.Minute {
		t.Fatal(e.options())
	}
}

func TestSettingsErrors(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, data := range []string{"{", "null", `{"restart_seconds":-1}`, `{"move_cm":0}`} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		opts, err := ReadSettings(path)
		if err == nil || opts.AutoUpdate || opts.Autosave || opts.RestoreSession {
			t.Fatal(opts, err)
		}
	}
	old := DefaultSettings()
	e := new(studio)
	e.prefs = &old
	e.apply = func(s Settings) (Feeds, error) { return Feeds{}, errors.New("read only") }
	next := old
	next.Autosave = false
	e.change(next)
	if e.options() != old || !e.prefsFailed {
		t.Fatal("failed save applied preferences")
	}
}

func settingsProject(t *testing.T, root, path string, opts Settings) *studio {
	t.Helper()
	a := core.NewApp(store.NewPlugin(), previewTypes{}, &lift{})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Shutdown() })
	e := &studio{root: root, path: path, screenPath: "screens/hud.screen", charPath: "guide.character"}
	e.prefs = &opts
	e.setIdle()
	if err := e.Init(a); err != nil {
		t.Fatal(err)
	}
	return e
}

func TestSaveAllViews(t *testing.T) {
	for _, mode := range []string{"autosave", "restart", "manual", "external"} {
		t.Run(mode, func(t *testing.T) {
			root := sampleProject(t)
			if err := os.CopyFS(root, os.DirFS("../panels/character/testdata")); err != nil {
				t.Fatal(err)
			}
			opts := DefaultSettings()
			opts.Autosave = mode == "autosave"
			e := settingsProject(t, root, "scenes/marker.scene,scenes/platform.scene", opts)
			e.execute(platform.KeyN, true)
			e.execute(platform.KeyTab, true)
			e.execute(platform.KeyN, true)
			s := e.design.s
			s.SetText("// Edited\n" + s.Text())
			c := e.char.ed
			if _, err := c.Swap("hair", "parts/hair_b.gltf#HairB"); err != nil {
				t.Fatal(err)
			}
			read := func(name string) []byte {
				t.Helper()
				b, err := os.ReadFile(filepath.Join(root, name))
				if err != nil {
					t.Fatal(err)
				}
				return b
			}
			if !s.Dirty() || !c.Dirty() || e.char.on || e.design.on {
				t.Fatal("expected edits in inactive views")
			}
			now := time.Now()
			e.autoSave(now, true)
			now = now.Add(5 * time.Minute)
			e.autoSave(now, true)
			e.panelOpen = true
			e.autoSave(now.Add(time.Minute), false)
			e.panelOpen = false
			if !s.Dirty() || !c.Dirty() {
				t.Fatal("saved during input or settings")
			}
			e.autoSave(now.Add(2*time.Minute), false)
			switch mode {
			case "manual":
				e.execute(platform.KeyS, true)
			case "restart", "external":
				if !c.Dirty() {
					t.Fatal("autosave was disabled")
				}
				external := append(read(c.Path()), '\n')
				if mode == "external" {
					if err := os.WriteFile(filepath.Join(root, c.Path()), external, 0600); err != nil {
						t.Fatal(err)
					}
				}
				e.updateVersion = "ready"
				e.quietSince = now
				called := false
				e.restart = func(_ string, _ Resume) error { called = true; return nil }
				for i := 1; i <= 2; i++ {
					quit := e.tryRestart(now.Add(time.Duration(i)*time.Minute), false)
					if mode == "restart" {
						if !called || !quit {
							t.Fatal(e.status)
						}
						break
					}
					if called || quit || !c.Dirty() || !bytes.Equal(read(c.Path()), external) {
						t.Fatal("lost external edit or restarted on failure", e.status)
					}
				}
				if mode == "external" {
					return
				}
			}
			preset, err := c.Preset().Marshal()
			if err != nil || e.unsaved() || !bytes.Equal(read(c.Path()), preset) || string(read(s.Path())) != s.Text() {
				t.Fatal(err, e.status)
			}
			for _, sc := range e.open {
				snapshot, err := sc.Document.Snapshot()
				if err != nil || !bytes.Equal(read(sc.Path), snapshot) {
					t.Fatal(sc.Path, err)
				}
			}
		})
	}
}

func TestSettingsRestoreSession(t *testing.T) {
	root := sampleProject(t)
	if err := os.CopyFS(root, os.DirFS("../panels/character/testdata")); err != nil {
		t.Fatal(err)
	}
	opts := DefaultSettings()
	path := "scenes/marker.scene,scenes/platform.scene"
	e := settingsProject(t, root, path, opts)
	e.execute(platform.KeyTab, true)
	e.execute(platform.KeyN, true)
	want := e.current().id
	for _, sc := range e.open {
		if err := sc.Document.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(e.design.s.Close(), e.char.ed.Close()); err != nil {
		t.Fatal(err)
	}
	s := settingsProject(t, root, path, opts)
	if s.current().id != want || !s.unsaved() || s.scene.Path != "scenes/platform.scene" {
		t.Fatal(s.status)
	}
	s.execute(platform.KeyS, true)
	for _, sc := range s.open {
		if err := sc.Document.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := errors.Join(s.design.s.Close(), s.char.ed.Close()); err != nil {
		t.Fatal(err)
	}
	opts.RestoreSession = false
	if q := settingsProject(t, root, path, opts); q.scene.Path != "scenes/marker.scene" {
		t.Fatal("restore still enabled")
	}
	opts.RestoreSession = true
	if q := settingsProject(t, root, "scenes/marker.scene", opts); len(q.open) != 1 {
		t.Fatal("ignored explicit scene list")
	}
}
