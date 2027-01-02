package designer

import (
	"bytes"
	"image"
	"image/png"
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

func TestMoveItem(t *testing.T) {
	for _, tc := range []struct{ kind, selected, want string }{
		{"Dropdown", "0", "2"}, {"ListView", "1", "0"}, {"GridView", "-1", "-1"}, {"Radio", `"One"`, "One"}, {"ListView", "model.index", "model.index"},
	} {
		e := open(t, tc.kind+` { items: ["One", "Two", "One"]; selected: `+tc.selected+` }`)
		e.Select(at(e))
		before := e.Text()
		if err := e.MoveItem(0, 2); err != nil {
			t.Fatal(err)
		}
		n := e.Selected()
		if n.Get("selected").Text != tc.want || n.Get("items").List[0].Text != "Two" {
			t.Errorf("unexpected result %s", e.Text())
		}
		e.Undo()
		if e.Text() != before || e.CanUndo() {
			t.Fatalf("undo: %s", e.Text())
		}
		e.Redo()
		if err := e.MoveItem(2, 0); err != nil || e.Selected().Get("items").List[0].Text != "One" {
			t.Fatalf("reverse: %v, %s", err, e.Text())
		}
	}
}

func TestMoveItemScopeAndBindings(t *testing.T) {
	e := open(t, `Dropdown { items: ["A","B"]; selected: 0; when width > 600 { items: ["C","D"] } }`)
	e.SetSize(geometry.Sz(800, 600))
	e.Select(at(e))
	if err := e.MoveItem(1, 0); err != nil {
		t.Fatal(err)
	}
	if n := e.Selected(); e.choices(n)[0].Text != "D" || e.PropertyValue(n, "selected").Text != "1" || n.Get("selected").Text != "0" || n.Get("items").List[0].Text != "A" {
		t.Error(e.Text())
	}
	for _, src := range []string{`ListView { items: model.items }`, `Dropdown { items:["One"] }`} {
		e = open(t, src)
		e.Select(at(e))
		if err := e.MoveItem(0, 1); err == nil || e.Text() != src || e.CanUndo() {
			t.Error(e.Text())
		}
	}
}

func TestMoveItemIcons(t *testing.T) {
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 1, 1))); err != nil {
		t.Fatal(err)
	}
	e := NewEditor("a.screen", `GridView { items: ["Red","Blue","Green"]; icons:["red.png"]; selected: 0 }`, screen.Options{Files: fstest.MapFS{"red.png": {Data: data.Bytes()}}})
	if err := e.Err(); err != nil {
		t.Fatal(err)
	}
	e.Select(at(e))
	if err := e.MoveItem(0, 2); err != nil {
		t.Fatal(err)
	}
	n := e.Selected()
	if icons := n.Get("icons").List; len(icons) != 3 || icons[0].Text != "" || icons[1].Text != "" || icons[2].Text != "red.png" || n.Get("items").List[2].Text != "Red" || n.Get("selected").Text != "2" {
		t.Error(e.Text())
	}
}

func TestCanvasReorder(t *testing.T) {
	w := show(t, open(t, `Stack { Dropdown { anchor: center; items: ["A","B","C","D","E","F","G","H","I","J"]; selected: 2 } }`))
	c := w.canvas
	click := func(at geometry.Point) { w.send(event.MousePress, at); w.send(event.MouseRelease, at) }
	point := func(r geometry.Rect) geometry.Point { return w.place(c.toScreen(r.Center())) }
	click(w.place(w.ed.Rect(at(w.ed, 0)).Center()))
	w.draw(t, "")
	if c.order == nil || c.orderRows().Min.Y < c.shown(w.ed.Selected()).Max.Y {
		t.Fatal("dropdown did not open beneath the control")
	}
	if c.order == nil {
		t.Fatal("no item menu")
	}
	w.draw(t, "")
	rows := c.orderRows()
	row := func(i int) geometry.Point {
		return point(geometry.NewRect(rows.Min.X, rows.Min.Y+float32(i*rowHeight), rows.Width(), rowHeight))
	}
	drag := func(i, j int) { w.send(event.MousePress, row(i)); w.send(event.MouseMove, row(j)) }
	drag(2, 0)
	w.send(event.MouseRelease, geometry.Pt(1, 1))
	if w.ed.CanUndo() {
		t.Fatal("outside release committed")
	}
	drag(2, 0)
	w.key(event.KeyEscape, 0)
	w.send(event.MouseRelease, row(0))
	if w.ed.CanUndo() || c.order != nil {
		t.Fatal("Escape did not cancel")
	}
	w.key(event.KeyEnter, 0)
	drag(2, 0)
	w.draw(t, "order")
	w.send(event.MouseRelease, row(0))
	if !w.ed.CanUndo() || w.ed.Selected().Get("items").List[0].Text != "C" || c.order == nil {
		t.Fatalf("drop: %s", w.ed.Text())
	}
	for range 9 {
		w.key(event.KeyDown, event.ModAlt)
	}
	if c.order.first < 2 || w.ed.Selected().Get("items").List[9].Text != "C" {
		t.Errorf("last row: %s", w.ed.Text())
	}
	w.key(event.KeyZ, event.ModCtrl)
	if c.order != nil || w.ed.Selected().Get("items").List[8].Text != "C" {
		t.Errorf("undo: %s", w.ed.Text())
	}
}

func TestOrderFitsCompactCanvas(t *testing.T) {
	w := show(t, open(t, `GridView { items: ["A","B","C","D","E","F","G","H","I","J"] }`))
	w.Window().HandleResize(960, 436)
	w.ed.Select(at(w.ed))
	w.draw(t, "")
	c := w.canvas
	click := func(r geometry.Rect) {
		point := w.place(c.toScreen(r.Center()))
		w.send(event.MousePress, point)
		w.send(event.MouseRelease, point)
	}
	w.Window().Context().RequestFocus(c)
	w.key(event.KeyEnter, 0)
	if c.order == nil {
		t.Fatal("no item menu")
	}
	w.draw(t, "")
	rows := c.orderRows()
	if !c.Bounds().ContainsRect(c.orderBox(rows)) || !c.orderBox(rows).ContainsRect(orderDone(rows)) {
		t.Fatal("clipped menu", rows, c.Bounds())
	}
	click(orderDone(rows))
	if c.order != nil || w.ed.CanUndo() {
		t.Fatal("Done did not close cleanly")
	}
}

func TestDragChoicesInPlace(t *testing.T) {
	for _, tc := range []struct {
		kind     string
		from, to geometry.Point
	}{
		{"ListView { rowHeight: 40;", geometry.Pt(54, 20), geometry.Pt(54, 100)},
		{"GridView { cellWidth: 70; cellHeight: 45; gap: 8;", geometry.Pt(31, 20), geometry.Pt(33, 75)},
		{"Radio { direction: horizontal;", geometry.Pt(12, 14), geometry.Pt(12, 14)},
	} {
		w := show(t, open(t, `Stack { `+tc.kind+` items: ["A","B","C"]; width: 202; height: 164; padding: 12; margin: 8; anchor: center } }`))
		c := w.canvas
		c.SetZoom(.75)
		w.draw(t, "")
		n := at(w.ed, 0)
		l := w.ed.choiceLayout(n)
		if l == nil {
			t.Fatal("missing layout", tc.kind)
		}
		from, to := tc.from.Add(l.rect.Min), tc.to.Add(l.rect.Min)
		if l.radio != nil {
			from, to = l.bounds(0).Center(), l.bounds(2).Center()
		}
		if l.hit(from) != 0 || l.hit(to) != 2 {
			t.Fatalf("%s: %v, %v to %v", tc.kind, l.rect, l.hit(from), l.hit(to))
		}
		initial := w.ed.Text()
		w.drag(from, to)
		if c.order != nil || w.ed.Text() != initial {
			t.Fatal("opened another menu or edited before release")
		}
		w.key(event.KeyEscape, 0)
		w.send(event.MouseRelease, w.mouse)
		if w.ed.CanUndo() {
			t.Fatal("Escape committed a move")
		}
		w.drag(from, to)
		w.send(event.MouseRelease, geometry.Pt(0, 0))
		if w.ed.CanUndo() {
			t.Fatal("release outside committed a move")
		}
		w.drag(from, to)
		w.send(event.MouseRelease, w.mouse)
		if at(w.ed, 0).Get("items").List[2].Text != "A" || c.order != nil || w.ed.Rect(at(w.ed, 0)) != w.ed.Rect(w.ed.Selected()) {
			t.Fatalf("%s: %s", tc.kind, w.ed.Text())
		}
		w.key(event.KeyZ, event.ModCtrl)
		if w.ed.Text() != initial || w.ed.CanUndo() {
			t.Fatalf("expected a single undo for %s", tc.kind)
		}
	}
}

func TestDragScrollAndMoveWidget(t *testing.T) {
	w := show(t, open(t, `Stack { ListView { items: ["A","B","C","D"]; x: 80; y: 60; width: 140; height: 80; rowHeight: 40 } }`))
	area := w.ed.Rect(at(w.ed, 0))
	origin := area.Min.Add(geometry.Pt(48, 20))
	start := w.place(origin)
	end := w.place(origin.Add(geometry.Pt(0, 40)))
	w.send(event.MousePress, start)
	w.send(event.MouseMove, end)
	w.Window().HandleEvent(event.NewWheelEvent(geometry.Pt(0, -1), end, end, 0))
	w.draw(t, "")
	w.send(event.MouseRelease, end)
	if got := at(w.ed, 0).Get("items").List[2].Text; got != "A" {
		t.Fatal("wheel did not reach row 3", w.ed.Text())
	}
	w.ed.Undo()
	w.draw(t, "")
	w.Window().HandleEvent(event.NewMouseEvent(event.MousePress, event.ButtonLeft, event.ButtonStateLeft, start, start, event.ModShift))
	to := start.Add(geometry.Pt(30, 0))
	w.send(event.MouseMove, to)
	w.send(event.MouseRelease, to)
	if n := at(w.ed, 0); w.ed.Rect(n) == area || n.Get("items").List[0].Text != "A" {
		t.Fatal("Shift must move the whole list", w.ed.Text())
	}
}
