// Command pause runs a HUD and pause menu without a renderer, pausing and
// resuming once with the keyboard and once with a gamepad.
package main

import (
	"fmt"
	"log"
	"time"

	"github.com/trogonengine/trogon/gameui"
)

func main() {
	center := gameui.Rect{Left: 0.5, Top: 0.5, Right: 0.5, Bottom: 0.5}
	hud := &gameui.Widget{ID: "hud", Box: gameui.Fill(0), Children: []*gameui.Widget{
		{ID: "health", Binding: "hp", Style: "caption", Box: gameui.Box{
			Offsets: gameui.Rect{Left: 8, Top: 8, Right: 128, Bottom: 32},
		}},
	}}
	menu := &gameui.Widget{ID: "pause", Box: gameui.Fill(0), Style: "dim", Children: []*gameui.Widget{
		{ID: "resume", Text: "Resume", Action: "game.resume", Box: gameui.Box{
			Anchors: center, Offsets: gameui.Rect{Left: -80, Top: -48, Right: 80, Bottom: -4},
		}},
		{ID: "options", Text: "Options", Action: "menu.options", Box: gameui.Box{
			Anchors: center, Offsets: gameui.Rect{Left: -80, Top: 4, Right: 80, Bottom: 48},
		}},
	}}
	view := gameui.Viewport{Width: 1280, Height: 720, Scale: 1.5, Safe: gameui.Insets{Left: 24, Right: 24}}
	layout := func(root *gameui.Widget) *gameui.Frame {
		screen, err := gameui.Compile(root, "hp")
		if err != nil {
			log.Fatal(err)
		}
		frame, err := screen.Layout(view, map[string]string{"hp": "HP 75/100"})
		if err != nil {
			log.Fatal(err)
		}
		return frame
	}
	hudFrame, menuFrame := layout(hud), layout(menu)

	keys := gameui.DefaultKeymap()
	for _, path := range []struct {
		name           string
		pause, confirm gameui.Control
	}{
		{"keyboard", gameui.Control{Device: gameui.Keyboard, Code: "Escape"}, gameui.Control{Device: gameui.Keyboard, Code: "Enter"}},
		{"gamepad", gameui.Control{Device: gameui.Gamepad, Code: "Start"}, gameui.Control{Device: gameui.Gamepad, Code: "A"}},
	} {
		r := gameui.NewRouter(gameui.Options{Pause: "pause", Glide: 80 * time.Millisecond})
		if err := r.Define(gameui.Layer{Name: "hud"}, hudFrame); err != nil {
			log.Fatal(err)
		}
		pause := gameui.Layer{Name: "pause", Modal: true, Default: "resume", Open: 150 * time.Millisecond, Close: 150 * time.Millisecond}
		if err := r.Define(pause, menuFrame); err != nil {
			log.Fatal(err)
		}
		if err := r.Push("hud"); err != nil {
			log.Fatal(err)
		}
		// Open the menu, wait for it, then resume and hold the button.
		script := [][]gameui.Input{{keys.Input(path.pause, gameui.Press), keys.Input(path.pause, gameui.Release)}}
		script = append(script, make([][]gameui.Input, 10)...)
		script = append(script, []gameui.Input{keys.Input(path.confirm, gameui.Press)},
			[]gameui.Input{keys.Input(path.confirm, gameui.Repeat)}, []gameui.Input{keys.Input(path.confirm, gameui.Release)})
		script = append(script, make([][]gameui.Input, 10)...)
		gameplay := 0
		for _, edges := range script {
			for _, in := range edges {
				res := r.Handle(in)
				if res.Event.Action == "game.resume" {
					fmt.Printf("%s: %s from %s\n", path.name, res.Event.Action, res.Event.Source)
					r.Resume()
				}
				if !res.Consumed {
					gameplay++
				}
			}
			r.Advance(16 * time.Millisecond)
		}
		fmt.Printf("%s: paused=%v, gameplay saw %d inputs\n", path.name, r.Paused(), gameplay)
	}
}
