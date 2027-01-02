package game

import (
	"encoding/json"
	"math"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// compass is a part of the HUD that the game draws itself.
var compass = screen.Type{
	Name: "Compass",
	Doc:  "Shows where the player looks.",
	Props: []screen.Prop{
		{Name: "heading", Kind: screen.KindNumber, Live: true, Doc: "In degrees, clockwise from the north."},
		{Name: "shape", Kind: screen.KindChoice, Choices: []string{"strip", "circle"}, Doc: "The default is strip."},
		{Name: "color", Kind: screen.KindColor, Live: true, Doc: "The default is white."},
	},
	Size: func(a *screen.Args) geometry.Size {
		if a.Choice("shape", 0) == 1 {
			return geometry.Sz(96, 96)
		}
		return geometry.Sz(260, 28)
	},
	Draw: func(p *screen.Painting) {
		color, ok := p.Color("color")
		if !ok {
			color = widget.ColorWhite
		}
		b, middle, heading := p.Bounds, p.Bounds.Center(), float64(p.Number("heading", 0))
		round := p.Choice("shape", 0) == 1
		if round {
			p.Canvas.DrawCircle(middle, 47, widget.RGBA(0, 0, 0, .5))
			p.Canvas.StrokeCircle(middle, 47, color, 2)
		} else {
			p.Canvas.DrawRoundRect(b, widget.RGBA(0, 0, 0, .5), 6)
		}
		for i, name := range []string{"N", "E", "S", "W"} {
			turn := math.Remainder(float64(i)*90-heading, 360) // to the right of the middle
			at := geometry.Pt(middle.X+float32(turn)*1.3, middle.Y)
			if round {
				sin, cos := math.Sincos(turn * math.Pi / 180)
				at = middle.Add(geometry.Pt(34*float32(sin), -34*float32(cos)))
			}
			p.Canvas.DrawText(name, geometry.NewRect(at.X-10, at.Y-10, 20, 20), 15, color, true, widget.TextAlignCenter)
		}
		p.Canvas.DrawRect(geometry.NewRect(middle.X-1, b.Min.Y, 2, 6), color)
	},
}

// The player arranges what the game draws itself like everything else.
func TestDrawnPart(t *testing.T) {
	lib, heading := screen.NewLibrary(), state.NewSignal(30.0)
	lib.Register(compass)
	w := &world{UI: New(Options{Options: screen.Options{
		Library: lib, Data: screen.Data{Values: map[string]any{"player.heading": heading}},
		Files: fstest.MapFS{"hud.screen": {Data: []byte(`SafeArea { Hud {
			gap: 8
			Compass { id: compass; heading: player.heading; anchor: top }
			Text { id: objective; text: "Find the fuse"; anchor: top }
			Meter { id: health; label: "Health"; value: 0.7; anchor: bottomLeft }
		} }`)}},
	}})}
	if err := w.Show("hud"); err != nil {
		t.Fatal(err)
	}
	if r := w.part(t, "compass"); r.Size() != geometry.Sz(260, 28) || w.part(t, "objective").Min.Y != r.Max.Y+8 {
		t.Errorf("the compass is at %v, above %v", r, w.part(t, "objective"))
	}
	w.shot(t, "drawn-file")
	if _, changed := w.Image(); changed {
		t.Error("the picture changes although nothing has")
	}
	heading.Set(75)
	if _, changed := w.Image(); !changed {
		t.Error("the compass does not turn")
	}

	w.EditHUD()
	w.tap(Accept, Larger, Larger, Recolor, Recolor, Right)
	want := screen.Part{Anchor: "topRight", Shape: "circle", Scale: 1.2, Color: standOut[1]}
	if got := w.HUD().Parts["compass"]; got != want {
		t.Errorf("the compass is %+v, want %+v", got, want)
	}
	w.StopEditHUD()
	if s := w.part(t, "compass").Size(); math.Abs(float64(s.Width-96*1.2)) > .01 || math.Abs(float64(s.Height-96*1.2)) > .01 {
		t.Errorf("it is %v large", s)
	}
	w.shot(t, "drawn-arranged")

	save, err := json.Marshal(w.HUD())
	if err != nil {
		t.Fatal(err)
	}
	for w.UndoHUD() {
	}
	if s := w.part(t, "compass").Size(); s != geometry.Sz(260, 28) {
		t.Errorf("after undo it is %v", s)
	}
	var back HUD
	if err := json.Unmarshal(save, &back); err != nil || w.SetHUD(back) != nil || w.HUD().Parts["compass"] != want {
		t.Errorf("the save brings back %+v", w.HUD())
	}
	w.ResetHUD()
	if err := w.LayoutHUD("circle"); err != nil || w.HUD().Parts["compass"].Shape != "circle" {
		t.Errorf("the layout circle makes %+v", w.HUD().Parts["compass"])
	}
}
