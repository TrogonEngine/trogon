package studio

import (
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/graphics/render/window"
)

func TestWindowSizeOfAProject(t *testing.T) {
	s := hierarchyStudio(t)
	o := s.options()
	if w, h := s.openSize(); w != o.WindowWidth || h != o.WindowHeight {
		t.Fatal("without a file", w, h)
	}
	write := func(text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(desktopPath(s.root)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(desktopPath(s.root), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`{"width":1500,"height":820,"set":[1280,800],"output":1,"assets_height":300}`)
	o.WindowWidth, o.WindowHeight = 1280, 800
	s.prefs = &o
	if w, h := s.openSize(); w != 1500 || h != 820 {
		t.Fatal("remembered", w, h)
	}
	s.openDesktop()
	if s.out.tab != 1 || s.assetTall != 300 {
		t.Fatal("panels", s.out.tab, s.assetTall)
	}
	o.WindowWidth = 1920 // the person chose another size since
	if w, _ := s.openSize(); w != 1920 {
		t.Fatal("the setting must win", w)
	}
	for _, bad := range []string{`{`, `{"width":1,"height":1}`, `{"width":1500,"height":820,"set":[1920,800],"output":200}`} {
		write(bad)
		if w, _ := s.openSize(); w != 1920 {
			t.Fatal("broken file", bad)
		}
	}
}

// A size that is chosen while Studio runs is for the next start.
func TestNewWindowSizeWins(t *testing.T) {
	s := hierarchyStudio(t)
	o := s.options()
	o.WindowWidth, o.WindowHeight = 1280, 800
	s.prefs = &o
	w, h := s.startSize()
	s.win = window.NewPlugin(window.Config{Width: w, Height: h})
	again := func(w, h int) {
		t.Helper()
		if err := s.keepDesktop(); err != nil {
			t.Fatal(err)
		}
		if gotW, gotH := s.openSize(); gotW != w || gotH != h {
			t.Fatalf("opens at %dx%d, want %dx%d", gotW, gotH, w, h)
		}
	}
	again(1280, 800)
	o.WindowWidth, o.WindowHeight = 1920, 1080
	again(1920, 1080)
	// The window of that size, made smaller by hand, stays so.
	s.startSize()
	s.win = window.NewPlugin(window.Config{Width: 1500, Height: 820})
	again(1500, 820)
}

func TestChangeCountInTheCloseQuestion(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 4)
	for range 3 {
		s.execute(platform.KeyRight, false)
	}
	if n := s.scene.Document.Changes(); n != 3 || !strings.Contains(s.pendingFiles(), "(3 changes)") {
		t.Fatal(n, s.pendingFiles())
	}
	s.execute(platform.KeyZ, true)
	if n := s.scene.Document.Changes(); n != 2 {
		t.Fatal("after undo", n)
	}
	if err := s.saveAll(true); err != nil {
		t.Fatal(err)
	}
	if n := s.scene.Document.Changes(); n != 0 {
		t.Fatal("after save", n)
	}
	s.execute(platform.KeyZ, true)
	if n := s.scene.Document.Changes(); n != 1 {
		t.Fatal("undone past the save", n)
	}
	s.execute(platform.KeyRight, false)
	if n := s.scene.Document.Changes(); n != -1 || strings.Contains(s.pendingFiles(), "(") {
		t.Fatal("cannot be counted", n, s.pendingFiles())
	}
}

func TestTabsMoveAndClose(t *testing.T) {
	e, _ := projectPanel(t) // two scenes
	e.panelOpen, e.draft = false, nil
	e.paint(testSize)
	if len(e.tabPlaces) != 2 {
		t.Skip("needs two scenes", len(e.tabPlaces))
	}
	a, b := e.tabPlaces[0], e.tabPlaces[1]
	front := e.scene
	e.hit(center(a.r), testSize, false)
	e.dragTo(image.Pt(b.r.Max.X-10, b.r.Min.Y+5), testSize)
	e.release()
	if e.open[0] != b.scene || e.open[1] != a.scene || e.scene != front {
		t.Fatal("order", e.openNames())
	}
	e.paint(testSize)
	i := slices.IndexFunc(e.tabPlaces, func(t tabPlace) bool { return t.scene != e.scene })
	other := e.tabPlaces[i]
	e.hit(image.Pt(other.r.Min.X+20, other.r.Min.Y+8), testSize, false)
	e.release()
	if e.scene != other.scene {
		t.Fatal("a click shows the scene")
	}
	e.paint(testSize)
	if !e.menuOnTab(center(e.tabPlaces[0].r)) || e.menu == nil {
		t.Fatal("no menu")
	}
	e.runMenu(slices.IndexFunc(e.menu.items, func(it popupItem) bool { return it.label == "Close all others" }))
	if len(e.open) != 1 || e.open[0] != b.scene {
		t.Fatal("close all others", e.openNames())
	}
}

func TestSettingsLeaveTheSceneInSight(t *testing.T) {
	s := hierarchyStudio(t)
	o := s.options()
	s.prefs, s.apply = &o, func(Settings) (Feeds, error) { return Feeds{}, nil }
	for _, size := range []image.Point{{1280, 800}, {960, 600}} {
		s.panelOpen = false
		s.toggleSettings()
		for page := range o.sections() {
			s.page = page
			s.paint(size)
			r := s.viewRect(size)
			if r.Dx() < 200 {
				t.Fatal("no room", r)
			}
			for i, b := range s.buttons {
				if b.bounds.Overlaps(r) || !b.bounds.In(image.Rectangle{Max: size}) {
					t.Fatal(page, size, b.name, b.bounds)
				}
				for _, c := range s.buttons[i+1:] {
					if strings.HasPrefix(b.field, "settings/theme/") && strings.HasPrefix(c.field, "settings/theme/") && b.bounds.Overlaps(c.bounds) {
						t.Fatal("pictures overlap", b.bounds, c.bounds)
					}
				}
			}
		}
	}
}
