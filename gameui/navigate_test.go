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
