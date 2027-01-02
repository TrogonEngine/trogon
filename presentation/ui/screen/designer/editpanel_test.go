package designer

import (
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/dropdown"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/drawing/textfx"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// Pictures to look at.
func TestShots_EditLook(t *testing.T) {
	if os.Getenv("DESIGNER_SHOTS") == "" {
		t.Skip("draws pictures to look at")
	}
	for _, c := range []struct {
		name  string
		style Style
		width float32
		scale float32
	}{{"dark-230-2x", Style{}, 230, 2}, {"jade-300-2x", jade(), 300, 2}, {"jade-230-1x", jade(), 230, 1}, {"dark-300-1x", Style{}, 300, 1}} {
		e := openMetal(t, `Column { padding: 24; gap: 12; Text { text: "Level 3"; size: 96; Gold { preset: rose; shine: 0.8 }; Shine {} }; Text { text: "Again"; size: 40; Torch {} } }`)
		canSave(e)
		e.Select(at(e, 1))
		s := c.style.withDefaults()
		side := func(w widget.Widget) widget.Widget {
			return primitives.Sized(primitives.Box(primitives.Expanded(w)).Background(s.color("surface")), primitives.Fixed(c.width), primitives.Fill())
		}
		w := &inspect{ed: e, Window: offscreen.NewWindow(primitives.HBox(side(NewPalette(e, c.style)), primitives.Expanded(NewCanvas(e)), side(NewInspector(e, c.style))).CrossAlign(primitives.CrossAxisStretch))}
		w.Resize(int(2*c.width)+420, 760, float64(c.scale))
		w.look()
		w.panel = find[*lookPanel](w.App.Window().Root())
		shot := func(name string) { shoot(t, w.img, c.name+"-"+name) }
		shot("saved")
		w.focus(w.panel.card)
		w.keys(event.KeyEnter)
		shot("menu")
		w.panel.menu.askDelete(w.panel.menu.tiles[w.panel.menu.marked].item)
		w.look()
		shot("refused")
		w.typed("my sunset")
		shot("empty")
		w.keys(event.KeyEscape)
		must(t, e.EditLook("Torch"))
		w.look()
		shot("edit")
		w.focus(find[*effectList](w.App.Window().Root()))
		w.keys(event.KeyDown, event.KeySpace)
		must(t, e.Add(`Gold {}`))
		w.look()
		shot("gold")
		must(t, e.CancelLook())
		e.Select(at(e, 0))
		w.look()
		w.panel.askNew("")
		w.look()
		shot("new")
		w.Close()
	}
	e := openMetal(t, inText("        Torch {}\n"))
	canSave(e)
	e.Select(at(e, 0))
	w := show(t, e)
	must(t, e.EditLook("Torch"))
	for range 4 {
		w.draw(t, "")
	}
	w.draw(t, "edit-all")
}

// called returns the button with a name that shows.
func (w *inspect) called(t *testing.T, name string) *button.Widget {
	t.Helper()
	w.look()
	for _, b := range buttons(w.App.Window().Root()) {
		if b.AccessibilityLabel() == name && inView(w.App.Window().Root(), b) {
			return b
		}
	}
	t.Fatalf("there is no button %s", name)
	return nil
}

// inView reports whether a widget has a place, and nothing around it is hidden.
func inView(root, x widget.Widget) bool {
	if v, ok := root.(interface{ IsVisible() bool }); ok && !v.IsVisible() {
		return false
	}
	if root == x {
		return !x.(interface{ Bounds() geometry.Rect }).Bounds().IsEmpty()
	}
	return slices.ContainsFunc(root.Children(), func(c widget.Widget) bool { return inView(c, x) })
}

func (w *inspect) push(t *testing.T, name string) {
	t.Helper()
	w.click(w.called(t, name).ScreenBounds().Center())
}

func (w *inspect) mouse(kind event.MouseEventType, at geometry.Point) {
	b, held := event.ButtonLeft, event.ButtonStateLeft
	if kind == event.MouseRelease {
		held = 0
	}
	w.App.Window().HandleEvent(event.NewMouseEvent(kind, b, held, at, at, 0))
}

func (w *inspect) with(k event.Key, mods event.Modifiers) {
	w.App.Window().HandleEvent(event.NewKeyEvent(event.KeyPress, k, 0, mods))
	w.look()
}

// order returns the effects of the look that is being changed.
func order(e *Editor) string {
	var all []string //nolint:prealloc // nil without effects
	for _, n := range e.look.ed.file.Root.Kids() {
		all = append(all, n.Type)
	}
	return strings.Join(all, " ")
}

func TestEditPanel(t *testing.T) {
	countPictures(t)
	e := openMetal(t, "Column {\n    Text { text: \"a\"; Torch {} }\n    Text { text: \"b\"; Torch {} }\n}\n")
	files := canSave(e)
	e.Select(at(e, 0))
	w := inspector(t, e, 300)
	w.Resize(300, 1100, 1)
	w.push(t, "Edit the look")
	list := find[*effectList](w.App.Window().Root())
	if e.look == nil || list == nil || !list.IsFocused() || inView(w.App.Window().Root(), w.panel.card) {
		t.Fatal("the list does not open with the focus")
	}
	if got := find[*editPanel](w.App.Window().Root()).used.Get(); !strings.Contains(got, "2 places in a.screen use it, and all of them change.") {
		t.Errorf("it does not say who uses it: %s", got)
	}

	// The keys alone.
	w.keys(event.KeyDown)
	if n := e.look.ed.Selected(); n.Type != "Fill" {
		t.Errorf("Down selects %s", n.Type)
	}
	w.with(event.KeyUp, event.ModAlt)
	if got := order(e); got != "Fill Glow" || list.selected() != 0 {
		t.Errorf("Alt+Up gives %s, %d", got, list.selected())
	}
	w.keys(event.KeySpace)
	if len(effectsOf(t, e, at(e, 1))) != 1 || list.rows[0].hint == "" {
		t.Error("Space does not hide")
	}
	w.with(event.KeyD, event.ModCtrl)
	if got := order(e); got != "Fill Fill Glow" || list.selected() != 1 {
		t.Errorf("Ctrl+D gives %s", got)
	}
	w.keys(event.KeyDelete)
	if got := order(e); got != "Fill Glow" || !list.IsFocused() {
		t.Errorf("Delete gives %s", got)
	}
	w.keys(event.KeyHome, event.KeySpace)

	// The pointer: a drag, and the eye.
	row := func(i int) geometry.Point { return list.rows[i].Bounds().Center() }
	w.look()
	w.mouse(event.MousePress, row(0))
	w.mouse(event.MouseMove, row(1).Add(geometry.Pt(40, 10)))
	w.look()
	if !list.dragged || list.gap != 2 || order(e) != "Fill Glow" {
		t.Errorf("the drag is at %d, %s", list.gap, order(e))
	}
	w.mouse(event.MouseRelease, row(1).Add(geometry.Pt(40, 10)))
	w.look()
	if got := order(e); got != "Glow Fill" || list.selected() != 1 || list.dragged {
		t.Errorf("the drag gives %s", got)
	}
	w.mouse(event.MousePress, row(0))
	w.mouse(event.MouseMove, row(1).Add(geometry.Pt(0, 10)))
	w.keys(event.KeyEscape)
	w.mouse(event.MouseRelease, row(1).Add(geometry.Pt(0, 10)))
	if got := order(e); got != "Glow Fill" || e.look == nil {
		t.Errorf("after Escape it is %s", got)
	}
	eye := row(0)
	eye.X = list.rows[0].Bounds().Max.X - 12
	w.click(eye)
	if !slices.Equal(e.look.ed.hidden, []int{0}) {
		t.Errorf("the eye hides %v", e.look.ed.hidden)
	}
	w.click(eye)
	away := geometry.Pt(150, 1090)
	w.App.Window().HandleEvent(event.NewMouseEvent(event.MouseMove, event.ButtonNone, 0, away, away, 0))
	if list.hover != -1 {
		t.Error("the row stays lit without the pointer")
	}

	// Add from the menu, then change a property.
	w.focus(find[*dropdown.Widget](find[*editPanel](w.App.Window().Root())))
	w.keys(event.KeyEnter)
	w.typed("outli")
	w.keys(event.KeyEnter)
	if got := order(e); got != "Glow Fill Outline" && got != "Glow Outline Fill" || !list.IsFocused() {
		t.Fatalf("after Add it is %s", got)
	}
	p := find[*editPanel](w.App.Window().Root())
	width := func() *textfield.Widget {
		for _, r := range p.rows {
			if r.prop.Name == "width" {
				return find[*textfield.Widget](r.widget)
			}
		}
		return nil
	}
	w.focus(width())
	w.keys(event.KeyEnd, event.KeyBackspace)
	w.typed("9")
	line := func() float32 {
		for _, fx := range effectsOf(t, e, at(e, 1)) {
			if o, ok := fx.(textfx.Outline); ok {
				return o.Width
			}
		}
		return 0
	}
	if line() != 9 || !width().IsFocused() {
		t.Errorf("the width is %v", line())
	}

	// An option.
	w.push(t, "Make width an option of the look")
	w.look()
	w.focus(width())
	w.push(t, "Add option")
	if len(p.optionRow) != 2 || p.optionRow[1].prop.Name != "width" || line() != 9 {
		t.Errorf("there are %d options, the width is %v", len(p.optionRow), line())
	}
	w.push(t, "Make width a plain value")
	if len(p.optionRow) != 1 || line() != 9 || strings.Contains(e.look.ed.Text(), "property width") {
		t.Errorf("the option stays:\n%s", e.look.ed.Text())
	}
	w.push(t, "Remove the option heat")
	if len(p.optionRow) != 0 || strings.Contains(e.look.ed.Text(), "heat: heat") {
		t.Errorf("the option stays:\n%s", e.look.ed.Text())
	}

	before := string(files["Torch.screen"].Data)
	w.push(t, "Done")
	if e.look != nil || string(files["Torch.screen"].Data) == before || !inView(w.App.Window().Root(), w.panel.card) || !w.panel.card.IsFocused() {
		t.Error("Done does not go back")
	}
	w.push(t, "Edit the look")
	must(t, e.Add("Shine {}"))
	w.push(t, "Cancel")
	if e.look != nil || strings.Contains(string(files["Torch.screen"].Data), "Shine") || len(effectsOf(t, e, at(e, 0))) != 3 {
		t.Error("Cancel does not go back")
	}
}

// An effect that is a look has its card, presets and options, which show on the
// canvas of the screen before they are chosen.
func TestEditPanel_LookInside(t *testing.T) {
	countPictures(t)
	e := openMetal(t, inText("        Gold { shine: 1 }\n"))
	files := canSave(e)
	e.Select(at(e, 0))
	w := inspector(t, e, 300)
	w.Resize(300, 1100, 1)
	w.push(t, "Customize")
	if got := find[*textfield.Widget](w.panel.save); got == nil || got.Text() != "MyGold" || !got.IsFocused() || !shows(w, w.panel.save) {
		t.Fatal("it does not ask for a name")
	}
	w.keys(event.KeyEnter)
	if e.look == nil || files["MyGold.screen"] == nil || !strings.Contains(e.Text(), "MyGold {}") {
		t.Fatalf("it does not begin: %s", e.Message())
	}
	p := find[*editPanel](w.App.Window().Root())
	if !shows(w, p.look.card) || len(p.look.swatches) != 3 {
		t.Fatal("the look has no card")
	}
	fill := func() widget.Color {
		w := find[*primitives.TextWidget](e.shownRoot())
		return w.CurrentEffects()[1].(textfx.Fill).Paint.Colors[0]
	}
	was := fill()
	p.look.tryPreset(1)
	if fill() == was || strings.Contains(e.look.ed.Text(), "rose") {
		t.Error("the preset does not show on the canvas, or is in the file")
	}
	p.look.tryPreset(-1)
	if fill() != was {
		t.Error("the preset stays on the canvas")
	}
	w.push(t, "Make edge an option of the look")
	w.push(t, "Add option")
	if got := e.look.ed.Text(); !strings.Contains(got, "property edge: 5") || !strings.Contains(got, "edge: edge") {
		t.Errorf("no option:\n%s", got)
	}
	w.push(t, "Split into effects")
	if got := order(e); got != "Outline Fill Bevel" {
		t.Errorf("it has %s", got)
	}
	if !find[*effectList](w.App.Window().Root()).IsFocused() {
		t.Error("the focus stays on the look that is gone")
	}
	// A menu does not stay when its look goes.
	for _, gone := range []func() error{func() error { e.Redo(); return nil }, e.CancelLook} {
		e.Undo()
		w.look()
		w.focus(p.look.card)
		w.keys(event.KeyEnter)
		if p.look.menu == nil {
			t.Fatal("the menu does not open")
		}
		must(t, gone())
		w.look()
		if p.look.menu != nil || w.App.Window().HasOverlays() {
			t.Error("the menu stays open")
		}
	}
	if files["MyGold.screen"] != nil || e.Text() != inText("        Gold { shine: 1 }\n") {
		t.Error("Cancel leaves something of the new look")
	}
}

func TestLookMenu_Tools(t *testing.T) {
	countPictures(t)
	e := openMetal(t, inText("        Gold {}\n"))
	e.Select(at(e, 0))
	w, m := menuIn(t, e, 420, 800)
	if m.add != nil || len(m.tools) != 0 {
		t.Fatal("it offers what cannot be saved")
	}
	w.with(event.KeyEnter, event.ModCtrl)
	w.with(event.KeyDelete, event.ModCtrl)
	if e.look != nil || w.panel.naming != nil {
		t.Error("the keys do something without a function to write")
	}
	w.keys(event.KeyEscape)
	for _, part := range []*primitives.SizedWidget{w.panel.editPart, w.panel.customPart, w.panel.copyPart, w.panel.savedPart} {
		if shows(w, part) {
			t.Error("a button shows that does nothing")
		}
	}

	files := canSave(e)
	e.Refresh()
	w.look()
	open := func(search string) {
		t.Helper()
		w.focus(w.panel.card)
		w.keys(event.KeyEnter)
		w.typed(search)
		m = w.panel.menu
	}
	tools := func() string {
		all := make([]string, 0, len(m.tools))
		for _, s := range m.tools {
			all = append(all, s.label)
		}
		return strings.Join(all, ", ")
	}
	open("copper")
	if got := tools(); got != "Customize Copper" {
		t.Errorf("a built-in look has %s", got)
	}
	w.click(m.tools[0].Bounds().Center())
	if w.panel.naming == nil || w.panel.menu != nil || find[*textfield.Widget](w.panel.save).Text() != "MyCopper" {
		t.Fatal("it does not ask for a name")
	}
	w.keys(event.KeyEscape)
	if w.panel.naming != nil || !w.panel.card.IsFocused() || files["MyCopper.screen"] != nil {
		t.Error("Escape does not leave the question")
	}

	// A search without a hit is the name of a new look.
	open("night  Sky 2")
	if len(m.tiles) != 0 || m.newLabel() != "New look NightSky2" {
		t.Fatalf("it offers %s", m.newLabel())
	}
	w.keys(event.KeyEnter)
	if w.panel.naming == nil || find[*textfield.Widget](w.panel.save).Text() != "NightSky2" {
		t.Fatal("Enter does not ask for the name")
	}
	w.keys(event.KeyEnter)
	if e.look == nil || e.look.name != "NightSky2" {
		t.Fatalf("it makes nothing: %s", w.panel.why.Get())
	}
	must(t, e.DoneLook())
	w.look()

	// Another saved look goes to the text and opens.
	open("torch")
	if got := tools(); got != "Edit Torch, Duplicate Torch, Delete Torch" {
		t.Errorf("a saved look has %s", got)
	}
	w.with(event.KeyEnter, event.ModCtrl)
	if e.look == nil || e.look.name != "Torch" || e.Look().Type != "Torch" {
		t.Fatal("Ctrl+Enter does not open it")
	}
	must(t, e.CancelLook())
	w.look()
	open("torch")
	w.with(event.KeyD, event.ModCtrl)
	if w.panel.naming == nil || find[*textfield.Widget](w.panel.save).Text() != "Torch2" {
		t.Error("Ctrl+D does not ask for the name of a copy")
	}
	w.keys(event.KeyEscape)

	// Deleting asks, and Keep is the first answer.
	open("night")
	w.click(m.tools[2].Bounds().Center())
	if m.ask >= 0 || !m.bad || !strings.Contains(m.doc.Get(), "a.screen uses NightSky2") {
		t.Errorf("a look in use: %s", m.doc.Get())
	}
	w.keys(event.KeyEscape)
	open("torch")
	for _, keys := range [][]event.Key{{event.KeyEnter}, {event.KeyEscape}, {event.KeyTab, event.KeyTab, event.KeyEnter}} {
		w.with(event.KeyDelete, event.ModCtrl)
		if m.ask < 0 || !strings.Contains(m.doc.Get(), "Delete Torch?") {
			t.Fatal("it does not ask")
		}
		w.keys(keys...)
		if m.ask >= 0 || files["Torch.screen"] == nil || w.panel.menu != m {
			t.Errorf("%v deletes", keys)
		}
	}
	w.with(event.KeyDelete, event.ModCtrl)
	w.click(m.sure[1].Bounds().Center())
	if files["Torch.screen"] != nil || w.panel.menu == nil || slices.Contains(w.panel.menu.names(), "Torch") {
		t.Error("it is not deleted, or the menu is gone")
	}
}

// The whole editor: its undo is for the look, and the rest waits.
func TestEditLook_InTheDesigner(t *testing.T) {
	e := openMetal(t, inText("        Torch {}\n"))
	canSave(e)
	e.Select(at(e, 0))
	w := show(t, e)
	must(t, e.EditLook("Torch"))
	w.Frame()
	palette := texts(NewPalette(e, Style{}))
	if !slices.Contains(palette, "Glow") || slices.Contains(palette, "Column") || slices.Contains(palette, "Torch") {
		t.Errorf("the list has %v", palette)
	}
	must(t, e.Add("Shine {}"))
	w.Window().Context().RequestFocus(w.canvas)
	w.key(event.KeyDelete, 0)
	if e.Text() != inText("        Torch {}\n") || !strings.Contains(e.Message(), "finish the look") {
		t.Errorf("the canvas changes the screen: %s", e.Message())
	}
	w.key(event.KeyZ, event.ModCtrl)
	if got := order(e); got != "Glow Fill" {
		t.Errorf("Ctrl+Z gives %s", got)
	}
	// A change of a form from outside keeps the editing.
	e.options.Files.(*overlay).FS.(fstest.MapFS)["Other.screen"] = &fstest.MapFile{Data: []byte("Effects { Glow {} }")}
	must(t, e.Add("Shine {}"))
	e.Refresh()
	w.Frame()
	if got := order(e); got != "Glow Fill Shine" && got != "Shine Glow Fill" && got != "Glow Shine Fill" {
		t.Errorf("after a reload it has %s", got)
	}
}

// What went well does not look like a mistake.
func TestStatus(t *testing.T) {
	e := openMetal(t, inText("        Torch {}\n"))
	canSave(e)
	w := offscreen.NewWindow(NewStatus(e, Style{}))
	t.Cleanup(w.Close)
	w.Resize(300, 30, 1)
	shown := func() string {
		img, _ := w.Draw()
		return string(img.Pix)
	}
	must(t, e.EditLook("Torch"))
	must(t, e.Add("Shine {}"))
	must(t, e.DoneLook())
	said := e.Message()
	fine := shown()
	e.told = ""
	e.Say(said)
	if said != "Torch is saved." || shown() == fine {
		t.Errorf("%q has the color of a mistake", said)
	}
}
