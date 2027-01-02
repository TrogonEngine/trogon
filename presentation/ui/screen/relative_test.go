package screen

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
)

func TestRelative(t *testing.T) {
	v := load(t, Options{}, "r.screen", `Relative {
		gap: 8; padding: 10
		Column { id: tag; width: 16; height: 12; xTarget: title; yTarget: title; yAlign: center; x: 2 }
		Column { id: card; width: 120; height: 60; xTarget: title; xAlign: center; yTarget: title; y: 5 }
		Column { id: title; width: 100; height: 30; anchor: top; y: 10 }
		Column { id: prev; width: 20; height: 10; xTarget: card; xAlign: leftOf; yTarget: card; yAlign: bottom }
	}`)
	w := offscreen.NewWindow(v.Root)
	defer w.Close()
	for _, width := range []int{480, 640, 360} {
		w.Resize(width, 200, 1)
		w.Draw()
		mid := float32(width) / 2
		for name, want := range map[string]geometry.Point{
			"title": geometry.Pt(mid-50, 20), "tag": geometry.Pt(mid+60, 29),
			"card": geometry.Pt(mid-60, 63), "prev": geometry.Pt(mid-88, 113),
		} {
			b := v.Widget(name).(interface{ ScreenBounds() geometry.Rect }).ScreenBounds()
			if b.Min != want {
				t.Errorf("%s at %d: got %v, want %v", name, width, b.Min, want)
			}
		}
	}
}

func TestRelativeValidation(t *testing.T) {
	for _, text := range []string{
		"Relative { Text { id: a; xTarget: typo } }",
		"Relative { Text { id: a; xTarget: a } }",
		"Relative { Text { id: a; yTarget: b }; Text { id: b; yTarget: a } }",
		"Row { Text { xTarget: other } }",
	} {
		if _, err := Load("a.screen", Options{Files: folder("a.screen", text)}); err == nil {
			t.Error("accepted", text)
		}
	}
	load(t, Options{}, "r.screen", "Relative { Text { id: a; xTarget: b }; Text { id: b; yTarget: a } }")
}

func TestInsetsAndPlacement(t *testing.T) {
	for _, tc := range []struct {
		container, options string
		wantX              float32
	}{
		{"Relative", "", 96}, {"Wrap", "", 96}, {"AutoGrid", "minCellWidth: 60;", 132},
	} {
		src := tc.container + " { " + tc.options
		src += `padding: 10; gap: 6
			Column { id: panel; width: 60; height: 46; padding: [4, 6]; margin: [9, 8, 11, 12]
				Column { id: inner; width: fill; height: fill }
			}
			Column { id: next; width: 24; height: 22; `
		if tc.container == "Relative" {
			src += "xTarget: panel"
		}
		v := load(t, Options{}, "box.screen", src+" } }")
		w := offscreen.NewWindow(v.Root)
		w.Resize(258, 128, 1)
		w.Draw()
		bounds := func(id string) geometry.Rect {
			return v.Widget(id).(interface{ ScreenBounds() geometry.Rect }).ScreenBounds()
		}
		panel, inner, next := bounds("panel"), bounds("inner"), bounds("next")
		if panel != geometry.NewRect(19, 18, 60, 46) || inner != geometry.NewRect(23, 24, 52, 34) || next.Min.X != tc.wantX {
			t.Errorf("%s panel=%v inner=%v next=%v", tc.container, panel, inner, next)
		}
		w.Close()
	}
	for _, bad := range []string{"margin: -1", "padding: [4, 2, -1, 0]", "margin: [1, 2, 3]"} {
		if _, err := Load("a.screen", Options{Files: folder("a.screen", "Button { "+bad+" }")}); err == nil {
			t.Error("accepted", bad)
		}
	}
}

func TestInsetControl(t *testing.T) {
	v := load(t, Options{}, "a.screen", `Column { Button { id: play; text: "Play"; width: 140; height: 60; margin: 10; padding: [8, 6] } }`)
	w := offscreen.NewWindow(v.Root)
	defer w.Close()
	w.Draw()
	r := v.Widget("play").(interface{ ScreenBounds() geometry.Rect }).ScreenBounds()
	if r != geometry.NewRect(18, 16, 124, 48) {
		t.Fatal(r)
	}
}
