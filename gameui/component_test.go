package gameui

import (
	"slices"
	"strings"
	"testing"
)

func library() Library {
	return Library{
		"meter": {Params: []string{"value"}, Root: &Widget{Style: "meter", Children: []*Widget{
			{ID: "fill", Style: "meter.fill", Box: Fill(2)},
			{ID: "value", Style: "caption", Binding: "value", Box: Fill(4)},
		}}},
		"button": {Params: []string{"label"}, Root: &Widget{Style: "button", Binding: "label"}},
		"panel": {Params: []string{"title"}, Root: &Widget{Style: "panel", Children: []*Widget{
			{ID: "title", Binding: "title", Box: Box{Rect{0, 0, 1, 0}, Rect{16, 16, -16, 56}}},
			{ID: "close", Use: "button", Bind: map[string]string{"label": "title"}, Action: "menu.close",
				Box: Box{Anchors: Rect{1, 0, 1, 0}, Offsets: Rect{-48, 16, -16, 48}}},
		}}},
		"unused": {Root: &Widget{Text: "spare"}},
	}
}

func hud() *Widget {
	return &Widget{ID: "hud", Box: Fill(16), Children: []*Widget{
		{ID: "health", Use: "meter", Bind: map[string]string{"value": "hp"}, Box: Box{Offsets: Rect{0, 0, 200, 24}}},
		{ID: "stamina", Use: "meter", Bind: map[string]string{"value": "sp"}, Style: "meter.stamina",
			Box: Box{Offsets: Rect{0, 32, 200, 56}}},
		{ID: "clock", Binding: "time", Box: Box{Anchors: Rect{1, 0, 1, 0}, Offsets: Rect{-96, 0, 0, 24}}},
	}}
}

func pause() *Widget {
	center := Rect{0.5, 0.5, 0.5, 0.5}
	button := func(id ID, label string, action Action, top float64) *Widget {
		return &Widget{ID: id, Use: "button", Bind: map[string]string{"label": label}, Action: action,
			Box: Box{Anchors: Rect{0, 0, 1, 0}, Offsets: Rect{16, top, -16, top + 40}}}
	}
	return &Widget{ID: "pause", Style: "dim", Box: Fill(0), Children: []*Widget{
		{ID: "menu", Use: "panel", Bind: map[string]string{"title": "paused"},
			Box: Box{Anchors: center, Offsets: Rect{-160, -120, 160, 120}}, Children: []*Widget{
				button("resume", "resume", "game.resume", 72),
				button("quit", "quit", "game.quit", 128),
			}},
	}}
}

type snapshot struct {
	id     ID
	bounds Rect
	text   string
}

func run(t *testing.T, root *Widget, v Viewport, values map[string]string, fields ...string) []snapshot {
	t.Helper()
	s, err := library().Compile(root, fields...)
	if err != nil {
		t.Fatal(err)
	}
	f, err := s.Layout(v, values)
	if err != nil {
		t.Fatal(err)
	}
	var out []snapshot
	for i := range f.Items() {
		out = append(out, snapshot{i.ID, i.Bounds, i.Text})
	}
	return out
}

func TestHeadlessHUDAndPauseMenu(t *testing.T) {
	hudValues := map[string]string{"hp": "75/100", "sp": "40", "time": "12:00"}
	menuValues := map[string]string{"paused": "Paused", "resume": "Resume", "quit": "Quit"}
	views := []Viewport{
		{Width: 1920, Height: 1080, Scale: 1},
		{Width: 2560, Height: 1080, Scale: 2, Safe: Insets{Left: 40, Right: 40}},
		{Width: 1024, Height: 768, Scale: 1.5, Safe: Insets{Top: 12}},
	}
	for _, v := range views {
		h := run(t, hud(), v, hudValues, "hp", "sp", "time")
		m := run(t, pause(), v, menuValues, "paused", "resume", "quit")
		for range 3 {
			if again := run(t, hud(), v, hudValues, "hp", "sp", "time"); !slices.Equal(h, again) {
				t.Fatalf("HUD layout changed between runs:\n%v\n%v", h, again)
			}
			if again := run(t, pause(), v, menuValues, "paused", "resume", "quit"); !slices.Equal(m, again) {
				t.Fatalf("menu layout changed between runs:\n%v\n%v", m, again)
			}
		}
		ids := func(items []snapshot) []ID {
			var out []ID
			for _, i := range items {
				out = append(out, i.id)
			}
			return out
		}
		if got := ids(h); !slices.Equal(got, []ID{"hud", "health", "health/fill", "health/value",
			"stamina", "stamina/fill", "stamina/value", "clock"}) {
			t.Fatal(got)
		}
		if got := ids(m); !slices.Equal(got, []ID{"pause", "menu", "menu/title", "menu/close", "resume", "quit"}) {
			t.Fatal(got)
		}
	}

	s, err := library().Compile(pause(), "paused", "resume", "quit")
	if err != nil {
		t.Fatal(err)
	}
	f, err := s.Layout(views[0], menuValues)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id     ID
		bounds Rect
		text   string
		style  string
		action Action
	}{
		{"menu", Rect{800, 420, 1120, 660}, "", "panel", ""},
		{"menu/title", Rect{816, 436, 1104, 476}, "Paused", "", ""},
		{"menu/close", Rect{1072, 436, 1104, 468}, "Paused", "button", "menu.close"},
		{"resume", Rect{816, 492, 1104, 532}, "Resume", "button", "game.resume"},
		{"quit", Rect{816, 548, 1104, 588}, "Quit", "button", "game.quit"},
	} {
		item, ok := f.Lookup(tc.id)
		if !ok || item.Bounds != tc.bounds || item.Text != tc.text || item.Style != tc.style || item.Action != tc.action {
			t.Errorf("%s: got %+v", tc.id, item)
		}
	}
	if f.Focus("", false) != "menu/close" || f.Focus("menu/close", false) != "resume" || f.Focus("quit", false) != "menu/close" {
		t.Fatal("focus order")
	}
	if e, ok := f.Hit(900, 510); !ok || e != (Event{"resume", "game.resume"}) {
		t.Fatal(e)
	}

	s, err = library().Compile(hud(), "hp", "sp", "time")
	if err != nil {
		t.Fatal(err)
	}
	f, err = s.Layout(views[1], hudValues)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		id          ID
		bounds      Rect
		text, style string
	}{
		{"health", Rect{72, 32, 472, 80}, "", "meter"},
		{"health/value", Rect{80, 40, 464, 72}, "75/100", "caption"},
		{"stamina", Rect{72, 96, 472, 144}, "", "meter.stamina"},
		{"stamina/fill", Rect{76, 100, 468, 140}, "", "meter.fill"},
		{"stamina/value", Rect{80, 104, 464, 136}, "40", "caption"},
		{"clock", Rect{2296, 32, 2488, 80}, "12:00", ""},
	} {
		item, ok := f.Lookup(tc.id)
		if !ok || item.Bounds != tc.bounds || item.Text != tc.text || item.Style != tc.style {
			t.Errorf("%s: got %+v", tc.id, item)
		}
	}
	if f.Focus("", false) != "" {
		t.Fatal("HUD captured focus")
	}
}

func TestComponentOverridesAndSnapshot(t *testing.T) {
	lib := Library{"badge": {Root: &Widget{Text: "new", Style: "badge", Action: "open", Disabled: true}}}
	root := &Widget{ID: "root", Box: Fill(0), Children: []*Widget{
		{ID: "a", Use: "badge", Box: Fill(0)},
		{ID: "b", Use: "badge", Text: "sale", Style: "hot", Action: "buy", Box: Fill(1)},
	}}
	s, err := lib.Compile(root)
	if err != nil {
		t.Fatal(err)
	}
	lib["badge"].Root.Text = "mutated"
	f, err := s.Layout(Viewport{Width: 10, Height: 10, Scale: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := f.Lookup("a")
	b, _ := f.Lookup("b")
	if a.Text != "new" || a.Style != "badge" || a.Action != "open" || !a.Disabled ||
		b.Text != "sale" || b.Style != "hot" || b.Action != "buy" || !b.Disabled {
		t.Fatalf("%+v %+v", a, b)
	}
}

func TestRejectInvalidComponents(t *testing.T) {
	meter := Component{Params: []string{"value"}, Root: &Widget{Binding: "value"}}
	use := func(name string, bind map[string]string) *Widget {
		return &Widget{ID: "root", Box: Fill(0), Children: []*Widget{{ID: "x", Box: Fill(0), Use: name, Bind: bind}}}
	}
	ok := &Widget{ID: "root", Box: Fill(0)}
	for _, tc := range []struct {
		name   string
		lib    Library
		root   *Widget
		reason string
	}{
		{"self cycle", Library{"a": {Root: &Widget{Children: []*Widget{{ID: "x", Box: Fill(0), Use: "a"}}}}}, ok,
			"cyclic component reference a -> a"},
		{"indirect cycle", Library{
			"a": {Root: &Widget{Children: []*Widget{{ID: "x", Box: Fill(0), Use: "b"}}}},
			"b": {Root: &Widget{Children: []*Widget{{ID: "y", Box: Fill(0), Children: []*Widget{{ID: "z", Box: Fill(0), Use: "c"}}}}}},
			"c": {Root: &Widget{Children: []*Widget{{ID: "w", Box: Fill(0), Use: "a"}}}},
		}, ok, "cyclic component reference a -> b -> c -> a"},
		{"unknown in library", Library{"a": {Root: &Widget{Children: []*Widget{{ID: "x", Box: Fill(0), Use: "nope"}}}}}, ok,
			`component "a": unknown component "nope"`},
		{"unknown in tree", Library{}, use("nope", nil), `widget "x": unknown component "nope"`},
		{"unused bad binding", Library{"a": {Params: []string{"p"}, Root: &Widget{Children: []*Widget{
			{ID: "t", Box: Fill(0), Binding: "hp"}}}}}, ok,
			`widget "a/t" in component "a": unknown or conflicting text binding "hp"`},
		{"root binding", Library{"a": {Root: &Widget{Binding: "hp"}}}, ok,
			`in component "a": unknown or conflicting text binding "hp"`},
		{"missing parameter", Library{"meter": meter}, use("meter", nil),
			`widget "x": parameter "value" of component "meter" is not bound`},
		{"unknown field", Library{"meter": meter}, use("meter", map[string]string{"value": "mp"}),
			`binds unknown field "mp"`},
		{"extra parameter", Library{"meter": meter}, use("meter", map[string]string{"value": "hp", "max": "hp"}),
			`component "meter" has no parameter "max"`},
		{"nested unknown field", Library{"meter": meter, "bar": {Params: []string{"v"}, Root: &Widget{Children: []*Widget{
			{ID: "m", Box: Fill(0), Use: "meter", Bind: map[string]string{"value": "hp"}}}}}}, ok,
			`widget "bar/m" in component "bar": parameter "value" of component "meter" binds unknown field "hp"`},
		{"instance binding", Library{"meter": meter}, &Widget{ID: "x", Box: Fill(0), Use: "meter", Binding: "hp",
			Bind: map[string]string{"value": "hp"}}, "cannot have a binding"},
		{"text over binding", Library{"meter": meter}, &Widget{ID: "x", Box: Fill(0), Use: "meter", Text: "1",
			Bind: map[string]string{"value": "hp"}}, "text conflicts with binding"},
		{"bind without component", Library{}, &Widget{ID: "x", Box: Fill(0), Bind: map[string]string{"a": "hp"}},
			"without a component"},
		{"root instance", Library{"a": {Root: &Widget{Use: "b"}}, "b": {Root: &Widget{}}}, ok, "root cannot be an instance"},
		{"missing root", Library{"a": {}}, ok, "missing root"},
		{"empty name", Library{"": {Root: &Widget{}}}, ok, "name must be"},
		{"slash name", Library{"a/b": {Root: &Widget{}}}, ok, "name must be"},
		{"duplicate parameter", Library{"a": {Params: []string{"p", "p"}, Root: &Widget{}}}, ok, "duplicate parameter"},
		{"nil child", Library{"a": {Root: &Widget{Children: []*Widget{nil}}}}, ok, `missing widget or ID in component "a"`},
		{"duplicate expanded ID", Library{"meter": meter}, &Widget{ID: "root", Box: Fill(0), Children: []*Widget{
			{ID: "m", Box: Fill(0), Use: "meter", Bind: map[string]string{"value": "hp"}},
			{ID: "m", Box: Fill(0)},
		}}, `duplicate widget "m"`},
	} {
		_, err := tc.lib.Compile(tc.root, "hp")
		if err == nil || !strings.Contains(err.Error(), tc.reason) {
			t.Errorf("%s: want %q, got %v", tc.name, tc.reason, err)
		}
	}
	loop := &Widget{ID: "loop", Box: Fill(0)}
	loop.Children = []*Widget{loop}
	if _, err := (Library{"a": {Root: &Widget{Children: []*Widget{loop}}}}).Compile(ok); err == nil ||
		!strings.Contains(err.Error(), `cycle at widget "a/loop"`) {
		t.Fatal(err)
	}
}
