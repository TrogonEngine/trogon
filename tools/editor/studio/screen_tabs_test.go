package studio

import (
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func (a layoutAuthor) clickScreenTab(field string) {
	a.t.Helper()
	for _, b := range a.s.buttons {
		if b.field == "screen/"+field {
			a.click(b.bounds.Min.Add(b.bounds.Max).Div(2))
			return
		}
	}
	a.t.Fatal("missing screen tab", field)
}

func TestScreenTabs(t *testing.T) {
	root := t.TempDir()
	original := writeSettings(t, root)
	for _, name := range []string{"ui/map.screen", "game/settings.screen", ".hidden/old.screen"} {
		copyFile(t, original, filepath.Join(root, name))
	}
	a, _, err := designStudio(t, root, false)
	if err != nil {
		t.Fatal(err)
	}
	a.s.paint(a.size)
	a.key(keyCanvas)
	d := &a.s.design
	if !slices.Equal(d.files, []string{"game/settings.screen", "ui/map.screen", "ui/settings.screen"}) || d.names["settings.screen"] != 2 {
		t.Fatal(d.files, d.names)
	}
	a.key(platform.KeyLeftControl, platform.KeyTab)
	if filepath.ToSlash(d.s.Path()) != "game/settings.screen" {
		t.Fatal(d.s.Path(), a.s.status)
	}
	a.key(platform.KeyLeftControl, platform.KeyLeftShift, platform.KeyTab)
	if filepath.ToSlash(d.s.Path()) != "ui/settings.screen" {
		t.Fatal(d.s.Path(), a.s.status)
	}
	if err := d.s.Add(`Text { text: "Draft" }`); err != nil {
		t.Fatal(err)
	}
	draft := d.s.Text()
	a.clickScreenTab("ui/map.screen")
	if filepath.ToSlash(d.s.Path()) != "ui/settings.screen" || !d.s.Edited() || d.s.Text() != draft || !strings.Contains(a.s.status, "Ctrl+S") {
		t.Fatal("switch discarded a draft or did not explain how to save", a.s.status)
	}
	a.key(platform.KeyLeftControl, platform.KeyS)
	a.clickScreenTab("ui/map.screen")
	if data, err := os.ReadFile(original); err != nil || string(data) != draft || filepath.ToSlash(d.s.Path()) != "ui/map.screen" || d.s.Text() != settings {
		t.Fatal(err, d.s.Path(), a.s.status)
	}
	if r, err := a.s.snapshot(); err != nil || !r.Designer || r.Screen != "ui/map.screen" {
		t.Fatal(r, err)
	}
	a.key(keyPlay)
	a.key(platform.KeyLeftControl, platform.KeyTab)
	if d.live == nil || filepath.ToSlash(d.s.Path()) != "ui/map.screen" {
		t.Fatal("switched while playing")
	}
}

func TestScreenTabsRefresh(t *testing.T) {
	root := t.TempDir()
	original := writeSettings(t, root)
	a, _, err := designStudio(t, root, false)
	if err != nil {
		t.Fatal(err)
	}
	a.size = image.Pt(960, 600)
	a.s.paint(a.size)
	a.key(keyCanvas)
	for _, name := range []string{"a", "b", "c", "d", "e", "f"} {
		copyFile(t, original, filepath.Join(root, name+".screen"))
	}
	a.clickScreenTab("refresh")
	a.clickScreenTab("next")
	d := &a.s.design
	if len(d.files) != 7 || filepath.ToSlash(d.s.Path()) != "a.screen" {
		t.Fatal(d.files, d.s.Path())
	}
	if err := os.Remove(filepath.Join(root, "b.screen")); err != nil {
		t.Fatal(err)
	}
	a.clickScreenTab("b.screen")
	if filepath.ToSlash(d.s.Path()) != "a.screen" || slices.Contains(d.files, "b.screen") {
		t.Fatal("opened a missing file", d.files, d.s.Path())
	}
	a.clickScreenTab("prev")
	if filepath.ToSlash(d.s.Path()) != "ui/settings.screen" {
		t.Fatal(d.s.Path())
	}
}
