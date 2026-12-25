package gameui

import (
	"math"
	"slices"
	"strings"
	"testing"
)

func frame(t *testing.T, root *Widget) *Frame {
	t.Helper()
	s, err := Compile(root)
	if err != nil {
		t.Fatal(err)
	}
	f, err := s.Layout(Viewport{Width: 100, Height: 80, Scale: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func TestSafeHUDAndBoundText(t *testing.T) {
	health := &Widget{ID: "health", Style: "readout", Binding: "hp", Box: Box{
		Anchors: Rect{1, 0, 1, 0}, Offsets: Rect{-112, 8, -12, 28},
	}}
	root := &Widget{ID: "hud", Box: Fill(4), Children: []*Widget{health}}
	s, err := Compile(root, "hp")
	if err != nil {
		t.Fatal(err)
	}
	health.ID = "changed"
	root.Children = nil
	data := map[string]string{"hp": "100"}
	for _, tc := range []struct {
		width, height, scale float64
		want                 Rect
	}{
		{1280, 720, 1, Rect{1144, 22, 1244, 42}},
		{1024, 768, 1.5, Rect{830, 28, 980, 58}},
		{2520, 1080, 2, Rect{2268, 34, 2468, 74}},
	} {
		v := Viewport{tc.width, tc.height, tc.scale, Insets{8, 10, 20, 14}}
		f, err := s.Layout(v, data)
		if err != nil {
			t.Fatal(err)
		}
		item, ok := f.Lookup("health")
		if !ok || item.Bounds != tc.want || item.Clip != tc.want || item.Text != "100" || item.Style != "readout" {
			t.Fatalf("%+v: got %+v", tc, item)
		}
		if f.Focus("", false) != "" {
			t.Fatal("HUD captured focus")
		}
	}
	v := Viewport{Width: 300, Height: 100, Scale: 1}
	if _, err := s.Layout(v, nil); err == nil {
		t.Fatal("missing state passed")
	}
	data["hp"] = "72"
	f, err := s.Layout(v, data)
	if err != nil {
		t.Fatal(err)
	}
	data["hp"] = "50"
	if item, _ := f.Lookup("health"); item.Text != "72" {
		t.Fatal("frame mutated")
	}
}

func TestClippingFocusAndActivation(t *testing.T) {
	root := &Widget{ID: "menu", Box: Fill(10), Children: []*Widget{
		{ID: "resume", Box: Fill(0), Action: "play"},
		{ID: "settings", Box: Box{Offsets: Rect{-10, -10, 40, 40}}, Action: "settings"},
		{ID: "decor", Box: Fill(0)},
		{ID: "disabled", Box: Fill(0), Disabled: true, Children: []*Widget{
			{ID: "quit", Box: Fill(0), Action: "quit"},
		}},
		{ID: "outside", Box: Box{Offsets: Rect{80, 0, 100, 20}}, Action: "unreachable"},
	}}
	f := frame(t, root)
	got := []ID{}
	for item := range f.Items() {
		got = append(got, item.ID)
	}
	if !slices.Equal(got, []ID{"menu", "resume", "settings", "decor", "disabled", "quit"}) {
		t.Fatal(got)
	}
	item, _ := f.Lookup("settings")
	if item.Bounds != (Rect{0, 0, 50, 50}) || item.Clip != (Rect{10, 10, 50, 50}) {
		t.Fatal(item)
	}
	for _, tc := range []struct {
		x, y float64
		want ID
	}{
		{9, 9, ""}, {10, 10, "settings"}, {49, 49, "settings"}, {50, 50, "resume"},
		{90, 20, ""}, {20, 70, ""}, {math.NaN(), 10, ""},
	} {
		e, ok := f.Hit(tc.x, tc.y)
		if ok != (tc.want != "") || e.Source != tc.want {
			t.Fatalf("%+v: %+v", tc, e)
		}
		key, activated := f.Activate(tc.want)
		if key != e || activated != ok {
			t.Fatal("input routing diverged")
		}
	}
	if e, _ := f.Activate("resume"); e.Action != "play" {
		t.Fatal(e)
	}
	for _, id := range []ID{"quit", "outside", "decor", "missing"} {
		if _, ok := f.Activate(id); ok {
			t.Errorf("activated %q", id)
		}
	}
	if f.Focus("stale", false) != "resume" || f.Focus("", true) != "settings" ||
		f.Focus("resume", false) != "settings" || f.Focus("settings", false) != "resume" ||
		f.Focus("resume", true) != "settings" {
		t.Fatal("focus order")
	}
}

func TestRejectInvalidTree(t *testing.T) {
	cycle := &Widget{ID: "loop", Box: Fill(0)}
	cycle.Children = []*Widget{cycle}
	for _, tc := range []struct {
		root   *Widget
		reason string
	}{
		{nil, "missing"}, {cycle, "cycle"},
		{&Widget{ID: "bad", Box: Fill(0), Children: []*Widget{{ID: "bad", Box: Fill(0)}}}, "duplicate"},
		{&Widget{ID: "bad", Box: Fill(0), Binding: "missing"}, "binding"},
		{&Widget{ID: "bad", Box: Fill(0), Binding: "hp", Text: "100"}, "binding"},
		{&Widget{ID: "bad", Box: Fill(math.NaN())}, "invalid"},
		{&Widget{ID: "bad", Box: Box{Anchors: Rect{1, 0, 0, 1}}}, "invalid"},
		{&Widget{ID: "bad", Box: Box{Anchors: Rect{0, 0, 2, 1}}}, "invalid"},
		{&Widget{ID: "bad", Box: Box{}}, "invalid"},
	} {
		_, err := Compile(tc.root, "hp")
		if err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("want %s, got %v", tc.reason, err)
		}
	}
	root := &Widget{ID: "screen", Box: Fill(8)}
	if _, err := Compile(root, "hp", "hp"); err == nil {
		t.Fatal("duplicate fields")
	}
	s, err := Compile(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []Viewport{
		{Width: 100, Height: 80, Scale: 0},
		{Width: 100, Height: 80, Scale: math.MaxFloat64},
		{Width: 100, Height: 80, Scale: 1, Safe: Insets{Left: -1}},
		{Width: 100, Height: 80, Scale: 1, Safe: Insets{Top: 80}},
		{Width: math.Inf(1), Height: 80, Scale: 1},
	} {
		if _, err := s.Layout(v, nil); err == nil {
			t.Errorf("accepted %+v", v)
		}
	}
}
