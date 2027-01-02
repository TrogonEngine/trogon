package primitives_test

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/uitest"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func boundsOf(w widget.Widget) geometry.Rect {
	return w.(interface{ Bounds() geometry.Rect }).Bounds()
}

// A row in a right-to-left scope has its first child at the right; a
// left-to-right scope inside it keeps its own row as it is.
func TestDirectionScopeMirrorsRows(t *testing.T) {
	a := primitives.Box().Width(30).Height(10)
	b := primitives.Box().Width(20).Height(10)
	c := primitives.Box().Width(10).Height(10)
	d := primitives.Box().Width(10).Height(10)
	kept := primitives.HBox(c, d).Gap(5)
	row := primitives.HBox(a, b, kept).Gap(10)
	scope := primitives.DirectionScope(widget.RightToLeft, row)
	ctx := widget.NewContext()
	widget.LayoutChild(scope, ctx, geometry.Tight(geometry.Sz(200, 10)))
	if got := boundsOf(a); got.Min.X != 170 {
		t.Errorf("first child at %v", got)
	}
	if got := boundsOf(b); got.Min.X != 140 {
		t.Errorf("second child at %v", got)
	}
	if got := boundsOf(kept); got.Min.X != 105 {
		t.Errorf("third child at %v", got)
	}

	keptScope := primitives.DirectionScope(widget.LeftToRight, primitives.HBox(c, d).Gap(5))
	row = primitives.HBox(a, keptScope)
	scope = primitives.DirectionScope(widget.RightToLeft, row)
	widget.LayoutChild(scope, ctx, geometry.Tight(geometry.Sz(200, 10)))
	if c, d := boundsOf(c), boundsOf(d); c.Min.X != 0 || d.Min.X != 15 {
		t.Errorf("the left-to-right row was mirrored: %v %v", c, d)
	}

	if scope.Direction() != widget.RightToLeft {
		t.Error("direction", scope.Direction())
	}
	scope.SetDirection(widget.LeftToRight)
	widget.LayoutChild(scope, ctx, geometry.Tight(geometry.Sz(200, 10)))
	if got := boundsOf(a); got.Min.X != 0 {
		t.Errorf("after SetDirection the first child is at %v", got)
	}
}

// The window's direction is that of every widget that no scope changes.
func TestWindowLayoutDirection(t *testing.T) {
	a := primitives.Box().Width(30).Height(10)
	row := primitives.HBox(a, primitives.Box().Width(30).Height(10))
	ctx := widget.NewContext()
	widget.SetLayoutDirection(ctx, widget.RightToLeft)
	widget.LayoutChild(row, ctx, geometry.Tight(geometry.Sz(100, 10)))
	if got := boundsOf(a); got.Min.X != 70 {
		t.Errorf("first child at %v", got)
	}
	// A theme scope keeps the direction around it.
	theme := primitives.ThemeScope(&darkThemeMock{}, row)
	widget.LayoutChild(theme, ctx, geometry.Tight(geometry.Sz(100, 10)))
	if got := boundsOf(a); got.Min.X != 70 {
		t.Errorf("in a theme scope the first child is at %v", got)
	}
}

// Text takes its direction from its first letter, or else from the layout,
// and start alignment follows it.
func TestTextDirection(t *testing.T) {
	for _, tc := range []struct {
		text   string
		layout widget.ReadingDirection
		set    widget.ReadingDirection
		align  primitives.TextAlign
		want   widget.TextAlign
		dir    widget.ReadingDirection
	}{
		{"Hello", widget.RightToLeft, widget.ReadingAuto, primitives.TextAlignStart, widget.TextAlignLeft, widget.LeftToRight},
		{"שלום", widget.LeftToRight, widget.ReadingAuto, primitives.TextAlignStart, widget.TextAlignRight, widget.RightToLeft},
		{"12:30", widget.RightToLeft, widget.ReadingAuto, primitives.TextAlignStart, widget.TextAlignRight, widget.RightToLeft},
		{"12:30", widget.LeftToRight, widget.ReadingAuto, primitives.TextAlignEnd, widget.TextAlignRight, widget.LeftToRight},
		{"Hello", widget.LeftToRight, widget.RightToLeft, primitives.TextAlignEnd, widget.TextAlignLeft, widget.RightToLeft},
		{"שלום", widget.LeftToRight, widget.ReadingAuto, widget.TextAlignLeft, widget.TextAlignLeft, widget.RightToLeft},
	} {
		ctx := widget.NewContext()
		widget.SetLayoutDirection(ctx, tc.layout)
		canvas := &uitest.MockCanvas{}
		text := primitives.Text(tc.text).Align(tc.align).Direction(tc.set)
		widget.LayoutChild(text, ctx, geometry.Loose(geometry.Sz(200, 50)))
		text.Draw(ctx, canvas)
		var align widget.TextAlign
		var dir widget.ReadingDirection
		switch {
		case len(canvas.StyledTexts) == 1:
			align, dir = canvas.StyledTexts[0].Style.Align, canvas.StyledTexts[0].Style.Direction
		case len(canvas.Texts) == 1:
			align, dir = canvas.Texts[0].Align, widget.LeftToRight
		default:
			t.Fatalf("%q: drew %d and %d texts", tc.text, len(canvas.Texts), len(canvas.StyledTexts))
		}
		if align != tc.want || dir != tc.dir {
			t.Errorf("%q in %v: aligned %v in %v, want %v in %v", tc.text, tc.layout, align, dir, tc.want, tc.dir)
		}
	}
}
