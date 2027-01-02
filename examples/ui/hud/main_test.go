package main

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen/game"
)

func start(t *testing.T) (*view, *game.UI) {
	t.Helper()
	d := newDive()
	ui, err := newUI(files("ui"), d, func() {})
	if err != nil {
		t.Fatal(err)
	}
	v := newView(ui, d)
	v.begin, v.end = func() {}, func() {}
	v.frame(1280, 720)
	return v, ui
}

// Every screen shows in every style of the example without a mistake. With
// TROGON_HUD_OUT, the pictures go to that folder.
func TestScreens(t *testing.T) {
	v, ui := start(t)
	v.dive.step(3 * time.Second)
	for _, style := range []string{"visor", "night", "light"} {
		if err := ui.SetStyle(style); err != nil {
			t.Fatal(err)
		}
		for _, name := range []string{"", "pause", "style", "layout"} {
			if name != "" {
				if err := ui.Open(name); err != nil {
					t.Fatal(err)
				}
			}
			v.step(time.Second)
			img := v.frame(1280, 720)
			if err := ui.Err(); err != nil {
				t.Errorf("%s in %s: %v", name, style, err)
			}
			ui.CloseAll()
			if dir := os.Getenv("TROGON_HUD_OUT"); dir != "" {
				f, err := os.Create(filepath.Join(dir, style+"-"+name+".png"))
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(f, img); err != nil {
					t.Error(err)
				}
				_ = f.Close()
			}
		}
	}
}

// The menu opens with a key, pauses the game, and all of it comes back after
// the program has been built anew.
func TestRestart(t *testing.T) {
	v, ui := start(t)
	v.step(5 * time.Second)
	if err := ui.SetStyle("night"); err != nil {
		t.Fatal(err)
	}
	v.Event(nil, event.NewKeyEvent(event.KeyPress, event.KeyEscape, 0, event.ModNone))
	if ui.Top() != "pause" {
		t.Fatalf("Esc opens %q", ui.Top())
	}
	was := v.dive.time
	v.step(time.Second)
	if v.dive.time != was {
		t.Error("the game goes on behind the menu")
	}
	text, err := json.Marshal(save(ui, v.dive, 1280, 720))
	if err != nil {
		t.Fatal(err)
	}
	var s saved
	if err := json.Unmarshal(text, &s); err != nil {
		t.Fatal(err)
	}

	v, ui = start(t)
	load(ui, v.dive, s)
	if v.dive.time != was || ui.Style() != "night" || ui.Top() != "pause" {
		t.Errorf("after a restart it is at %v with %q and %q", v.dive.time, ui.Style(), ui.Top())
	}
}
