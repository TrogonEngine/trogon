package gameui

import "testing"

func TestNavigateDirections(t *testing.T) {
	cell := func(id ID, x, y float64) *Widget {
		return &Widget{ID: id, Action: Action(id), Box: Box{Offsets: Rect{x, y, x + 10, y + 10}}}
	}
	grid := frame(t, &Widget{ID: "grid", Box: Fill(0), Children: []*Widget{
		cell("a", 0, 0), cell("b", 20, 0), cell("c", 0, 20), cell("d", 20, 20),
		cell("far", 60, 2), {ID: "off", Disabled: true, Action: "x", Box: Box{Offsets: Rect{0, 40, 10, 50}}},
		cell("e", 0, 60),
	}})
	for _, tc := range []struct {
		from ID
		dir  Button
		want ID
	}{
		{"a", Right, "b"}, {"b", Right, "far"}, {"far", Right, "a"}, {"a", Left, "far"},
		{"a", Down, "c"}, {"c", Down, "e"}, {"e", Down, "a"}, {"a", Up, "e"},
		{"d", Up, "b"}, {"d", Left, "c"}, {"d", Down, "e"}, {"b", Up, "d"},
		{"c", Right, "d"}, {"e", Right, "d"}, {"e", Left, "e"},
		{"a", Confirm, "a"}, {"a", Down | Right, "c"}, {"a", Cancel | Up, "e"},
		{"", Down, "a"}, {"off", Right, "a"}, {"missing", Up, "e"}, {"", Left, "e"},
	} {
		if got := grid.Navigate(tc.from, tc.dir); got != tc.want {
			t.Errorf("%s %b: got %q, want %q", tc.from, tc.dir, got, tc.want)
		}
	}
	if empty := frame(t, &Widget{ID: "empty", Box: Fill(0)}); empty.Navigate("", Down) != "" {
		t.Fatal("focus without controls")
	}
}

// Controls below each other have nothing beside them, whatever their anchors
// and however their centres round.
func TestNavigateCentredColumn(t *testing.T) {
	for _, width := range []float64{1280, 1366, 1600, 1920, 2560, 3840} {
		root := &Widget{ID: "menu", Box: Fill(0)}
		for i, anchors := range []Rect{{.5, .5, .5, .5}, {.1, .5, .9, .5}, {.25, .5, .75, .5}} {
			y := float64(i) * 50
			root.Children = append(root.Children, &Widget{ID: ID("abc"[i : i+1]), Action: "x", Box: Box{anchors, Rect{-9, y, 9, y + 40}}})
		}
		s, err := Compile(root)
		if err != nil {
			t.Fatal(err)
		}
		f, err := s.Layout(Viewport{Width: width, Height: width * 9 / 16, Scale: 1, Safe: Insets{Left: 24, Right: 24}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		for _, from := range []ID{"a", "b", "c"} {
			for _, dir := range []Button{Left, Right} {
				if to := f.Navigate(from, dir); to != from {
					t.Errorf("width %v: %b from %q goes to %q", width, dir, from, to)
				}
			}
		}
		if f.Navigate("a", Down) != "b" || f.Navigate("c", Down) != "a" {
			t.Errorf("width %v: Down does not go through the column", width)
		}
	}
}

func TestKeymapUnifiesDevices(t *testing.T) {
	k := DefaultKeymap()
	for _, tc := range []struct {
		code string
		dev  Device
		want Button
	}{
		{"Enter", Keyboard, Confirm}, {"A", Gamepad, Confirm}, {"Escape", Keyboard, Cancel | Pause},
		{"B", Gamepad, Cancel}, {"Start", Gamepad, Pause}, {"ArrowDown", Keyboard, Down},
		{"DPadDown", Gamepad, Down}, {"W", Keyboard, 0}, {"Enter", Gamepad, 0},
	} {
		c := Control{tc.dev, tc.code}
		if in := k.Input(c, Repeat); in != (Input{c, tc.want, Repeat}) {
			t.Errorf("%+v: %+v", c, in)
		}
	}
}
