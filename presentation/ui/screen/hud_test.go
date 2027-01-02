package screen

import (
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/core/gauge"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

const hudFile = `Hud {
    gap: 10
    padding: 20
    Bar { id: health; value: player.health; anchor: bottomLeft }
    Gauge { id: air; value: 0.5; shape: arc; diameter: 60; anchor: bottomLeft }
    Text { id: hint; text: "Hint"; anchor: top; y: 30; visible: hud.hint }
    List { id: hand; items: hand; direction: horizontal; gap: 5; anchor: bottomRight; Spacer { width: 20; height: 20 } }
    Gauge { value: 1; anchor: right }
}`

func find[T widget.Widget](w widget.Widget) (all []T) {
	if x, ok := w.(T); ok {
		all = append(all, x)
	}
	for _, c := range w.Children() {
		all = append(all, find[T](c)...)
	}
	return all
}

func TestHud(t *testing.T) {
	parts, hint := state.NewSignal(Parts{}), state.NewSignal(false)
	s := Open("hud.screen", Options{
		Files: folder("hud.screen", hudFile, "Bar.screen", `Column { property value; Gauge { id: gauge; value: value } }`),
		Data:  Data{Values: map[string]any{"player.health": .5, "hud.hint": hint, "hand": Items{{}, {}, {}}}, Parts: parts},
	})
	if s.Err() != nil {
		t.Fatal(s.Err())
	}
	win := offscreen.NewWindow(s)
	defer win.Close()
	win.Resize(640, 360, 1)
	at := func(id string) geometry.Rect {
		t.Helper()
		win.Draw()
		for _, p := range s.View().Parts() {
			if p.ID == id {
				return p.Widget.(interface{ ScreenBounds() geometry.Rect }).ScreenBounds()
			}
		}
		t.Fatalf("there is no part %s", id)
		return geometry.Rect{}
	}
	check := func(what, id string, x, y, w, h float32) {
		t.Helper()
		if got, want := at(id), geometry.NewRect(x, y, w, h); got != want {
			t.Errorf("%s: %s is at %v, want %v", what, id, got, want)
		}
	}

	ids := make([]string, 0, 4)
	for _, p := range s.View().Parts() {
		ids = append(ids, p.ID)
		if p.Hud == nil {
			t.Errorf("%s is in no Hud", p.ID)
		}
	}
	if !slices.Equal(ids, []string{"health", "air", "hint", "hand"}) {
		t.Fatalf("parts %v", ids)
	}
	hand := s.View().Parts()[3]
	if hand.File != (Part{Anchor: "bottomRight", Shape: "horizontal"}) || !slices.Equal(hand.Shapes, []string{"vertical", "horizontal", "circle"}) {
		t.Errorf("hand is %+v", hand)
	}
	if p := s.View().Parts()[0]; p.File.Shape != "bar" || len(p.Shapes) != 4 { // the gauge is in the form
		t.Errorf("health is %+v", p)
	}

	check("file", "health", 20, 328, 220, 12)
	check("file", "air", 20, 258, 60, 60)
	check("file", "hand", 550, 320, 70, 20)
	if !at("hint").IsEmpty() {
		t.Error("the hint shows")
	}

	parts.Set(Parts{
		"health": {Anchor: "top", Shape: "circle"}, "air": {Shape: "no such shape"},
		"hint": {Anchor: "topLeft", X: 5, Y: 6, Show: ShowAlways}, "hand": {Shape: "vertical"}, "nobody": {Anchor: anchors[0]},
	})
	check("arranged", "health", 284, 20, 72, 72)
	check("arranged", "air", 20, 280, 60, 60) // health has left the column
	check("arranged", "hand", 600, 270, 20, 70)
	if r := at("hint"); r.Min != geometry.Pt(25, 26) || r.IsEmpty() {
		t.Errorf("the hint is at %v", r)
	}
	if shape := find[*gauge.Widget](s)[1].Shape(); shape != gauge.Arc {
		t.Errorf("a shape that does not exist makes %v", shape)
	}
	parts.Set(Parts{"hint": {Show: ShowNever}, "hand": {Shape: "circle"}, "health": {Anchor: "nowhere"}})
	hint.Set(true)
	check("back", "health", 20, 328, 220, 12)
	if !at("hint").IsEmpty() {
		t.Error("the hint shows although it never should")
	}
	if r := at("hand"); r.Width() < 40 || r.Height() < 40 {
		t.Errorf("a circle of three is %v", r)
	}

	// What the user has arranged outlives a reload.
	if err := s.Reload(); err != nil {
		t.Fatal(err)
	}
	if r := at("hand"); r.Height() < 40 || !at("hint").IsEmpty() {
		t.Errorf("after a reload the hand is %v", r)
	}
	parts.Set(nil)
	if at("hint").IsEmpty() {
		t.Error("the hint does not follow the program again")
	}
}

func TestHudMistakes(t *testing.T) {
	for src, want := range map[string]string{
		`Gauge { shape: round }`:                 "shape takes one of bar, circle, arc",
		`Gauge { segments: 1.5 }`:                "segments must be a whole number",
		`Gauge { thickness: 0 }`:                 "thickness must be greater than 0",
		`Circle { circleRadius: -1 }`:            "circleRadius cannot be less than 0",
		`Hud { Text { id: a }; Text { id: a } }`: "used twice",
	} {
		_, err := Load("a.screen", Options{Files: folder("a.screen", src)})
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %s", src, err, want)
		}
	}
	// Without Data.Parts everything is as in the file.
	v, err := Load("a.screen", Options{Files: folder("a.screen", `Hud { Gauge { id: a; shape: circle } }`)})
	if err != nil || len(v.Parts()) != 1 || find[*gauge.Widget](v.Root)[0].Shape() != gauge.Circle {
		t.Errorf("%v", err)
	}
}
