package screen

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/state"
)

func TestChoiceViews(t *testing.T) {
	for _, tc := range []struct {
		name string
		x, y float32
	}{
		{"ListView", 40, 58}, {"GridView", 125, 25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items := state.NewSignal([]string{"Apple", "Pear", "Plum", "Berry", "Peach", "Mango"})
			selected := state.NewSignal(0)
			changed := -1
			enabled := state.NewSignal(true)
			v := load(t, Options{Data: Data{
				Values:  map[string]any{"bag.items": items, "bag.index": selected, "bag.ready": enabled},
				Actions: map[string]func(){"bag.pick": func() { changed = selected.Get() }},
			}}, "choice.screen", tc.name+` { id: choices; items: bag.items; selected: bag.index; label: "Fruit"; onChange: bag.pick; enabled: bag.ready }`)
			win := offscreen.NewWindow(v.Root)
			defer win.Close()
			win.Resize(310, 84, 1)
			win.Draw()
			w := v.Widget("choices")
			list := w.(interface {
				GetItemCount() int
				AccessibilityLabel() string
			})
			if list.GetItemCount() != 6 || list.AccessibilityLabel() != "Fruit" {
				t.Fatal(list.GetItemCount(), list.AccessibilityLabel())
			}
			pos := geometry.Pt(tc.x, tc.y)
			click := func() {
				win.App.Window().HandleEvent(event.NewMouseEvent(event.MousePress, event.ButtonLeft, event.ButtonStateLeft, pos, pos, 0))
				win.App.Window().HandleEvent(event.NewMouseEvent(event.MouseRelease, event.ButtonLeft, 0, pos, pos, 0))
				win.Draw()
			}
			click()
			if selected.Get() != 1 || changed != 1 {
				t.Errorf("click selected %d, callback %d", selected.Get(), changed)
			}
			win.App.Window().Context().RequestFocus(w)
			key := func(k event.Key) {
				win.App.Window().HandleEvent(event.NewKeyEvent(event.KeyPress, k, 0, 0))
				win.App.Window().HandleEvent(event.NewKeyEvent(event.KeyRelease, k, 0, 0))
				win.Draw()
			}
			scroll := w.Children()[0].(interface{ ScrollOffset() (float32, float32) })
			key(event.KeyEnd)
			if _, y := scroll.ScrollOffset(); y <= 0 {
				t.Error("End did not scroll to the last item")
			}
			if selected.Get() != 5 || changed != 5 {
				t.Errorf("End selected %d, callback %d", selected.Get(), changed)
			}
			enabled.Set(false)
			key(event.KeyHome)
			if selected.Get() != 5 {
				t.Error("changed while disabled")
			}
			enabled.Set(true)
			items.Set([]string{})
			win.Draw()
			if list.GetItemCount() != 0 {
				t.Fatal("non-empty list")
			}
			items.Set([]string{"New", "More"})
			win.Draw()
			if list.GetItemCount() != 2 {
				t.Fatal("lost update")
			}
			if _, y := scroll.ScrollOffset(); y != 0 {
				t.Errorf("offset %v hides the replacement items", y)
			}
			click()
			if selected.Get() != 1 || changed != 1 {
				t.Errorf("second item unreachable after shrink: selected %d", selected.Get())
			}
			key(event.KeyHome)
			if selected.Get() != 0 || changed != 0 {
				t.Error("did not select replacement item")
			}
		})
	}
}

func TestChoiceProperties(t *testing.T) {
	for _, src := range []string{
		`ListView { items: ["A"]; selected: 1.5 }`,
		`GridView { items: ["A"]; selected: -2 }`,
		`ListView { rowHeight: 0 }`, `GridView { cellHeight: -1 }`,
		`GridView { icons: ["missing.png"] }`, `GridView { icons: [1] }`, `GridView { gap: -1 }`, `GridView { cellWidth: 0 }`,
		`ListView { items: [1] }`,
	} {
		if _, err := Load("bad.screen", Options{Files: folder("bad.screen", src)}); err == nil {
			t.Error("accepted", src)
		}
	}
	labels := state.NewSignal([]string{"A", "B"})
	c := choices{items: labels}
	row := c.label(1)
	if texts(row) != "B" {
		t.Fatal(texts(row))
	}
	labels.Set([]string{"X", "Y"})
	if texts(row) != "Y" {
		t.Fatal("cached label did not update")
	}
	labels.Set([]string{})
	if texts(row) != "" {
		t.Fatal("stale label after shrink")
	}
}
