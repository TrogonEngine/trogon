package designer

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/a11y"
	"github.com/trogonengine/trogon/presentation/ui/core/popover"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/render"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// menuIn opens the picker in a window of a size.
func menuIn(t *testing.T, e *Editor, width, height int) (*inspect, *lookMenu) {
	t.Helper()
	w := inspector(t, e, width)
	w.Resize(width, height, 1)
	w.look()
	w.focus(w.panel.card)
	w.keys(event.KeyEnter)
	if w.panel.menu == nil {
		t.Fatal("the menu does not open")
	}
	return w, w.panel.menu
}

func (w *inspect) click(at geometry.Point) {
	for _, kind := range []event.MouseEventType{event.MouseMove, event.MousePress, event.MouseRelease} {
		button, state := event.ButtonLeft, event.ButtonStateLeft
		if kind == event.MouseMove {
			button, state = event.ButtonNone, 0
		}
		w.App.Window().HandleEvent(event.NewMouseEvent(kind, button, state, at, at, 0))
	}
	w.look()
}

func (m *lookMenu) names() (all []string) {
	for _, t := range m.tiles {
		all = append(all, t.label)
	}
	return all
}

func (m *lookMenu) chip(t *testing.T, name string) *spot {
	t.Helper()
	i := slices.IndexFunc(m.groups, func(g *spot) bool { return g.label == name })
	if i < 0 {
		t.Fatalf("there is no group %s", name)
	}
	return m.groups[i]
}

func TestLookMenu_Groups(t *testing.T) {
	countPictures(t)
	e := openMetal(t, inText("        Gold {}\n"))
	e.Select(at(e, 0))
	w, m := menuIn(t, e, 420, 700)
	if all := m.names(); all[0] != "None" || len(all) != len(w.panel.items) {
		t.Errorf("it begins with %v", all)
	}
	if m.marked < 0 || m.tiles[m.marked].label != "Gold" || !m.tiles[m.marked].AccessibilityState().Selected {
		t.Error("the look of the text is not the marked one")
	}
	metal := m.chip(t, "Metal")
	w.click(metal.Bounds().Center())
	if len(m.tiles) < 2 || slices.ContainsFunc(m.tiles, func(x *spot) bool { return w.panel.items[x.item].Group != "Metal" }) {
		t.Errorf("Metal shows %v", m.names())
	}
	if metal.AccessibilityState().Checked != a11y.CheckedTrue || m.groups[0].AccessibilityState().Checked != a11y.CheckedFalse {
		t.Error("the chips do not say which is chosen")
	}
	w.typed("torch") // the search is for the group only
	if len(m.tiles) != 0 {
		t.Errorf("found %v", m.names())
	}
	if !w.App.Window().HasOverlays() {
		t.Fatal("the menu is gone")
	}
	w.click(m.clear.Bounds().Center())
	if m.query.Get() != "" || m.group != 0 || len(m.tiles) != len(w.panel.items) || !m.field.IsFocused() {
		t.Error("the button does not clear the search")
	}

	// The keys alone.
	w.keys(event.KeyTab, event.KeyEnd)
	if last := len(m.groups) - 1; !m.inGroups || m.group != last || !m.groups[last].AccessibilityState().Focused {
		t.Errorf("the group is %d", m.group)
	}
	w.keys(event.KeyHome, event.KeyRight)
	if got := strings.Join(m.names(), " "); m.groups[1].label != formGroup || got != "Torch" {
		t.Errorf("%s shows %s", m.groups[1].label, got)
	}
	w.keys(event.KeyDown, event.KeyEnter)
	if got := e.Look().Type; got != "Torch" || w.App.Window().HasOverlays() || !w.panel.card.IsFocused() {
		t.Errorf("the look is %s", got)
	}
	w.keys(event.KeyEnter)
	w.typed("zzz")
	w.keys(event.KeyEnter)
	if m = w.panel.menu; m == nil || m.query.Get() != "" || len(m.tiles) == 0 {
		t.Error("Enter does not clear a search without a hit")
	}
}

// The menu is as high as its tiles need, and stays in the window.
func TestLookMenu_Place(t *testing.T) {
	countPictures(t)
	for _, size := range []geometry.Size{geometry.Sz(230, 700), geometry.Sz(420, 700), geometry.Sz(420, 300), geometry.Sz(900, 1200)} {
		e := openMetal(t, inText("        Gold {}\n"))
		e.Select(at(e, 0))
		w, m := menuIn(t, e, int(size.Width), int(size.Height))
		window := geometry.FromPointSize(geometry.Point{}, size)
		all := m.Bounds()
		w.typed("copper")
		one := m.Bounds()
		w.typed("zzz")
		none := m.Bounds()
		for name, b := range map[string]geometry.Rect{"all": all, "one": one, "none": none} {
			if b.Intersection(window) != b {
				t.Errorf("%v: the menu for %s is at %v", size, name, b)
			}
		}
		if size.Height > 400 && (one.Height() > all.Height()/2+40 || one.Min.Y != all.Min.Y) {
			t.Errorf("%v: with one look it is at %v, with all at %v", size, one, all)
		}
		w.keys(event.KeyBackspace, event.KeyBackspace, event.KeyBackspace)
		if m.Bounds() != one {
			t.Errorf("%v: it does not come back", size)
		}
		if r := m.tiles[0].Bounds(); r.Min.Y < m.view().Min.Y || r.Max.X > one.Max.X {
			t.Errorf("%v: the tile is at %v in %v", size, r, one)
		}
	}
}

// A file that changes on the disk may take looks away from under the menu.
func TestLookMenu_Reload(t *testing.T) {
	countPictures(t)
	for _, text := range []string{inText("        Torch {}\n"), "Column {}\n", "Column {"} {
		e := openMetal(t, inText("        Gold {}\n"))
		e.Select(at(e, 0))
		w, _ := menuIn(t, e, 420, 700)
		delete(e.options.Files.(fstest.MapFS), "Torch.screen")
		e.SetText(text)
		w.look()
		if w.panel.menu != nil || w.App.Window().HasOverlays() || e.trial != nil {
			t.Errorf("with %q the menu stays", text)
		}
		w.keys(event.KeyEnter, event.KeyEnd, event.KeyEscape)
	}
}

// The arrows go over the rows, and what they mark is in view.
func TestLookMenu_Keys(t *testing.T) {
	countPictures(t)
	e := openMetal(t, inText("        Gold {}\n"))
	e.Select(at(e, 0))
	w, m := menuIn(t, e, 420, 700)
	w.keys(event.KeyHome)
	seen := map[int]bool{m.marked: true}
	for range len(m.tiles) {
		before := m.marked
		w.press(event.KeyDown)
		if m.marked < before || m.marked < len(m.tiles)-2 && m.marked == before {
			t.Fatalf("Down goes from %d to %d", before, m.marked)
		}
		r, view := m.tiles[m.marked].Bounds(), m.view()
		if r.Min.Y < view.Min.Y || r.Max.Y > view.Max.Y {
			t.Fatalf("%s is out of view", m.tiles[m.marked].label)
		}
		seen[m.marked] = true
	}
	if len(seen) < len(m.tiles)/2-3 {
		t.Errorf("Down marks only %d", len(seen))
	}
	w.keys(event.KeyEnd, event.KeyRight)
	if m.marked != len(m.tiles)-1 || m.AccessibilityValue() != m.tiles[m.marked].label {
		t.Error("End does not mark the last one")
	}
	for range len(m.tiles) {
		w.press(event.KeyUp)
	}
	if m.marked > 1 {
		t.Errorf("Up ends at %d", m.marked)
	}
	w.App.Window().HandleEvent(event.NewWheelEvent(geometry.Pt(0, -3), m.view().Center(), m.view().Center(), 0))
	if m.scroll == 0 {
		t.Error("the wheel does not scroll")
	}
}

func TestLook_Recent(t *testing.T) {
	countPictures(t)
	e := openMetal(t, inText(""))
	e.Select(at(e, 0))
	w := inspector(t, e, 300)
	pick := func(name string) {
		w.focus(w.panel.card)
		w.keys(event.KeyEnter)
		w.typed(name)
		w.keys(event.KeyEnter)
	}
	for _, name := range []string{"Gold", "Torch", "Copper", "Gold", "none", "Arcade"} {
		pick(name)
	}
	if got := strings.Join(w.panel.recent, " "); got != "Arcade Gold Copper" {
		t.Errorf("used last: %s", got)
	}
	w.keys(event.KeyEnter)
	m := w.panel.menu
	if got := strings.Join(m.names()[:4], " "); got != "None Arcade Gold Copper" || m.heads[0].text != recentLooks {
		t.Errorf("the menu begins with %s", got)
	}
}

// The arrows of the card go through the looks, and back in one step.
func TestLook_Steps(t *testing.T) {
	countPictures(t)
	text := inText("        Glow {}\n        Copper { scale: 2 }\n")
	e := openMetal(t, text)
	e.Select(at(e, 0))
	w := inspector(t, e, 230)
	w.focus(w.panel.card)
	i := w.panel.picked.Get()
	w.keys(event.KeyRight, event.KeyRight, event.KeyLeft)
	if want := w.panel.items[i+1].Name; e.Look().Type != want || w.panel.card.AccessibilityValue() != want {
		t.Errorf("the look is %v, want %s", e.Look(), want)
	}
	e.Undo()
	if e.Text() != text || e.CanUndo() {
		t.Errorf("undo gives\n%s", e.Text())
	}
	// None is one of them, from the last to the first.
	w.look()
	for range i {
		w.keys(event.KeyLeft)
	}
	if e.Look() != nil || w.panel.card.AccessibilityValue() != "None" {
		t.Errorf("the look is %v", e.Look())
	}
	w.keys(event.KeyLeft)
	if want := w.panel.items[len(w.panel.items)-1].Name; e.Look().Type != want {
		t.Errorf("the look is %v, want %s", e.Look(), want)
	}
	if !strings.Contains(e.Text(), "Glow {}") {
		t.Error("another effect is gone")
	}
	// The buttons do the same, and do not open the menu.
	b := w.panel.card.ScreenBounds()
	w.click(geometry.Pt(b.Max.X-10, b.Max.Y-10))
	if e.Look() != nil || w.panel.menu != nil {
		t.Errorf("after the button the look is %v", e.Look())
	}
	w.click(b.Center())
	if w.panel.menu == nil {
		t.Error("a click does not open the menu")
	}
}

func TestBackdrop(t *testing.T) {
	white, black := widget.ColorWhite, widget.ColorBlack
	fill := func(c widget.Color) textfx.Effect { return textfx.Fill{Paint: textfx.Solid(c)} }
	for _, c := range []struct {
		name    string
		effects []textfx.Effect
		text    widget.Color
		want    backdrop
	}{
		{"plain", nil, white, onDark},
		{"dark text", nil, black, onLight},
		{"light", []textfx.Effect{textfx.Glow{Size: 4}, fill(black)}, white, onDark},
		{"engraved", []textfx.Effect{fill(black.WithAlpha(.4))}, white, onLight},
		{"glass", []textfx.Effect{fill(white.WithAlpha(.1)), textfx.Bevel{Depth: 3}}, white, onScene},
		{"lifted", []textfx.Effect{textfx.Shadow{Y: 3}}, white, onScene},
		{"metal", []textfx.Effect{textfx.Shadow{Y: 3}, fill(widget.Hex(0xFFC93C))}, white, onDark},
	} {
		if got := backdropOf(c.effects, c.text); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
	img := scene(geometry.Sz(100, 50))
	if img != scene(geometry.Sz(100, 50)) || img.RGBAAt(0, 0).A != 0 || img.RGBAAt(100, 50).A != 255 {
		t.Error("the picture is not kept, or has no round corners")
	}
}

// Names are not cut, the columns of all headings are in line, and a tooltip says
// what each is.
func TestPalette_Fits(t *testing.T) {
	e := openMetal(t, inText(""))
	e.Select(at(e, 0))
	for _, width := range []int{180, 230, 300, 500} {
		w := offscreen.NewWindow(NewPalette(e, Style{}))
		w.Resize(width, 600, 1)
		w.Draw()
		ctx := w.App.Window().Context()
		columns := map[float32]bool{}
		for _, b := range buttons(w.App.Window().Root()) {
			name := b.AccessibilityLabel()
			columns[b.ScreenOrigin().X] = true
			if need := itemText + render.TextWidth(ctx, name, rowFont, false); b.Bounds().Width() < need {
				t.Errorf("at %d points %s has %v, needs %v", width, name, b.Bounds().Width(), need)
			}
		}
		if want := map[int]int{180: 1, 230: 2, 300: 2, 500: 3}[width]; len(columns) != want {
			t.Errorf("at %d points there are columns at %v", width, columns)
		}
		w.Close()
	}
	for _, it := range e.Items() {
		if !it.Form && !it.Look && it.Doc == "" {
			t.Errorf("%s has no tooltip", it.Name)
		}
	}
	if tip := find[*popover.Tooltip](NewPalette(e, Style{})); tip == nil {
		t.Error("there are no tooltips")
	}
}

// A widget that cannot have a look has no room for one.
func TestInspector_WithoutLook(t *testing.T) {
	countPictures(t)
	e := openMetal(t, "Column {\n    Stack {}\n    Text { text: \"a\" }\n}\n")
	w := inspector(t, e, 230)
	title := func() (y float32) { // where the section Properties begins
		var walk func(x widget.Widget)
		walk = func(x widget.Widget) {
			if text, ok := x.(*primitives.TextWidget); ok && text.Content() == "Properties" {
				y = text.ScreenOrigin().Y
			}
			for _, c := range x.Children() {
				walk(c)
			}
		}
		walk(w.App.Window().Root())
		return y
	}
	e.Select(at(e, 0))
	w.look()
	if y := title(); y == 0 || y > 80 {
		t.Errorf("the properties of a Stack begin at %v", y)
	}
	e.Select(at(e, 1))
	w.look()
	if y := title(); y < 150 {
		t.Errorf("the properties of a Text begin at %v", y)
	}
	e.Select(at(e, 0))
	w.look()
	if y := title(); y > 80 {
		t.Errorf("after a Text, those of a Stack begin at %v", y)
	}
}

func TestPreset_A11y(t *testing.T) {
	countPictures(t)
	e := openMetal(t, inText("        Gold { preset: rose }\n"))
	e.Select(at(e, 0))
	w := inspector(t, e, 230)
	for i, name := range []string{"classic", "rose", "old"} {
		s := w.panel.swatches[i]
		want := a11y.CheckedFalse
		if name == "rose" {
			want = a11y.CheckedTrue
		}
		if s.AccessibilityLabel() != name || s.AccessibilityHint() == "" || s.AccessibilityState().Checked != want {
			t.Errorf("%d: %s, %q, %v", i, s.AccessibilityLabel(), s.AccessibilityHint(), s.AccessibilityState().Checked)
		}
	}
	if got := w.panel.card.AccessibilityValue(); got != "Gold, rose" {
		t.Errorf("the card says %s", got)
	}
}

// Every motion and every entrance has an icon in its menu.
func TestChoiceIcons(t *testing.T) {
	lib := screen.NewLibrary()
	for _, c := range [][2]string{{"Move", "motion"}, {"Reveal", "entrance"}} {
		typ := lib.Type(c[0])
		n := 0
		for _, p := range typ.Props {
			if p.Name != c[1] {
				continue
			}
			for _, choice := range p.Choices {
				n++
				if named(c[1]+"-"+choice) == nil {
					t.Errorf("%s %s has no icon", c[1], choice)
				}
			}
		}
		if n == 0 {
			t.Errorf("%s has no %s", c[0], c[1])
		}
	}
}
