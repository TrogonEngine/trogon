package app

import (
	"slices"
	"testing"

	"github.com/gogpu/gpucontext"
	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/checkbox"
	"github.com/trogonengine/trogon/presentation/ui/core/chip"
	"github.com/trogonengine/trogon/presentation/ui/core/collapsible"
	"github.com/trogonengine/trogon/presentation/ui/core/dialog"
	"github.com/trogonengine/trogon/presentation/ui/core/dropdown"
	"github.com/trogonengine/trogon/presentation/ui/core/gridview"
	"github.com/trogonengine/trogon/presentation/ui/core/listview"
	"github.com/trogonengine/trogon/presentation/ui/core/popover"
	"github.com/trogonengine/trogon/presentation/ui/core/tabview"
	"github.com/trogonengine/trogon/presentation/ui/core/textfield"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/internal/focus"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// keyWidget records the key events it gets, and consumes none.
type keyWidget struct {
	passWidget
	got []event.KeyEvent
}

func (w *keyWidget) Event(_ widget.Context, e event.Event) bool {
	if k, ok := e.(*event.KeyEvent); ok {
		w.got = append(w.got, *k)
	}
	return false
}

// kinds returns what happened to the keys, and forgets it.
func (w *keyWidget) kinds() []event.KeyEventType {
	kinds := make([]event.KeyEventType, 0, len(w.got))
	for _, k := range w.got {
		kinds = append(kinds, k.KeyType)
	}
	w.got = nil
	return kinds
}

func (m *mockEventSource) press(k gpucontext.Key, mods gpucontext.Modifiers) {
	m.onKeyPress(gpucontext.KeyEvent{Key: k, Mods: mods, Pressed: true})
}

func (m *mockEventSource) release(k gpucontext.Key) {
	m.onKeyRelease(gpucontext.KeyEvent{Key: k})
}

// hold presses a key, keeps it down for three repeats and releases it.
func (m *mockEventSource) hold(k gpucontext.Key) {
	for range 4 {
		m.press(k, 0)
	}
	m.release(k)
}

func TestEventBridge_KeyRepeat(t *testing.T) {
	const press, repeat, release = event.KeyPress, event.KeyRepeat, event.KeyRelease
	for _, tc := range []struct {
		name string
		do   func(es *mockEventSource)
		want []event.KeyEventType
	}{
		{"held", func(es *mockEventSource) { es.hold(gpucontext.KeyS) }, []event.KeyEventType{press, repeat, repeat, repeat, release}},
		{"twice", func(es *mockEventSource) {
			es.press(gpucontext.KeyS, 0)
			es.release(gpucontext.KeyS)
			es.press(gpucontext.KeyS, 0)
		}, []event.KeyEventType{press, release, press}},
		{"a modifier joins", func(es *mockEventSource) {
			es.press(gpucontext.KeyS, 0)
			es.press(gpucontext.KeyLeftControl, 0)
			es.press(gpucontext.KeyS, gpucontext.ModControl)
		}, []event.KeyEventType{press, press, repeat}},
		{"another key takes over", func(es *mockEventSource) {
			es.press(gpucontext.KeyA, 0)
			es.press(gpucontext.KeyB, 0)
			es.release(gpucontext.KeyA)
			es.press(gpucontext.KeyB, 0)
		}, []event.KeyEventType{press, press, release, repeat}},
		{"a lost release", func(es *mockEventSource) {
			es.press(gpucontext.KeyA, 0)
			es.press(gpucontext.KeyB, 0)
			es.press(gpucontext.KeyA, 0)
		}, []event.KeyEventType{press, press, press}},
		{"the window loses the focus", func(es *mockEventSource) {
			es.press(gpucontext.KeyS, 0)
			es.onFocus(false)
			es.onFocus(true)
			es.press(gpucontext.KeyS, 0)
		}, []event.KeyEventType{press, press}},
		{"unknown keys", func(es *mockEventSource) {
			es.press(gpucontext.KeyUnknown, 0)
			es.press(gpucontext.KeyUnknown, 0)
		}, []event.KeyEventType{press, press}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := &mockEventSource{}
			a := New(WithEventSource(es))
			root := &keyWidget{passWidget: *newPassWidget()}
			a.SetRoot(root)
			tc.do(es)
			if got := root.kinds(); !slices.Equal(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// A shortcut runs once for each time its keys are pressed, and its repeats go
// nowhere else.
func TestKeyRepeat_Shortcut(t *testing.T) {
	es := &mockEventSource{}
	a := New(WithEventSource(es))
	root := &keyWidget{passWidget: *newPassWidget()}
	a.SetRoot(root)
	saved := 0
	a.Window().FocusManager().RegisterShortcut(focus.Shortcut{Key: event.KeyS, Ctrl: true}, func() { saved++ })
	es.press(gpucontext.KeyLeftControl, 0)
	root.kinds()
	for want := 1; want <= 2; want++ {
		for range 5 {
			es.press(gpucontext.KeyS, gpucontext.ModControl)
		}
		if saved != want {
			t.Errorf("saved %d times, want %d", saved, want)
		}
		if got := root.kinds(); len(got) != 0 {
			t.Errorf("the widgets got %v of the shortcut", got)
		}
		es.release(gpucontext.KeyS)
		root.kinds()
	}
}

// What Enter or Space starts happens once, however long the key is held.
func TestKeyRepeat_ActivatesOnce(t *testing.T) {
	count := 0
	hit := func() { count++ }
	text := func(s string) widget.Widget { return primitives.Text(s) }
	for name, w := range map[string]widget.Widget{
		"button":      button.New(button.OnClick(hit)),
		"checkbox":    checkbox.New(checkbox.OnToggle(func(bool) { hit() })),
		"chip":        chip.New(chip.OnClick(hit)),
		"collapsible": collapsible.New(collapsible.OnToggle(func(bool) { hit() })),
		"list": listview.New(listview.ItemCount(3), listview.SelectedIndex(1), listview.OnItemClick(func(int) { hit() }),
			listview.BuildItem(func(listview.ItemContext) widget.Widget { return text("item") })),
		"grid": gridview.New(gridview.ItemCount(3), gridview.ItemSize(20, 20), gridview.SelectedIndex(1),
			gridview.SelectionModeOpt(gridview.SelectionSingle), gridview.OnCellClick(func(int) { hit() })),
	} {
		t.Run(name, func(t *testing.T) {
			es, _ := focused(t, w)
			count = 0
			es.hold(gpucontext.KeySpace)
			if count != 1 {
				t.Errorf("it happened %d times", count)
			}
		})
	}
	t.Run("popover", func(t *testing.T) {
		p := popover.NewPopover(popover.TriggerWidget(text("open")), popover.Content(text("content")))
		es, _ := focused(t, p)
		es.hold(gpucontext.KeyEnter)
		if !p.IsOpen() {
			t.Error("the repeats have closed it again")
		}
	})
	t.Run("dropdown", func(t *testing.T) {
		chosen := 0
		d := dropdown.New(dropdown.Items("a", "b"), dropdown.Selected(0), dropdown.OnChange(func(int, string) { chosen++ }))
		es, _ := focused(t, d)
		es.hold(gpucontext.KeyEnter)
		if !d.IsOpen() || chosen != 0 {
			t.Errorf("open: %v, chosen %d times; want an open menu", d.IsOpen(), chosen)
		}
	})
}

// The key that has opened a dialog does not answer it.
func TestKeyRepeat_DialogStays(t *testing.T) {
	answered := 0
	d := dialog.New(dialog.Title("Delete?"), dialog.Actions(dialog.Action{Label: "Yes", OnClick: func() { answered++ }}))
	open := button.New(button.OnClick(func() { t.Error("the button was not meant to act") }))
	es, a := focused(t, open)
	es.press(gpucontext.KeyTab, 0) // a shortcut of the program, say, opens it
	d.Show(a.Window().Context())
	for _, k := range []gpucontext.Key{gpucontext.KeyTab, gpucontext.KeyEnter} {
		es.press(k, 0)
		es.release(k)
	}
	if answered != 1 {
		t.Fatalf("Enter answered %d times", answered)
	}

	es.press(gpucontext.KeyEnter, 0)
	d.Show(a.Window().Context())
	es.press(gpucontext.KeyEnter, 0)
	if answered != 1 || !d.IsOpen() {
		t.Errorf("a held Enter has answered the dialog: %d answers, open: %v", answered, d.IsOpen())
	}
}

// Moving and deleting go on while the key is held.
func TestKeyRepeat_GoesOn(t *testing.T) {
	tabs := tabview.New([]tabview.Tab{{Label: "1"}, {Label: "2"}, {Label: "3"}, {Label: "4"}, {Label: "5"}})
	es, _ := focused(t, tabs)
	es.hold(gpucontext.KeyRight)
	if got := tabs.SelectedIndex(); got != 4 {
		t.Errorf("tab %d is selected, want 4", got)
	}

	field := textfield.New(textfield.InitialValue("abcdef"))
	es, _ = focused(t, field)
	es.press(gpucontext.KeyEnd, 0)
	es.release(gpucontext.KeyEnd)
	es.hold(gpucontext.KeyBackspace)
	if got := field.Text(); got != "ab" {
		t.Errorf("the text is %q, want \"ab\"", got)
	}
	for range 3 { // a held letter: the text comes on its own
		es.press(gpucontext.KeyX, 0)
		es.onTextInput("x")
	}
	if got := field.Text(); got != "abxxx" {
		t.Errorf("the text is %q, want \"abxxx\"", got)
	}
}

// focused shows w in a window and gives it the focus.
func focused(t *testing.T, w widget.Widget) (*mockEventSource, *App) {
	t.Helper()
	es := &mockEventSource{}
	a := New(WithEventSource(es))
	a.SetRoot(primitives.VBox(w))
	a.Window().HandleResize(400, 300)
	a.Window().Frame()
	f, ok := w.(widget.Focusable)
	if !ok {
		t.Fatalf("%T takes no focus", w)
	}
	a.Window().Context().RequestFocus(w)
	if !f.IsFocused() {
		t.Fatalf("%T has no focus", w)
	}
	return es, a
}
