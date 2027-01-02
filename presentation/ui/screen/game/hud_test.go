package game

import (
	"encoding/json"
	"math"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
)

const hudParts = `SafeArea {
    Hud {
        gap: 12
        Meter { id: health; label: "Health"; value: player.health; anchor: bottomLeft }
        Meter { id: air; label: "Air"; value: 0.4; anchor: bottomLeft }
        Text { id: objective; text: "Find the fuse"; anchor: top }
        Prompt { id: prompt; key: "E"; text: "Open"; anchor: bottom; visible: hud.near }
        Hotbar { id: hand; items: player.items; anchor: bottomRight }
    }
}`

func startHUD(t *testing.T) *world {
	t.Helper()
	w := &world{items: state.NewSignal(screen.Items{})}
	for _, name := range []string{"Key", "Map", "Fuse", "Rope"} {
		w.items.Set(append(w.items.Get(), map[string]any{"name": name, "icon": "", "count": 1, "use": func() {}}))
	}
	w.UI = New(Options{Menu: "pause", Options: screen.Options{
		Files: fstest.MapFS{
			"hud.screen":   {Data: []byte(hudParts)},
			"pause.screen": {Data: []byte(`Column { anchor: center; Button { id: edit; text: "HUD"; action: hud.edit }; Button { id: reset; text: "Reset"; action: hud.reset } }`)},
		},
		Data: screen.Data{Values: map[string]any{"player.health": .7, "player.items": w.items, "hud.near": false}},
	}})
	t.Cleanup(w.CloseAll)
	if err := w.Show("hud"); err != nil {
		t.Fatal(err)
	}
	w.Image()
	return w
}

func (w *world) part(t *testing.T, id string) geometry.Rect {
	t.Helper()
	w.Image()
	for _, l := range w.huds {
		parts := l.screen.View().Parts()
		for i := range parts {
			if parts[i].ID == id {
				return (&part{parts[i], 1}).bounds()
			}
		}
	}
	t.Fatalf("there is no part %s", id)
	return geometry.Rect{}
}

// The player arranges the HUD with a gamepad, from the pause menu.
func TestArrangeWithButtons(t *testing.T) {
	w := startHUD(t)
	w.shot(t, "hud-file")
	w.tap(Menu, Accept)
	if !w.EditingHUD() || w.Top() != "pause" {
		t.Fatalf("editing %v over %q: %v", w.EditingHUD(), w.Top(), w.Err())
	}
	if w.part(t, "prompt").IsEmpty() {
		t.Error("the prompt cannot be arranged while the program hides it")
	}
	w.shot(t, "hud-edit")
	w.tap(Accept, Up, Up, Up) // health: a circle, at the top left
	w.tap(Next, Accept, Accept, Up, Right)
	w.tap(Previous, Previous, Accept, Left) // round to the hotbar
	want := screen.Parts{
		"health": {Anchor: "topLeft", Shape: "circle"},
		"air":    {Anchor: "center", Shape: "arc"},
		"hand":   {Anchor: "bottom", Shape: "circle"},
	}
	got := w.HUD()
	if len(got.Parts) != len(want) {
		t.Errorf("parts %+v", got.Parts)
	}
	for id, p := range want {
		if got.Parts[id] != p {
			t.Errorf("%s is %+v, want %+v", id, got.Parts[id], p)
		}
	}
	w.shot(t, "hud-edited")
	if !w.Button(Back, true) || !w.Button(Back, false) || w.EditingHUD() || w.Top() != "pause" || w.Focused() != "edit" {
		t.Errorf("after Back: editing %v, on %q, %q", w.EditingHUD(), w.Top(), w.Focused())
	}
	if !w.part(t, "prompt").IsEmpty() {
		t.Error("the prompt still shows")
	}
	if p := w.part(t, "health"); p.Min != geometry.Pt(64, 36) {
		t.Errorf("health is at %v", p)
	}

	// A save brings it back in another game.
	save, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	other, h := startHUD(t), HUD{}
	if err := json.Unmarshal(save, &h); err != nil || other.SetHUD(h) != nil {
		t.Fatal(err)
	}
	if a, b := w.part(t, "hand"), other.part(t, "hand"); a != b {
		t.Errorf("the hotbar is at %v after loading, and was at %v", b, a)
	}

	w.tap(Down, Accept)
	if len(w.HUD().Parts) != 0 || w.part(t, "health").Min.Y < 360 {
		t.Error("the reset button does nothing")
	}
	w.tap(Menu)
	if w.EditHUD() {
		w.tap(Menu)
	}
	if w.EditingHUD() || w.Top() != "" {
		t.Error("the menu button does not go back to the game")
	}
}

// The pointer drags a part, and it lands where it was let go at every scale.
func TestArrangeWithPointer(t *testing.T) {
	for _, scale := range []float32{1, 1.5, .75} {
		w := startHUD(t)
		w.Resize(1920, 1080)
		if err := w.SetHUD(HUD{Scale: scale}); err != nil {
			t.Fatal(err)
		}
		w.part(t, "health")
		if !w.EditHUD() {
			t.Fatal("nothing to arrange")
		}
		px := 1.5 * scale
		r := w.part(t, "air")
		from := r.Center().Scale(px)
		w.Pointer(from.X, from.Y)
		w.Click(true)
		w.Pointer(from.X+2, from.Y)
		if len(w.HUD().Parts) != 0 {
			t.Error("a click moves the part")
		}
		w.Pointer(from.X+200, from.Y-300)
		w.Click(false)
		w.Pointer(0, 0)
		got, want := w.part(t, "air"), r.TranslateXY(200/px, -300/px)
		if got.Min.Distance(want.Min) > 1.5 {
			t.Errorf("scale %v: dropped at %v, want %v", scale, got, want)
		}

		// Close to the edge it goes to it, and it cannot be lost outside.
		from = got.Center().Scale(px)
		w.Pointer(from.X, from.Y)
		w.Click(true)
		w.Pointer(99999, -99999)
		w.Click(false)
		if p := w.HUD().Parts["air"]; p.Anchor != "topRight" || p.X != 0 || p.Y != 0 {
			t.Errorf("scale %v: in the corner it is %+v", scale, p)
		}
		if !w.Scroll(0, 1) || !w.Type('x') {
			t.Error("the game gets input")
		}
		w.StopEditHUD()
	}
}

func TestScaleAndOpacity(t *testing.T) {
	w := startHUD(t)
	high := func() (high int, alpha uint8) {
		img, _ := w.Image()
		for y := range img.Rect.Dy() {
			row := false
			for x := 900; x < img.Rect.Dx(); x++ { // the hotbar
				a := img.RGBAAt(x, y).A
				alpha, row = max(alpha, a), row || a > 0
			}
			if row {
				high++
			}
		}
		return high, alpha
	}
	one, full := high()
	if err := w.SetHUD(HUD{Scale: 2, Opacity: .5}); err != nil {
		t.Fatal(err)
	}
	two, half := high()
	if two < one*18/10 || two > one*22/10 || full != 255 || half < 125 || half > 129 {
		t.Errorf("%d rows with alpha %d, then %d with %d", one, full, two, half)
	}
}

func TestBadHUD(t *testing.T) {
	w := startHUD(t)
	nan := float32(math.NaN())
	for want, h := range map[string]HUD{
		"scale":            {Scale: 3},
		"opacity":          {Opacity: -1},
		"not NaN":          {Scale: nan},
		`no anchor "side"`: {Parts: screen.Parts{"a": {Anchor: "side"}}},
		`part "a" of the HUD: it cannot be at NaN`: {Parts: screen.Parts{"a": {X: nan}}},
		`not "maybe"`: {Parts: screen.Parts{"a": {Show: "maybe"}}},
	} {
		if err := w.SetHUD(h); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%+v: %v, want %s", h, err, want)
		}
	}
	if h := w.HUD(); h.Scale != 0 || h.Parts == nil || len(h.Parts) != 0 {
		t.Errorf("a bad one changes it to %+v", h)
	}
	// What HUD returns is a copy.
	_ = w.SetHUD(HUD{Parts: screen.Parts{"air": {Anchor: "top"}}})
	w.HUD().Parts["air"] = screen.Part{}
	if w.HUD().Parts["air"].Anchor != "top" {
		t.Error("the copy changes the HUD")
	}
}

// Hidden parts can be brought back, and without parts there is nothing to do.
func TestHide(t *testing.T) {
	w := startHUD(t)
	if !w.part(t, "health").IsEmpty() {
		w.EditHUD()
		w.tap(Hide)
	}
	if w.part(t, "health").IsEmpty() || w.HUD().Parts["health"].Show != screen.ShowNever {
		t.Error("a hidden part does not show faintly while the player arranges")
	}
	w.StopEditHUD()
	if !w.part(t, "health").IsEmpty() {
		t.Error("a hidden part shows")
	}
	w.EditHUD()
	w.tap(Hide)
	w.StopEditHUD()
	if w.part(t, "health").IsEmpty() {
		t.Error("the part does not come back")
	}
	w.Hide("hud")
	if w.EditHUD() {
		t.Error("it arranges nothing")
	}
}

// A menu in a circle works with a gamepad.
func TestWheel(t *testing.T) {
	w := start(t)
	w.o.Files = Files(fstest.MapFS{"wheel.screen": {Data: []byte(`Stack { Wheel { items: player.items; anchor: center } }`)}})
	if err := w.Open("wheel"); err != nil {
		t.Fatal(err)
	}
	w.shot(t, "wheel")
	w.tap(Accept, Right, Accept)
	if !strings.HasPrefix(w.log, "use Key use Map ") {
		t.Errorf("from the top to the right: %q", w.log)
	}
}

// Every change can be taken back, and a drag or a slider is one change.
func TestUndo(t *testing.T) {
	w := startHUD(t)
	w.EditHUD()
	w.part(t, "health")
	w.tap(Up, Larger, Larger, Larger, Accept)
	at := w.part(t, "air").Center()
	w.Pointer(at.X, at.Y)
	w.Click(true)
	for i := range 20 {
		w.Pointer(at.X+10*float32(i), at.Y-8*float32(i))
	}
	w.Click(false)
	w.Scroll(0, -1)
	last := w.HUD()
	if h := last.Parts["health"]; h != (screen.Part{Anchor: "left", Scale: 1.3, Shape: "circle"}) {
		t.Errorf("health is %+v", h)
	}
	if last.Parts["air"].Scale != 1.1 {
		t.Errorf("the wheel makes air %+v", last.Parts["air"])
	}
	steps := 0
	for w.UndoHUD() {
		steps++
	}
	if steps != 5 || len(w.HUD().Parts) != 0 { // up, larger, shape, drag, wheel
		t.Errorf("%d steps back to %+v", steps, w.HUD())
	}
	for range steps {
		w.tap(Redo)
	}
	if !w.HUD().equal(last) || w.RedoHUD() {
		t.Errorf("again it is %+v, want %+v", w.HUD(), last)
	}
	w.tap(Undo, Accept)
	if w.RedoHUD() {
		t.Error("a new change keeps what was undone")
	}
	w.Button(Larger, true)
	w.StopEditHUD()
	if !w.Button(Larger, false) || w.Button(Larger, true) || w.Button(Larger, false) {
		t.Error("the game has the wrong half of the button")
	}
	if err := w.SetHUD(HUD{}); err != nil || w.UndoHUD() {
		t.Error("a save can be undone")
	}
	for range 3 * maxHistory {
		w.ResetHUD()
		_ = w.LayoutHUD("top")
	}
	if len(w.past) != maxHistory {
		t.Errorf("the history has %d", len(w.past))
	}
}

func TestLayouts(t *testing.T) {
	w := startHUD(t)
	w.o.Layouts = map[string]HUD{"arcade": {Scale: 1.5, Parts: screen.Parts{"hand": {Show: screen.ShowNever}}}, "broken": {Scale: 9}}
	if err := w.SetHUD(HUD{Scale: 1, Parts: screen.Parts{"air": {Color: "#00ff00", Scale: 1.5, Anchor: "right"}}}); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]map[string]string{
		"top":    {"health": "topLeft", "air": "topLeft", "objective": "top", "prompt": "top", "hand": "topRight"},
		"bottom": {"health": "bottomLeft", "objective": "bottom", "hand": "bottomRight"},
		"left":   {"health": "bottomLeft", "objective": "topLeft", "prompt": "bottomLeft", "hand": "bottomLeft"},
		"right":  {"health": "bottomRight", "objective": "topRight", "hand": "bottomRight"},
		"circle": {"health": "bottomLeft", "objective": "top", "hand": "bottomRight"},
	} {
		if err := w.LayoutHUD(name); err != nil {
			t.Fatal(err)
		}
		h := w.HUD()
		for id, anchor := range want {
			if h.Parts[id].Anchor != anchor {
				t.Errorf("%s: %s is at %s, want %s", name, id, h.Parts[id].Anchor, anchor)
			}
		}
		round := name == "circle"
		if a := h.Parts["air"]; a.Color != "#00ff00" || a.Scale != 1.5 || (a.Shape == "circle") != round || (h.Parts["hand"].Shape == "circle") != round {
			t.Errorf("%s: air is %+v", name, a)
		}
		// Nothing that stands at an edge covers something else there.
		w.Image()
		parts := w.all()
		for i, p := range parts {
			for _, x := range parts[:i] {
				if h.Parts[p.ID].Anchor == h.Parts[x.ID].Anchor && w.covers(p, x) {
					t.Errorf("%s: %s covers %s", name, p.ID, x.ID)
				}
			}
		}
		w.shot(t, "hud-layout-"+name)
	}
	if err := w.LayoutHUD("arcade"); err != nil || w.HUD().Scale != 1.5 || len(w.HUD().Parts) != 1 {
		t.Errorf("a layout of the game: %v, %+v", err, w.HUD())
	}
	if w.LayoutHUD("broken") == nil || w.LayoutHUD("sideways") == nil || w.HUD().Scale != 1.5 {
		t.Error("a wrong layout works")
	}
}

// The size, the opacity and the color of one part leave the others alone.
func TestOnePart(t *testing.T) {
	w := startHUD(t)
	health, air := w.part(t, "health"), w.part(t, "air")
	if err := w.SetHUD(HUD{Parts: screen.Parts{"health": {Scale: 2, Opacity: .5, Color: "#00ff00"}}}); err != nil {
		t.Fatal(err)
	}
	big, moved := w.part(t, "health"), w.part(t, "air")
	if big.Width() != 2*health.Width() || big.Height() != 2*health.Height() || big.Max.Y != health.Max.Y {
		t.Errorf("health is at %v, and was at %v", big, health)
	}
	if moved.Size() != air.Size() || moved.Max.Y != big.Min.Y-12 {
		t.Errorf("air is at %v, above %v", moved, big)
	}
	w.shot(t, "hud-one-part")
	img, _ := w.Image()
	if c := img.RGBAAt(int(big.Min.X)+40, int(big.Center().Y)); c.G < 120 || c.G > 130 || c.A < 120 || c.A > 130 || c.R > 4 {
		t.Errorf("health is %v", c)
	}
	if c := img.RGBAAt(int(moved.Min.X)+40, int(moved.Center().Y)); c.A != 255 {
		t.Errorf("air is %v", c)
	}
}

// The player can give a gauge a color, and something without one stays.
func TestRecolor(t *testing.T) {
	w := startHUD(t)
	w.o.Colors = []string{"#ff0000", "#00ff00"}
	w.EditHUD()
	w.edit.id = "health"
	for _, want := range []string{"#ff0000", "#00ff00", "", "#ff0000"} {
		w.tap(Recolor)
		if c := w.HUD().Parts["health"].Color; c != want {
			t.Errorf("the color is %q, want %q", c, want)
		}
	}
	w.edit.id = "objective"
	w.tap(Recolor)
	if c := w.HUD().Parts["objective"].Color; c != "" {
		t.Errorf("a text has the color %q", c)
	}
	for _, c := range standOut {
		if err := (screen.Part{Color: c}).Validate(); err != nil {
			t.Error(err)
		}
	}
}

// A part without an anchor, and an offset, go through every layout.
func TestLayoutOffsets(t *testing.T) {
	w := startHUD(t)
	w.o.Files = Files(fstest.MapFS{"plain.screen": {Data: []byte(`Hud { Gauge { id: a; value: 0.5 }; Gauge { id: b; value: 0.5; anchor: bottom; y: 40; x: 5 }; Crosshair { id: aim; anchor: center } }`)}})
	w.Hide("hud")
	if err := w.Show("plain"); err != nil {
		t.Fatal(err)
	}
	for _, name := range w.Layouts() {
		if err := w.LayoutHUD(name); err != nil {
			t.Fatal(err)
		}
		if p := w.HUD().Parts["aim"]; p.Anchor != "center" {
			t.Errorf("%s: the crosshair is at %q", name, p.Anchor)
		}
	}
	_ = w.LayoutHUD("top")
	if p := w.HUD().Parts["b"]; p != (screen.Part{Anchor: "top", X: 5, Y: 40}) {
		t.Errorf("the one with an offset is %+v", p)
	}
	if r := w.part(t, "b"); r.Min.Y != 40 {
		t.Errorf("it is at %v", r)
	}
}

// The menu that comes with the package.
func TestHudMenu(t *testing.T) {
	w := startHUD(t)
	w.o.Files = Files(fstest.MapFS{"hudmenu.screen": {Data: []byte(`Stack { HudMenu { id: hud } }`)}})
	if err := w.Open("hudmenu"); err != nil {
		t.Fatal(err)
	}
	w.shot(t, "hud-menu")
	press := func(id string, b Button) {
		t.Helper()
		if !w.Focus("hud." + id) {
			t.Fatalf("there is no %s", id)
		}
		w.tap(b)
	}
	press("size", Right)
	press("size", Right)
	if s := w.HUD().Scale; s < 1.19 || s > 1.21 {
		t.Errorf("the size is %v", s)
	}
	press("top", Accept)
	if w.HUD().Parts["health"].Anchor != "topLeft" {
		t.Errorf("after Top: %+v", w.HUD().Parts)
	}
	press("undo", Accept)
	press("undo", Accept)
	if w.HUD().Scale > 1 || w.hudScale.Get() != 1 {
		t.Errorf("after two undos the size is %v, and the slider at %v", w.HUD().Scale, w.hudScale.Get())
	}
	w.hudOpacity.Set(math.NaN())
	if w.HUD().Validate() != nil {
		t.Error("the HUD takes a wrong number")
	}
	press("arrange", Accept)
	if !w.EditingHUD() {
		t.Error("the menu does not let the player arrange")
	}
	w.tap(Back)
	press("done", Accept)
	if w.Top() != "" {
		t.Errorf("on %q after Back", w.Top())
	}
}
