package screen

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
)

func TestAdaptiveContainers(t *testing.T) {
	const items = `
		Column { id: a; height: 20 }
		Column { id: b; height: 20 }
		Column { visible: false; height: 100 }
		Column { id: c; height: 20 }
		Column { id: d; height: 20 }`
	v := load(t, Options{}, "a.screen", "AutoGrid { minCellWidth: 100; maxColumns: 3; padding: 10; gap: 8;"+items+" }")
	win := offscreen.NewWindow(v.Root)
	defer win.Close()
	draw := func(w, h int) { win.Resize(w, h, 1); win.Draw() }
	rect := func(id string) geometry.Rect {
		return v.Widget(id).(interface{ ScreenBounds() geometry.Rect }).ScreenBounds()
	}
	for _, tc := range []struct{ width, cell, bx, by, dy float32 }{
		{336, 100, 118, 10, 38}, // Three cells, two gaps and both insets.
		{335, 153.5, 171.5, 10, 38},
		{104, 84, 10, 38, 94},
		{636, 200, 218, 10, 38}, // Widen again and respect the column limit.
	} {
		draw(int(tc.width), 200)
		a, b, d := rect("a"), rect("b"), rect("d")
		if a.Width() != tc.cell || b.Min != geometry.Pt(tc.bx, tc.by) || d.Min.Y != tc.dy {
			t.Fatalf("at %g: a %v b %v d %v", tc.width, a, b, d)
		}
	}
	v = load(t, Options{}, "a.screen", `Wrap { gap: 10
		Column { id: a; width: 140; height: 24 }
		Column { id: b; width: 100; height: 32 }
	}`)
	win.SetRoot(v.Root)
	draw(249, 140)
	if rect("b").Min != geometry.Pt(0, 34) {
		t.Fatal("expected a new line", rect("b"))
	}
	draw(250, 140)
	if rect("b").Min != geometry.Pt(150, 0) {
		t.Fatal("expected one line", rect("b"))
	}
}

func TestInvalidAutoGrid(t *testing.T) {
	for _, prop := range []string{"minCellWidth: 0", "maxColumns: -1", "maxColumns: 1.5"} {
		if _, err := Load("a.screen", Options{Files: folder("a.screen", "AutoGrid { "+prop+" }")}); err == nil {
			t.Error("accepted", prop)
		}
	}
}

func TestAdaptiveRecordList(t *testing.T) {
	o := Options{Data: Data{Values: map[string]any{"bag.items": Items{{"name": "A"}, {"name": "B"}, {"name": "C"}}}}}
	v := load(t, o, "bag.screen", `List { items: bag.items; columns: 2; minCellWidth: 140; gap: 10; Column { height: 24; Text { text: item.name } } }`)
	w := offscreen.NewWindow(v.Root)
	defer w.Close()
	for _, tc := range []struct {
		width int
		y     float32
	}{{620, 34}, {288, 68}, {290, 34}} {
		w.Resize(tc.width, 200, 1)
		w.Draw()
		rows := all[*primitives.TextWidget](v.Root)
		if len(rows) != 3 || rows[2].ScreenBounds().Min.Y-rows[0].ScreenBounds().Min.Y != tc.y {
			t.Fatalf("incorrect record layout at %d", tc.width)
		}
	}
}
