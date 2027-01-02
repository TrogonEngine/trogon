package dropdown_test

import (
	"fmt"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/dropdown"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/theme/material3"
	"github.com/trogonengine/trogon/presentation/ui/uitest"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// picker is a dropdown in a window, and what it draws of its menu.
type picker struct {
	*offscreen.Window
	dd     *dropdown.Widget
	marked string   // the highlighted item, as last drawn
	drawn  []string // of the last frame
	log    []string // the callbacks
}

func pick(t *testing.T, items []dropdown.ItemDef, options ...dropdown.Option) *picker {
	t.Helper()
	p := &picker{}
	p.dd = dropdown.New(append([]dropdown.Option{
		dropdown.ItemDefs(items), dropdown.Searchable(true),
		dropdown.OnHighlight(func(i int, v string) { p.log = append(p.log, fmt.Sprint("over ", i, v)) }),
		dropdown.OnChange(func(i int, v string) { p.log = append(p.log, fmt.Sprint("pick ", i, v)) }),
		dropdown.PaintItem(30, func(_ widget.Context, _ widget.Canvas, it *dropdown.ItemPaintState) {
			p.drawn = append(p.drawn, it.Item.Value)
			if it.Highlighted {
				p.marked = it.Item.Value
			}
		}),
	}, options...)...)
	p.Window = offscreen.NewWindow(primitives.VBox(p.dd, button.New(button.Text("Next"))).CrossAlign(primitives.CrossAxisStart))
	t.Cleanup(p.Close)
	p.Resize(400, 600, 1)
	p.look()
	p.App.Window().Context().RequestFocus(p.dd)
	return p
}

// look draws the menu again, also if nothing has changed.
func (p *picker) look() {
	p.marked, p.drawn = "", nil
	if p.App.Window().HasOverlays() {
		for _, w := range p.App.Window().OverlayContentWidgets() {
			w.(interface{ SetNeedsRedraw(bool) }).SetNeedsRedraw(true)
		}
	}
	p.Draw()
}

func (p *picker) keys(keys ...event.Key) {
	for _, k := range keys {
		p.App.Window().HandleEvent(event.NewKeyEvent(event.KeyPress, k, 0, 0))
		p.App.Window().HandleEvent(event.NewKeyEvent(event.KeyRelease, k, 0, 0))
	}
	p.look()
}

func (p *picker) typed(s string) {
	for _, r := range s {
		p.App.Window().HandleEvent(event.NewKeyEvent(event.KeyPress, event.KeyUnknown, r, 0))
	}
	p.look()
}

var metals = []dropdown.ItemDef{
	{Value: "None"},
	{Value: "Gold", Group: "Metal", Keywords: []string{"rich"}}, {Value: "Rose gold", Group: "Metal"}, {Value: "Rust", Group: "Metal", Disabled: true},
	{Value: "Café", Group: "Food"}, {Value: "Marigold", Group: "Food"},
}

func TestSearchable_Finds(t *testing.T) {
	p := pick(t, metals)
	p.keys(event.KeyEnter)
	if !p.dd.IsOpen() || len(p.drawn) != len(metals) || p.marked != "" {
		t.Fatalf("open shows %v, %q highlighted", p.drawn, p.marked)
	}
	for _, c := range []struct{ typed, want string }{
		{"GOLD", "Gold, Rose gold, Marigold"}, {"cafe", "Café"}, {"rich", "Gold"}, {"food", "Café, Marigold"}, {"gold ro", "Rose gold"}, {"zz", ""},
	} {
		p.typed(c.typed)
		if got := strings.Join(p.drawn, ", "); got != c.want {
			t.Errorf("%s: got %s, want %s", c.typed, got, c.want)
		}
		if p.marked != strings.Split(c.want, ", ")[0] {
			t.Errorf("%s: %q is highlighted", c.typed, p.marked)
		}
		for range c.typed {
			p.keys(event.KeyBackspace)
		}
	}
	if len(p.drawn) != len(metals) {
		t.Errorf("an empty search shows %v", p.drawn)
	}
}

func TestSearchable_Keys(t *testing.T) {
	many := make([]dropdown.ItemDef, 0, 30)
	for i := range 30 {
		many = append(many, dropdown.ItemDef{Value: fmt.Sprintf("%02d", i), Disabled: i == 0 || i == 29 || i == 4})
	}
	p := pick(t, many, dropdown.Selected(2), dropdown.MaxVisibleItems(5))
	p.keys(event.KeyDown)
	for i, c := range []struct {
		key  event.Key
		want string
	}{
		{event.KeyDown, "03"}, {event.KeyDown, "05"}, {event.KeyUp, "03"}, {event.KeyEnd, "28"}, {event.KeyDown, "28"}, {event.KeyPageUp, "24"},
		{event.KeyHome, "01"}, {event.KeyUp, "01"}, {event.KeyPageUp, "01"}, {event.KeyPageDown, "05"}, {event.KeyEnd, "28"}, {event.KeyPageDown, "28"},
	} {
		p.keys(c.key)
		if p.marked != c.want { // it is drawn only if it is in view
			t.Errorf("%d, %v: %q is highlighted, want %s", i, c.key, p.marked, c.want)
		}
	}
	p.log = nil
	p.keys(event.KeyEnter)
	if p.dd.IsOpen() || p.dd.SelectedIndex() != 28 || !slices.Equal(p.log, []string{"over -1", "pick 2828"}) {
		t.Errorf("Enter: selected %d, %v", p.dd.SelectedIndex(), p.log)
	}
	if !p.App.Window().Context().IsFocused(p.dd) {
		t.Error("the dropdown has lost the focus")
	}
	p.keys(event.KeyEnter)
	if p.marked != "28" {
		t.Errorf("it opens at %q", p.marked)
	}
	p.log = nil
	p.keys(event.KeyUp, event.KeyEscape)
	if p.dd.IsOpen() || p.dd.SelectedIndex() != 28 || !slices.Equal(p.log, []string{"over 2727", "over -1"}) {
		t.Errorf("Escape: selected %d, %v", p.dd.SelectedIndex(), p.log)
	}
	p.keys(event.KeyEnter, event.KeyTab)
	if p.dd.IsOpen() || p.App.Window().Context().IsFocused(p.dd) {
		t.Error("Tab does not go on to the next widget")
	}
}

func TestSearchable_TypeWhenClosed(t *testing.T) {
	p := pick(t, metals)
	p.typed("ro")
	if !p.dd.IsOpen() || p.marked != "Rose gold" {
		t.Fatalf("%q is highlighted", p.marked)
	}
	p.keys(event.KeyEscape)
	// The space that opens the menu does not count as typed.
	p.keys(event.KeySpace)
	p.typed(" ")
	if len(p.drawn) != len(metals) {
		t.Errorf("shows %v", p.drawn)
	}
	p.typed("x")
	p.keys(event.KeyEnter)
	if p.dd.SelectedIndex() != -1 || !p.dd.IsOpen() {
		t.Error("Enter picked something though nothing was found")
	}
}

func TestSearchable_Pointer(t *testing.T) {
	p := pick(t, metals)
	mouse := func(kind event.MouseEventType, y float32) {
		at := geometry.Pt(50, y)
		p.App.Window().HandleEvent(event.NewMouseEvent(kind, event.ButtonLeft, 0, at, at, 0))
		p.look()
	}
	p.keys(event.KeyEnter)
	// The trigger is 48 high, then comes the field, None and the heading Metal.
	top := float32(48 + 2 + 4 + 33 + 4 + 4)
	mouse(event.MouseMove, top+15)
	if p.marked != "None" {
		t.Errorf("%q is highlighted", p.marked)
	}
	mouse(event.MouseMove, top+40)
	mouse(event.MousePress, top+40)
	if !p.dd.IsOpen() || p.marked != "None" {
		t.Error("the heading can be picked")
	}
	mouse(event.MousePress, top+30+32+75)
	if !p.dd.IsOpen() {
		t.Error("a disabled item can be picked")
	}
	mouse(event.MousePress, top+30+32+45)
	if p.dd.IsOpen() || p.dd.SelectedValue() != "Rose gold" {
		t.Errorf("picked %q", p.dd.SelectedValue())
	}
	p.keys(event.KeyEnter)
	mouse(event.MousePress, 590)
	if p.dd.IsOpen() || p.dd.SelectedValue() != "Rose gold" {
		t.Error("a click elsewhere does not close it")
	}
}

func TestSearchable_Wheel(t *testing.T) {
	p := pick(t, metals, dropdown.MaxVisibleItems(2))
	p.keys(event.KeyEnter)
	if p.drawn[0] != "None" {
		t.Fatalf("shows %v", p.drawn)
	}
	for _, c := range []struct {
		by   float32
		want string
	}{{-100, "Marigold"}, {100, "None"}} {
		p.App.Window().HandleEvent(uitest.WheelScroll(50, 100, c.by))
		p.look()
		if !slices.Contains(p.drawn, c.want) || len(p.drawn) > 3 {
			t.Errorf("shows %v, want %s", p.drawn, c.want)
		}
	}
}

// The menu fits into the window, and goes away with its dropdown.
func TestSearchable_Window(t *testing.T) {
	many := make([]dropdown.ItemDef, 0, 30)
	for i := range 30 {
		many = append(many, dropdown.ItemDef{Value: fmt.Sprint(i)})
	}
	p := pick(t, many, dropdown.MaxVisibleItems(30))
	p.Resize(400, 300, 1)
	p.look()
	p.keys(event.KeyEnter)
	b := p.App.Window().OverlayContentWidgets()[0].(interface{ Bounds() geometry.Rect }).Bounds()
	if b.Min.Y < 48 || b.Max.Y > 300 || b.Height() < 200 {
		t.Errorf("the menu is at %v", b)
	}
	p.SetRoot(primitives.Box())
	p.look()
	if p.App.Window().HasOverlays() {
		t.Error("the menu stays")
	}
}

// The menu is as tall as what it shows, and stays at its trigger.
func TestSearchable_Fits(t *testing.T) {
	for _, above := range []bool{false, true} {
		p := pick(t, metals)
		if above {
			p.SetRoot(primitives.VBox(primitives.Box().Height(400), p.dd))
			p.look()
			p.App.Window().Context().RequestFocus(p.dd)
		}
		p.keys(event.KeyEnter)
		bounds := func() geometry.Rect {
			return p.App.Window().OverlayContentWidgets()[0].(interface{ Bounds() geometry.Rect }).Bounds()
		}
		open := bounds()
		if above != (open.Max.Y <= p.dd.ScreenBounds().Min.Y) {
			t.Fatalf("the menu is at %v", open)
		}
		p.typed("cafe")
		one := bounds()
		if one.Height() > open.Height()-100 {
			t.Errorf("one item has a menu of %v, all have %v", one, open)
		}
		if above && one.Max.Y != open.Max.Y || !above && one.Min.Y != open.Min.Y {
			t.Errorf("the menu moves from %v to %v", open, one)
		}
		p.keys(event.KeyBackspace, event.KeyBackspace, event.KeyBackspace, event.KeyBackspace)
		if bounds() != open {
			t.Errorf("without a search it is at %v, was at %v", bounds(), open)
		}
	}
}

func TestSearchable_SignalAndA11y(t *testing.T) {
	chosen := state.NewSignal(1)
	p := pick(t, metals, dropdown.SelectedSignal(chosen), dropdown.A11yHint("Metal"))
	p.keys(event.KeyEnter)
	if p.marked != "Gold" {
		t.Errorf("%q is highlighted", p.marked)
	}
	menu := p.App.Window().OverlayContentWidgets()[0].(interface {
		AccessibilityLabel() string
		AccessibilityValue() string
	})
	p.keys(event.KeyDown)
	if menu.AccessibilityLabel() != "Metal" || menu.AccessibilityValue() != "Rose gold" || p.dd.AccessibilityValue() != "Gold" {
		t.Errorf("the menu says %s, %s", menu.AccessibilityLabel(), menu.AccessibilityValue())
	}
	if s := p.dd.AccessibilityState(); !s.IsExpanded() || s.Disabled || p.dd.AccessibilityLabel() != "Metal" {
		t.Errorf("the state is %+v", s)
	}
	p.keys(event.KeyEnter)
	if chosen.Get() != 2 || p.dd.AccessibilityState().IsExpanded() {
		t.Errorf("the signal has %d", chosen.Get())
	}
}

// Groups have headings also without a search, and the keys work.
func TestGroups(t *testing.T) {
	p := pick(t, metals, dropdown.Searchable(false), dropdown.PainterOpt(dropdown.DefaultPainter{}))
	p.keys(event.KeySpace)
	p.typed("r")
	p.keys(event.KeyDown, event.KeyDown, event.KeySpace)
	if p.dd.SelectedValue() != "Gold" {
		t.Errorf("picked %q", p.dd.SelectedValue())
	}
}

// An item that moves is drawn again and again, and the window rests afterwards.
func TestPaintItem_Animate(t *testing.T) {
	drawn := 0
	p := pick(t, metals, dropdown.PaintItem(30, func(_ widget.Context, _ widget.Canvas, it *dropdown.ItemPaintState) {
		if it.Highlighted {
			drawn++
			it.Animate()
		}
	}))
	p.keys(event.KeyEnter, event.KeyDown)
	for end := time.Now().Add(5 * time.Second); drawn < 5 && time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		p.Draw()
	}
	if drawn < 5 {
		t.Errorf("the item was drawn %d times", drawn)
	}
	p.keys(event.KeyEscape)
	rests := false
	for end := time.Now().Add(5 * time.Second); !rests && time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		rests = !p.Changed()
		p.Draw()
	}
	if !rests {
		t.Error("the window does not rest after the menu has closed")
	}
}

// DROPDOWN_SHOTS names a folder for a picture of each look of the menu.
func TestSearchable_Picture(t *testing.T) {
	for name, painter := range map[string]dropdown.Painter{"default": dropdown.DefaultPainter{}, "material": material3.DropdownPainter{Theme: material3.NewDark(widget.Hex(0x6750A4))}} {
		dd := dropdown.New(dropdown.ItemDefs(metals), dropdown.Searchable(true), dropdown.PainterOpt(painter), dropdown.Selected(2))
		p := &picker{Window: offscreen.NewWindow(primitives.VBox(dd).Padding(10).CrossAlign(primitives.CrossAxisStart)), dd: dd}
		p.Resize(220, 440, 2)
		p.look()
		p.App.Window().Context().RequestFocus(dd)
		p.keys(event.KeyEnter, event.KeyUp)
		p.look()
		img, _ := p.Draw()
		if dir := os.Getenv("DROPDOWN_SHOTS"); dir != "" {
			f, err := os.Create(filepath.Join(dir, "dropdown-"+name+".png"))
			if err != nil {
				t.Fatal(err)
			}
			_ = png.Encode(f, img)
			_ = f.Close()
		}
		p.Close()
	}
}
