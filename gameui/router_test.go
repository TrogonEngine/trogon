package gameui

import (
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

const tick = 16 * time.Millisecond

var (
	kEnter, kSpace, kEsc = Control{Keyboard, "Enter"}, Control{Keyboard, "Space"}, Control{Keyboard, "Escape"}
	kDown, kBack         = Control{Keyboard, "ArrowDown"}, Control{Keyboard, "Backspace"}
	gA, gB, gStart       = Control{Gamepad, "A"}, Control{Gamepad, "B"}, Control{Gamepad, "Start"}
	gDown, gUnused       = Control{Gamepad, "DPadDown"}, Control{Gamepad, "Y"}
)

// column lays out a vertical menu of controls named after their actions.
func column(t *testing.T, id ID, controls ...ID) *Frame {
	t.Helper()
	root := &Widget{ID: id, Box: Fill(0)}
	for i, c := range controls {
		top := 100 + 50*float64(i)
		root.Children = append(root.Children, &Widget{ID: c, Text: string(c), Action: Action(id + "." + c),
			Box: Box{Anchors: Rect{0.5, 0, 0.5, 0}, Offsets: Rect{-80, top, 80, top + 40}}})
	}
	s, err := Compile(root)
	if err != nil {
		t.Fatal(err)
	}
	f, err := s.Layout(Viewport{Width: 1280, Height: 720, Scale: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

// device is one input path through the same menus. Down also moves the
// player during gameplay.
type device struct {
	name                             string
	pause, back, down, confirm, jump Control
}

var devices = []device{
	{name: "keyboard", pause: kEsc, back: kBack, down: kDown, confirm: kEnter, jump: kSpace},
	{name: "keyboard space", pause: kEsc, back: kEsc, down: kDown, confirm: kSpace, jump: kSpace},
	{name: "gamepad", pause: gStart, back: gB, down: gDown, confirm: gA, jump: gA},
}

// game is a host loop: it routes input, dispatches UI actions and runs
// gameplay only while unpaused. Space, Enter and A jump.
type game struct {
	t       *testing.T
	r       *Router
	keys    Keymap
	down    map[Control]bool // gameplay's own view of held controls
	queued  int              // jump presses received this tick
	jumps   int              // jumps performed
	airTime int              // unpaused ticks with jump held
	seen    []Input          // every input passed to gameplay
	actions []Action
}

func newGame(t *testing.T, opts Options, open, close time.Duration) *game {
	t.Helper()
	g := &game{t: t, r: NewRouter(opts), keys: DefaultKeymap(), down: map[Control]bool{}}
	for _, err := range []error{
		g.r.Define(Layer{Name: "hud", Open: open, Close: close}, column(t, "hud")),
		g.r.Define(Layer{Name: "pause", Modal: true, Default: "resume", Open: open, Close: close},
			column(t, "pause", "resume", "options", "quit")),
		g.r.Define(Layer{Name: "options", Modal: true, Default: "volume", Remember: true, Open: open, Close: close},
			column(t, "options", "volume", "subtitles", "back")),
		g.r.Push("hud"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	return g
}

func (g *game) jumpKey(c Control) bool { return c == kSpace || c == kEnter || c == gA }

// step feeds one tick of input edges, then advances time and gameplay.
func (g *game) step(edges ...Input) {
	g.t.Helper()
	for _, in := range edges {
		res := g.r.Handle(in)
		switch res.Event.Action {
		case "":
		case "pause.resume":
			g.r.Resume()
		case "pause.options":
			if err := g.r.Push("options"); err != nil {
				g.t.Fatal(err)
			}
		case "options.back":
			g.r.Pop()
		}
		if res.Event.Action != "" {
			g.actions = append(g.actions, res.Event.Action)
		}
		if res.Consumed {
			continue
		}
		g.seen = append(g.seen, in)
		c := in.Control
		switch in.Phase {
		case Press:
			if g.down[c] || g.r.Paused() {
				g.t.Fatalf("gameplay got press %+v (held %v, paused %v)", c, g.down[c], g.r.Paused())
			}
			g.down[c] = true
			if g.jumpKey(c) {
				g.queued++
			}
		case Repeat:
			if !g.down[c] || g.r.Paused() {
				g.t.Fatalf("gameplay got repeat %+v without its press or while paused", c)
			}
		case Release:
			if !g.down[c] {
				g.t.Fatalf("gameplay got release %+v without its press", c)
			}
			delete(g.down, c)
		}
	}
	g.r.Advance(tick)
	if !g.r.Paused() {
		g.jumps += g.queued
		for c := range g.down {
			if g.jumpKey(c) && g.r.Held(c) {
				g.airTime++
			}
		}
	}
	g.queued = 0
	for c := range g.down {
		if !g.r.Held(c) {
			g.t.Fatalf("router and gameplay disagree on %+v", c)
		}
	}
}

func (g *game) press(c Control) Input   { return g.keys.Input(c, Press) }
func (g *game) repeat(c Control) Input  { return g.keys.Input(c, Repeat) }
func (g *game) release(c Control) Input { return g.keys.Input(c, Release) }

// settle runs empty ticks until no transition is running.
func (g *game) settle() {
	g.t.Helper()
	for range 100 {
		if !g.r.blocked() {
			return
		}
		g.step()
	}
	g.t.Fatal("transition never ended")
}

func (g *game) expect(top string, focus ID, paused bool, jumps int) {
	g.t.Helper()
	if g.r.Top() != top || g.r.Focused() != focus || g.r.Paused() != paused || g.jumps != jumps {
		g.t.Fatalf("top %q focus %q paused %v jumps %d; want %q %q %v %d",
			g.r.Top(), g.r.Focused(), g.r.Paused(), g.jumps, top, focus, paused, jumps)
	}
}

var motions = []struct {
	name        string
	open, close time.Duration
	opts        Options
}{
	{"instant", 0, 0, Options{Pause: "pause"}},
	{"animated", 100 * time.Millisecond, 150 * time.Millisecond, Options{Pause: "pause", Glide: 50 * time.Millisecond}},
	{"reduced", 100 * time.Millisecond, 150 * time.Millisecond, Options{Pause: "pause", Glide: 50 * time.Millisecond, ReducedMotion: true}},
}

func TestResumeConfirmNeverReachesGameplay(t *testing.T) {
	for _, m := range motions {
		for _, d := range devices {
			t.Run(m.name+"/"+d.name, func(t *testing.T) {
				g := newGame(t, m.opts, m.open, m.close)
				g.step(g.press(d.jump))
				g.step(g.release(d.jump))
				g.expect("hud", "", false, 1)
				air := g.airTime

				g.step(g.press(d.pause))
				g.step(g.release(d.pause))
				g.settle()
				g.expect("pause", "resume", true, 1)

				// Resume with the jump button and keep it held, auto-repeating.
				g.step(g.press(d.confirm))
				if g.r.Paused() && m.close == 0 || m.opts.ReducedMotion && g.r.Paused() {
					t.Fatal("instant resume still paused")
				}
				for range 20 {
					g.step(g.repeat(d.confirm))
				}
				g.expect("hud", "", false, 1)
				g.step(g.release(d.confirm))
				g.expect("hud", "", false, 1)
				if g.airTime != air {
					t.Fatalf("held resume button counted as jump for %d ticks", g.airTime-air)
				}
				if !slices.Equal(g.actions, []Action{"pause.resume"}) {
					t.Fatal(g.actions)
				}

				// The next fresh press jumps on its own tick.
				g.step(g.press(d.jump))
				g.expect("hud", "", false, 2)
				g.step(g.release(d.jump))
				for _, in := range g.seen {
					if in.Control == d.pause || in.Control == d.confirm && d.confirm != d.jump {
						t.Fatalf("gameplay saw %+v", in)
					}
				}
			})
		}
	}
}

func TestHeldControlsAcrossPause(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			g := newGame(t, Options{Pause: "pause"}, 0, 0)
			// Hold jump and move, then pause while both are down.
			g.step(g.press(d.jump), g.press(d.down))
			g.step(g.repeat(d.down))
			g.step(g.press(d.pause))
			g.expect("pause", "resume", true, 1)
			air := g.airTime
			// Repeats and re-presses of game controls neither reach the
			// paused game nor drive the menu.
			g.step(g.repeat(d.down), g.press(d.down), g.repeat(d.jump), g.press(d.jump))
			g.expect("pause", "resume", true, 1)
			// Releasing jump while paused still reaches gameplay.
			before := len(g.seen)
			g.step(g.release(d.jump))
			if len(g.seen) != before+1 || g.r.Held(d.jump) {
				t.Fatal("game control release swallowed")
			}
			// Resume with the pause button still held from opening.
			g.step(g.press(d.confirm))
			g.step(g.release(d.pause), g.release(d.confirm))
			g.expect("hud", "", false, 1)
			if g.airTime != air {
				t.Fatal("jump held across pause")
			}
			// Movement held through the whole pause still belongs to gameplay.
			if !g.r.Held(d.down) {
				t.Fatal("held movement lost")
			}
			before = len(g.seen)
			g.step(g.repeat(d.down), g.release(d.down))
			if len(g.seen) != before+2 || g.r.Held(d.down) {
				t.Fatal("movement edges not passed through after resume")
			}
			for _, in := range g.seen {
				if in.Control == d.pause {
					t.Fatalf("gameplay saw pause edge %+v", in)
				}
			}
		})
	}
}

func TestOnlyTopScreenTakesInputAndFocusReturns(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			g := newGame(t, Options{Pause: "pause"}, 0, 0)
			g.step(g.press(d.pause), g.release(d.pause))
			g.step(g.press(d.down), g.release(d.down))
			g.expect("pause", "options", true, 0)
			g.step(g.press(d.confirm), g.release(d.confirm))
			g.expect("options", "volume", true, 0)
			g.step(g.press(d.down), g.repeat(d.down), g.release(d.down))
			g.expect("options", "back", true, 0)
			for v := range g.r.Layers() {
				if v.Name == "pause" && v.Focus != "options" {
					t.Fatal("input reached the screen below")
				}
			}
			g.step(g.press(d.back), g.release(d.back))
			g.expect("pause", "options", true, 0)
			// Options remembers its last control.
			g.step(g.press(d.confirm), g.release(d.confirm))
			g.expect("options", "back", true, 0)
			g.step(g.press(d.confirm), g.release(d.confirm))
			g.expect("pause", "options", true, 0)
			want := []Action{"pause.options", "pause.options", "options.back"}
			if !slices.Equal(g.actions, want) {
				t.Fatal(g.actions)
			}
			// Pause from an inner screen resumes; back from it returns one level.
			g.step(g.press(d.confirm), g.release(d.confirm))
			g.step(g.press(d.pause), g.release(d.pause))
			if d.pause == kEsc {
				g.expect("pause", "options", true, 0)
				g.step(g.press(d.back), g.release(d.back))
			}
			g.expect("hud", "", false, 0)
			if len(g.seen) != 0 {
				t.Fatalf("gameplay saw %+v", g.seen)
			}
			// Back is a game button outside menus.
			if d.back != kEsc {
				g.step(g.press(d.back), g.release(d.back))
				if len(g.seen) != 2 || g.r.Paused() {
					t.Fatal("back did not reach gameplay")
				}
			}
		})
	}
}

func TestFocusSurvivesRelayoutAndRecompile(t *testing.T) {
	g := newGame(t, Options{Pause: "pause"}, 0, 0)
	r := g.r
	set := func(name string, f *Frame, want ID) {
		t.Helper()
		if err := r.SetFrame(name, f); err != nil {
			t.Fatal(err)
		}
		for v := range r.Layers() {
			if v.Name == name && v.Focus != want {
				t.Fatalf("focus %q, want %q", v.Focus, want)
			}
		}
	}
	g.step(g.press(gStart), g.press(gDown))
	set("pause", column(t, "pause", "resume", "options", "quit"), "options")
	moved := column(t, "pause", "resume", "options", "quit")
	moved.items[2].Bounds.Top += 7
	set("pause", moved, "options")
	set("pause", column(t, "pause", "resume", "graphics", "quit"), "quit")
	set("pause", column(t, "pause", "resume", "graphics"), "graphics")
	set("pause", column(t, "pause", "resume"), "resume")
	set("pause", column(t, "pause"), "")
	set("pause", column(t, "pause", "load", "resume"), "resume")

	// A screen relaid while covered returns to the surviving control.
	set("pause", column(t, "pause", "resume", "options", "quit"), "resume")
	g.step(g.press(kDown), g.press(kEnter))
	if r.Top() != "options" {
		t.Fatal(r.Top())
	}
	set("pause", column(t, "pause", "resume", "quit"), "quit")
	g.step(g.press(gB))
	g.expect("pause", "quit", true, 0)

	// Enter is still held from opening options, so it cannot activate quit.
	g.step(g.press(kEnter))
	g.expect("pause", "quit", true, 0)
	// A remembered control removed while closed falls back to the first.
	set("options", column(t, "options", "subtitles", "back"), "")
	if err := r.Push("options"); err != nil {
		t.Fatal(err)
	}
	g.expect("options", "subtitles", true, 0)
}

func TestTransitionsAreSteppedAndBlockInput(t *testing.T) {
	g := newGame(t, Options{Pause: "pause", Glide: 40 * time.Millisecond}, 100*time.Millisecond, 200*time.Millisecond)
	r := g.r
	view := func(name string) View {
		for v := range r.Layers() {
			if v.Name == name {
				return v
			}
		}
		return View{}
	}
	r.Advance(time.Second)
	if r.Handle(g.press(gStart)) != (Result{Consumed: true}) {
		t.Fatal("pause not consumed")
	}
	if v := view("pause"); v.Open != 0 || v.Closing || !r.Paused() {
		t.Fatalf("%+v", v)
	}
	r.Advance(50 * time.Millisecond)
	if v := view("pause"); v.Open != 0.5 {
		t.Fatal(v.Open)
	}
	// Presses during the transition are swallowed, with their releases.
	for _, in := range []Input{g.press(gA), g.press(gDown), g.press(kEsc), g.press(gUnused)} {
		if res := r.Handle(in); res != (Result{Consumed: true}) {
			t.Fatalf("%+v: %+v", in, res)
		}
	}
	r.Advance(-time.Second)
	r.Advance(50 * time.Millisecond)
	if v := view("pause"); v.Open != 1 || r.Focused() != "resume" {
		t.Fatal(v)
	}
	// A held press from the transition does not activate afterwards.
	if res := r.Handle(g.repeat(gA)); res != (Result{Consumed: true}) || r.Top() != "pause" {
		t.Fatal(res)
	}
	for _, c := range []Control{gA, gDown, kEsc, gUnused} {
		if res := r.Handle(g.release(c)); !res.Consumed {
			t.Fatal(c)
		}
	}
	resume, _ := view("pause").Frame.Lookup("resume")
	options, _ := view("pause").Frame.Lookup("options")
	if view("pause").Highlight != resume.Bounds {
		t.Fatal("highlight not on default")
	}
	r.Handle(g.press(kDown))
	if view("pause").Highlight != resume.Bounds {
		t.Fatal("highlight jumped")
	}
	r.Advance(20 * time.Millisecond)
	if h := view("pause").Highlight; h != lerp(resume.Bounds, options.Bounds, 0.5) || h.Top != 125 {
		t.Fatal(h)
	}
	r.Advance(20 * time.Millisecond)
	if view("pause").Highlight != options.Bounds {
		t.Fatal("highlight did not land")
	}
	if !r.Pop() || !view("pause").Closing || r.Top() != "hud" || !r.Paused() {
		t.Fatal("pop did not start closing")
	}
	r.Advance(100 * time.Millisecond)
	if v := view("pause"); v.Open != 0.5 || !r.Paused() || !r.Handle(g.press(gB)).Consumed {
		t.Fatal(v)
	}
	r.Advance(100 * time.Millisecond)
	if view("pause").Name != "" || r.Paused() {
		t.Fatal("pause still stacked")
	}
	if !r.Handle(g.release(gB)).Consumed || r.Handle(g.press(gB)).Consumed {
		t.Fatal("game input after close")
	}
	// Popping mid-open closes from the current progress.
	r.Push("pause")
	r.Advance(25 * time.Millisecond)
	r.Pop()
	if v := view("pause"); v.Open != 0.25 {
		t.Fatal(v.Open)
	}
	r.Advance(50 * time.Millisecond)
	if view("pause").Name != "" {
		t.Fatal("not removed")
	}
}

func TestTransitionsAreDeterministic(t *testing.T) {
	record := func() [][]View {
		g := newGame(t, Options{Pause: "pause", Glide: 30 * time.Millisecond}, 70*time.Millisecond, 90*time.Millisecond)
		var out [][]View
		script := [][]Input{
			{g.press(kEsc)}, nil, nil, nil, nil, nil, {g.release(kEsc), g.press(kDown)}, {g.release(kDown)},
			{g.press(kEnter)}, nil, nil, nil, nil, {g.press(gDown)}, nil, {g.press(gB)}, nil, nil, nil,
			nil, nil, nil, {g.press(gStart)}, nil, nil, nil, nil, nil, nil, nil,
		}
		for _, edges := range script {
			g.step(edges...)
			out = append(out, slices.Collect(g.r.Layers()))
		}
		return out
	}
	a, b := record(), record()
	if !reflect.DeepEqual(a, b) {
		t.Fatal("same script gave different views")
	}
	if last := a[len(a)-1]; len(last) != 1 || last[0].Name != "hud" {
		t.Fatalf("%+v", last)
	}
}

func TestRouterRejectsAndDefaults(t *testing.T) {
	r := NewRouter(Options{Pause: "missing"})
	f := column(t, "menu", "a")
	for _, err := range []error{
		r.Define(Layer{}, f), r.Define(Layer{Name: "x"}, nil), r.Define(Layer{Name: "x", Open: -1}, f),
		r.Push("x"), r.SetFrame("x", f),
	} {
		if err == nil {
			t.Error("accepted")
		}
	}
	if err := r.Define(Layer{Name: "menu", Modal: true, Default: "missing"}, f); err != nil {
		t.Fatal(err)
	}
	if r.Pop() || r.Top() != "" || r.Focused() != "" {
		t.Fatal("empty router")
	}
	// Pause with an undefined pause layer passes through.
	if r.Handle(Input{gStart, Pause, Press}).Consumed {
		t.Fatal("pause consumed")
	}
	if err := r.Push("menu"); err != nil || r.Focused() != "a" {
		t.Fatal(err, r.Focused())
	}
	for _, err := range []error{r.Push("menu"), r.Define(Layer{Name: "menu"}, f), r.SetFrame("menu", nil)} {
		if err == nil || !strings.Contains(err.Error(), "menu") {
			t.Error(err)
		}
	}
	for _, in := range []Input{{gA, Confirm, Release}, {gA, Confirm, Repeat}, {gA, Confirm, 0}} {
		if !r.Handle(in).Consumed {
			t.Errorf("%+v passed", in)
		}
	}
	if res := r.Handle(Input{gA, Confirm, Press}); res.Event != (Event{"a", "menu.a"}) {
		t.Fatal(res)
	}
	// A non-modal screen over a modal one still keeps input from gameplay.
	r.Define(Layer{Name: "toast"}, column(t, "toast"))
	r.Push("toast")
	if !r.Handle(Input{gB, Cancel, Press}).Consumed || r.Top() != "toast" {
		t.Fatal("paused game got input")
	}
}

func TestDisabledDefaultFocus(t *testing.T) {
	f := column(t, "menu", "resume", "continue", "quit")
	f.items[2].Disabled = true
	r := NewRouter(Options{})
	if err := r.Define(Layer{Name: "menu", Modal: true, Default: "continue"}, f); err != nil {
		t.Fatal(err)
	}
	if err := r.Push("menu"); err != nil {
		t.Fatal(err)
	}
	if r.Focused() != "resume" {
		t.Errorf("focus=%q", r.Focused())
	}
}
