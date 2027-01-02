package primitives_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"

	p "github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// words is text of 10 by 20 pixel letters that wraps anywhere, so that
// sizes are easy to state.
type words struct {
	widget.WidgetBase
	n       int
	layouts int
}

func text(n int) *words {
	w := &words{n: n}
	w.SetVisible(true)
	return w
}

func (w *words) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	w.layouts++
	perLine := max(1, min(w.n, int(c.MaxWidth/10)))
	return c.Constrain(geometry.Sz(float32(perLine*10), float32((w.n+perLine-1)/perLine*20)))
}
func (w *words) LayoutFlex(horizontal bool) widget.Flex {
	if horizontal {
		return widget.FlexShrink
	}
	return widget.FlexRigid
}
func (w *words) Draw(widget.Context, widget.Canvas)     {}
func (w *words) Event(widget.Context, event.Event) bool { return false }

// list takes all the space there is; control has a size it needs.
type list struct{ words }

func (l *list) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	return c.BiggestFinite(50, 50)
}
func (l *list) LayoutFlex(bool) widget.Flex { return widget.FlexFill }

type control struct {
	words
	w, h float32
}

func (b *control) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	return c.Constrain(geometry.Sz(b.w, b.h))
}
func (b *control) LayoutFlex(bool) widget.Flex { return widget.FlexRigid }

func newList() widget.Widget {
	l := &list{}
	l.SetVisible(true)
	return l
}

func newControl(w, h float32) widget.Widget {
	c := &control{w: w, h: h}
	c.SetVisible(true)
	return c
}

// field is a control that fills its width, like a text field.
type field struct{ control }

func (b *field) LayoutFlex(horizontal bool) widget.Flex {
	if horizontal {
		return widget.FlexFill
	}
	return widget.FlexRigid
}

func newFillingControl(w, h float32) widget.Widget {
	c := &field{control{w: w, h: h}}
	c.SetVisible(true)
	return c
}

func problems(b *p.BoxWidget) string {
	found := widget.LayoutProblems(b)
	out := make([]string, 0, len(found))
	for _, x := range found {
		side := "high"
		if x.Horizontal {
			side = "wide"
		}
		n := -1
		for i, c := range x.Widget.Children() {
			if c == x.Child {
				n = i
			}
		}
		out = append(out, fmt.Sprintf("%v child %d needs %g %s has %g", x.Kind, n, x.Need, side, x.Have))
	}
	return strings.Join(out, "; ")
}

func TestLayoutRules(t *testing.T) {
	at := func(w, h float32) geometry.Constraints { return geometry.Loose(geometry.Sz(w, h)) }
	tight := func(w, h float32) geometry.Constraints { return geometry.Tight(geometry.Sz(w, h)) }
	endless := geometry.Constraints{MaxWidth: 300, MaxHeight: geometry.Infinity}
	none := p.Extent{}
	for _, tc := range []struct {
		name     string
		box      *p.BoxWidget
		in       geometry.Constraints
		want     string
		problems string
	}{
		// Short space.
		{"text gives way, a control does not", p.HBox(text(10), newControl(60, 20)), at(110, 80),
			"0,0 110×40 | 0,0 50×40 | 50,0 60×20", ""},
		{"whichever comes first", p.HBox(newControl(60, 20), text(10)), at(110, 80),
			"0,0 110×40 | 0,0 60×20 | 60,0 50×40", ""},
		{"texts shrink in proportion", p.HBox(text(20), text(10)), at(240, 80),
			"0,0 240×40 | 0,0 160×40 | 160,0 80×40", ""},
		{"a list leaves room for a control", p.HBox(newList(), newControl(60, 20)), at(200, 50),
			"0,0 200×50 | 0,0 140×50 | 140,0 60×20", ""},
		{"also in a column", p.VBox(newControl(60, 20), newList(), newControl(60, 20)), at(200, 100),
			"0,0 200×100 | 0,0 60×20 | 0,20 200×60 | 0,80 60×20", ""},
		{"a minimum comes before text", p.HBox(text(10), p.Expanded(block(5, 5)).Min(60)), at(110, 80),
			"0,0 110×40 | 0,0 50×40 | 50,0 60×5", ""},
		{"fixed sizes overflow", p.HBox(block(200, 10), block(200, 10), block(200, 10)), at(300, 50),
			"0,0 300×10 | 0,0 200×10 | 200,0 200×10 | 400,0 200×10", "overflow child 1 needs 600 wide has 300"},
		{"controls overflow", p.VBox(newControl(10, 30), newControl(10, 30)), at(50, 40),
			"0,0 10×40 | 0,0 10×30 | 0,30 10×30", "overflow child 1 needs 60 high has 40"},
		{"too wide for a column", p.VBox(newControl(80, 10)), at(50, 40),
			"0,0 50×10 | 0,0 50×10", ""},
		{"a fixed child too wide for a column", p.VBox(block(80, 10)), at(50, 40),
			"0,0 50×10 | 0,0 80×10", "overflow child 0 needs 80 wide has 50"},
		{"nothing left to fill", p.HBox(block(100, 10), p.Expanded(newList())), at(100, 50),
			"0,0 100×50 | 0,0 100×10 | 100,0 0×50", "squeezed child 1 needs 1 wide has 0"},
		{"an empty spacer is fine", p.HBox(block(100, 10), p.Spacer()), at(100, 50),
			"0,0 100×10 | 0,0 100×10 | 100,0 0×0", ""},

		// Filling.
		{"limits", p.HBox(p.Expanded(block(0, 5)).Max(50), p.Expanded(block(0, 5)), p.Expanded(block(0, 5)).Min(200)), tight(300, 5),
			"0,0 300×5 | 0,0 50×5 | 50,0 50×5 | 100,0 200×5", ""},
		{"a minimum takes from a maximum", p.HBox(p.Expanded(block(0, 5)).Max(150), p.Expanded(block(0, 5)).Min(200)), tight(300, 5),
			"0,0 300×5 | 0,0 100×5 | 100,0 200×5", ""},
		{"all at their limit", p.HBox(p.Expanded(block(0, 5)).Max(50), block(20, 5)), tight(300, 5),
			"0,0 300×5 | 0,0 50×5 | 50,0 20×5", ""},
		{"two lists", p.HBox(newList(), newList()), tight(300, 20),
			"0,0 300×20 | 0,0 150×20 | 150,0 150×20", ""},
		{"a list with a greatest width", p.HBox(p.Box(newList()).MaxWidthValue(40), newList()), tight(300, 20),
			"0,0 300×20 | 0,0 40×20 | 40,0 260×20", ""},
		{"a list in a scroll view", p.VBox(block(10, 10), newList()), endless,
			"0,0 300×60 | 0,0 10×10 | 0,10 300×50", "endless child 1 needs 50 high has 50"},

		// Extents.
		{"a fixed extent", p.HBox(p.Sized(text(2), p.Fixed(70), p.Extent{}), p.Sized(text(3), p.Fill(), none)), tight(200, 20),
			"0,0 200×20 | 0,0 70×20 | 70,0 130×20", ""},
		{"hug does not stretch", p.VBox(p.Sized(text(2), p.Hug(), none), text(3)).CrossAlign(p.CrossAxisStretch), tight(200, 90),
			"0,0 200×90 | 0,0 20×20 | 0,20 200×20", ""},
		{"fill across a column", p.VBox(p.Sized(text(2), p.Fill(), none), text(3)), tight(200, 90),
			"0,0 200×90 | 0,0 200×20 | 0,20 30×20", ""},

		// Across the layout direction.
		{"a column stretches to its widest", p.VBox(newControl(80, 10), newControl(20, 10)).CrossAlign(p.CrossAxisStretch), at(300, 90),
			"0,0 80×20 | 0,0 80×10 | 0,10 80×10", ""},
		{"a row stretches to its highest", p.HBox(newControl(10, 50), newControl(10, 20)).CrossAlign(p.CrossAxisStretch), at(300, 90),
			"0,0 20×50 | 0,0 10×50 | 10,0 10×50", ""},
		{"a row stretches by itself only to a set height", p.HBox(newControl(10, 50), newControl(10, 20)), tight(300, 90),
			"0,0 300×90 | 0,0 10×90 | 10,0 10×90", ""},
		{"or not at all", p.HBox(newControl(10, 50), newControl(10, 20)).CrossAlign(p.CrossAxisStart), tight(300, 90),
			"0,0 300×90 | 0,0 10×50 | 10,0 10×20", ""},
		{"a column that hugs", p.VBox(block(240, 10), p.HBox(p.Expanded(newControl(50, 20)), p.Expanded(newControl(50, 20)))).Hug(true), at(600, 90),
			"0,0 240×30 | 0,0 240×10 | 0,10 240×20", ""},
		{"a column that does not", p.VBox(block(240, 10), p.HBox(p.Expanded(newControl(50, 20)), p.Expanded(newControl(50, 20)))), at(600, 90),
			"0,0 600×30 | 0,0 240×10 | 0,10 600×20", ""},
		{"a row that hugs shares what its children want", p.HBox(p.Expanded(newControl(30, 10)), p.Expanded(newControl(70, 10))).Hug(true), at(600, 90),
			"0,0 100×10 | 0,0 50×10 | 50,0 50×10", "squeezed child 1 needs 70 wide has 50"},
		{"a column that hugs is wide enough for a control that fills it", p.VBox(block(30, 10), newFillingControl(100, 20)).Hug(true), at(600, 90),
			"0,0 100×30 | 0,0 30×10 | 0,10 100×20", ""},
		{"and for the label of a button that fills it", p.VBox(block(30, 10), p.Sized(newControl(80, 20), p.Fill(), none)).Hug(true), at(600, 90),
			"0,0 80×30 | 0,0 30×10 | 0,10 80×20", ""},
		{"but not for a text that fills it", p.VBox(block(100, 10), p.Sized(text(15), p.Fill(), none)).Hug(true), at(600, 90),
			"0,0 100×50 | 0,0 100×10 | 0,10 100×40", ""},
		{"a row that hugs a field stretches", p.VBox(block(200, 10), p.HBox(block(30, 10), newFillingControl(100, 20)).Hug(true)).Hug(true), at(600, 90),
			"0,0 200×30 | 0,0 200×10 | 0,10 200×20", ""},
		{"and widens a narrow column", p.VBox(block(20, 10), p.HBox(block(30, 10), newFillingControl(100, 20)).Hug(true)).Hug(true), at(600, 90),
			"0,0 130×30 | 0,0 20×10 | 0,10 130×20", ""},
		{"also one whose width is set", p.VBox(p.HBox(block(30, 10), p.Spacer(), block(30, 10)).Hug(true)).Hug(true), tight(300, 90),
			"0,0 300×90 | 0,0 300×10", ""},
		{"a row that hugs stretches to place its children at the end", p.VBox(block(200, 10), p.HBox(block(30, 10)).MainAlign(p.MainAxisEnd).Hug(true)).Hug(true), at(600, 90),
			"0,0 200×20 | 0,0 200×10 | 0,10 200×10", ""},
		{"hidden children leave no gap", p.HBox(block(10, 10), p.Sized(block(50, 50), none, none).Show(false), block(10, 10)).Gap(5), at(600, 90),
			"0,0 25×10 | 0,0 10×10 | 0,0 0×0 | 15,0 10×10", ""},
		{"a hidden filling child takes no share", p.HBox(p.Sized(block(5, 10), p.Fill(), none).Show(false), p.Sized(block(5, 10), p.Fill(), none)), at(100, 90),
			"0,0 100×10 | 0,0 0×0 | 0,0 100×10", ""},
		{"a grid skips hidden cells", p.Grid(2, p.Sized(block(50, 50), none, none).Show(false), newControl(10, 10), newControl(10, 10)).Gap(2), at(300, 300),
			"0,0 22×10 | 0,0 0×0 | 0,0 10×10 | 12,0 10×10", ""},
		{"centers on whole pixels", p.VBox(block(5, 5)).CrossAlign(p.CrossAxisCenter).MainAlign(p.MainAxisCenter), tight(20, 20),
			"0,0 20×20 | 8,8 5×5", ""},

		// Stack.
		{"anchors", p.Stack(
			p.Sized(block(10, 10), none, none),
			p.Sized(block(10, 10), none, none).Anchor(p.AnchorCenter),
			p.Sized(block(10, 10), none, none).Anchor(p.AnchorBottomRight).Offset(5, 4),
			p.Sized(block(10, 10), none, none).Anchor(p.AnchorTopRight).Offset(5, 4)), tight(100, 60),
			"0,0 100×60 | 0,0 10×10 | 45,25 10×10 | 85,46 10×10 | 85,4 10×10", ""},
		{"a stack is as large as its largest child", p.Stack(p.Sized(text(1), p.Fill(), p.Fill()), block(70, 10), block(10, 30)).Padding(5), at(300, 300),
			"0,0 300×300 | 5,5 290×290 | 5,5 70×10 | 5,5 10×30", ""},
		{"or if it hugs, without those that fill", p.Stack(p.Sized(text(1), p.Fill(), p.Fill()), block(70, 10), block(10, 30)).Padding(5).Hug(true), at(300, 300),
			"0,0 80×40 | 5,5 70×30 | 5,5 70×10 | 5,5 10×30", ""},
		{"a stack overflows", p.Stack(block(70, 10)), at(50, 50), "0,0 50×10 | 0,0 70×10", "overflow child 0 needs 70 wide has 50"},

		// Grid.
		{"a grid hugs its widest cell", p.Grid(2, text(1), text(4), text(1)).Gap(2), at(300, 300),
			"0,0 82×42 | 0,0 40×20 | 42,0 40×20 | 0,22 40×20", ""},
		{"a grid shares a set width", p.Grid(3, newControl(5, 10), newControl(5, 30), newControl(5, 10), newControl(5, 10)).Gap(10), tight(320, 100),
			"0,0 320×100 | 0,0 100×30 | 110,0 100×30 | 220,0 100×30 | 0,40 100×10", ""},
		{"rows share the height that is left", p.Grid(1, newControl(5, 10), newList(), newList()), tight(50, 100),
			"0,0 50×100 | 0,0 50×10 | 0,10 50×45 | 0,55 50×45", ""},
		{"a grid centers", p.Grid(2, newControl(10, 10), newControl(30, 30)).CrossAlign(p.CrossAxisCenter), at(300, 300),
			"0,0 60×30 | 10,10 10×10 | 30,0 30×30", ""},
		{"a grid overflows", p.Grid(1, newControl(10, 30), newControl(10, 30)), at(300, 40),
			"0,0 10×40 | 0,0 10×30 | 0,30 10×30", "overflow child 1 needs 60 high has 40"},
		{"an empty grid", p.Grid(0).Padding(3), at(300, 300), "0,0 6×6", ""},

		{"a wrapped row overflows", p.HBox(block(30, 30), block(30, 30)).Wrap(true), at(40, 40),
			"0,0 30×40 | 0,0 30×30 | 0,30 30×30", "overflow child 1 needs 60 high has 40"},
	} {
		if got := rects(tc.box, tc.in); got != tc.want {
			t.Errorf("%s:\n got %s\nwant %s", tc.name, got, tc.want)
		}
		if got := problems(tc.box); got != tc.problems {
			t.Errorf("%s: problems %q, want %q", tc.name, got, tc.problems)
		}
	}
}

// TestLayoutOrder: the order of the children decides where they stand, and
// never how large they are.
func TestLayoutOrder(t *testing.T) {
	rnd := rand.New(rand.NewPCG(3, 4))
	for n := range 4000 {
		count := 1 + rnd.IntN(5)
		makers := make([]func() widget.Widget, 0, count)
		for range count {
			a, b := 1+rnd.IntN(20), float32(1+rnd.IntN(60))
			makers = append(makers, []func() widget.Widget{
				func() widget.Widget { return text(a) },
				func() widget.Widget { return newControl(b, b/2) },
				newList,
				func() widget.Widget { return p.Expanded(text(a)).Flex(b).Min(float32(a)) },
				func() widget.Widget { return p.Sized(text(a), p.Fixed(b), p.Extent{}) },
				func() widget.Widget { return p.VBox(text(a), newControl(b, 5)) },
			}[rnd.IntN(6)])
		}
		across, hug, row := p.CrossAxisAlignment(rnd.IntN(4)), rnd.IntN(2) == 0, rnd.IntN(2) == 0
		c := geometry.Loose(geometry.Sz(float32(rnd.IntN(400)), float32(rnd.IntN(400))))
		sizes := func(order []int) []geometry.Size {
			children := make([]widget.Widget, len(order))
			for i, k := range order {
				children[i] = makers[k]()
			}
			b := p.Box(children...).Gap(3).CrossAlign(across).Hug(hug)
			if row {
				b.SetDirection(p.DirectionHorizontal)
			}
			b.Layout(widget.NewContext(), c)
			out := make([]geometry.Size, len(order)+1)
			out[len(order)] = b.Size()
			for i, k := range order {
				out[k] = children[i].(interface{ Size() geometry.Size }).Size()
			}
			return out
		}
		order := rnd.Perm(len(makers))
		straight := make([]int, len(makers))
		for i := range straight {
			straight[i] = i
		}
		a, b := sizes(straight), sizes(order)
		for i := range a {
			if d := a[i].Sub(b[i]); max(d.Width, -d.Width, d.Height, -d.Height) > .02 {
				t.Fatalf("case %d, row %v hug %v across %v in %v: %v in order, %v as %v", n, row, hug, across, c, a, b, order)
			}
		}
	}
}

// TestLayoutUnchanged: a child whose size is tried and then changed is laid
// out no more when only its sibling changes, however often the box is.
func TestLayoutUnchanged(t *testing.T) {
	for name, b := range map[string]func(a, b widget.Widget) *p.BoxWidget{
		"shrunk":    func(a, b widget.Widget) *p.BoxWidget { return p.HBox(a, b) },
		"stretched": func(a, b widget.Widget) *p.BoxWidget { return p.VBox(a, b).CrossAlign(p.CrossAxisStretch) },
	} {
		kept, other := text(20), p.Box().Width(100).Height(10)
		ctx, c := widget.NewContext(), geometry.Loose(geometry.Sz(200, 200))
		box := b(kept, other)
		widget.LayoutChild(box, ctx, c)
		kept.layouts = 0
		for h := range 5 {
			other.Height(float32(20 + h))
			widget.LayoutChild(box, ctx, c)
		}
		if kept.layouts != 0 {
			t.Errorf("%s: laid out %d times for a change of its sibling", name, kept.layouts)
		}
		// The size it ends up with is the one its layout is for.
		if kept.Size().Width > 200 || kept.Size() != widget.LayoutChild(kept, ctx, geometry.Tight(kept.Size())) {
			t.Errorf("%s: size %v", name, kept.Size())
		}
	}
}

func BenchmarkLayout(b *testing.B) {
	for _, bc := range []struct {
		name string
		make func(i int) widget.Widget
	}{
		{"fixed", func(int) widget.Widget { return block(10, 10) }},
		{"filling", func(int) widget.Widget { return p.Expanded(block(10, 10)) }},
	} {
		b.Run(bc.name, func(b *testing.B) {
			children := make([]widget.Widget, 20)
			for i := range children {
				children[i] = bc.make(i)
			}
			box := p.HBox(children...)
			ctx, c := widget.NewContext(), geometry.Tight(geometry.Sz(1000, 100))
			b.ReportAllocs()
			for b.Loop() {
				box.Layout(ctx, c)
			}
		})
	}
}

// What is hidden from the start has no layout of its own to renew.
func TestSized_ShowAfterLayout(t *testing.T) {
	ctx, room := widget.NewContext(), geometry.Loose(geometry.Sz(100, 100))
	part := p.Sized(p.Box().Width(30).Height(20), p.Hug(), p.Hug()).Show(false)
	box := p.VBox(part)
	if got := widget.LayoutChild(box, ctx, room); got.Height != 0 {
		t.Errorf("hidden it takes %v", got)
	}
	for _, show := range []bool{true, false, true} {
		part.Show(show)
		if got := widget.LayoutChild(box, ctx, room); (got.Height == 20) != show {
			t.Errorf("shown %v, it takes %v", show, got)
		}
	}
}
