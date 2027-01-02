package primitives

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func TestPart(t *testing.T) {
	sized := func(w, h Extent) *SizedWidget { return Sized(Box().Width(10).Height(10), w, h) }
	lay := func(b *BoxWidget, c geometry.Constraints) {
		t.Helper()
		widget.LayoutChild(b, widget.NewContext(), c)
	}
	check := func(what string, w *SizedWidget, width, height float32) {
		t.Helper()
		if got := w.Bounds().Size(); got != geometry.Sz(width, height) {
			t.Errorf("%s: got %v, want %v x %v", what, got, width, height)
		}
	}
	room := geometry.Tight(geometry.Sz(400, 200))

	a, b, c := sized(Part(.25), Part(.5)), sized(Part(.5).Max(150), Hug()), sized(Fill(), Fill())
	lay(HBox(a, b, c), room)
	check("quarter", a, 100, 100)
	check("half with a limit", b, 150, 10)
	check("rest", c, 150, 200)

	a, b = sized(Part(.5), Hug()), sized(Part(.5), Hug())
	row := HBox(a, b).Gap(20)
	lay(row, room)
	check("two halves and a gap", a, 190, 10)
	check("two halves and a gap", b, 190, 10)
	if len(row.LayoutProblems()) > 0 {
		t.Error("two halves do not fit")
	}

	a = sized(Part(.5), Part(.25))
	lay(VBox(a).Padding(20), room)
	check("column with a padding", a, 180, 40)
	lay(Stack(a), room)
	check("stack", a, 200, 50)
	lay(Grid(2, a), geometry.Tight(geometry.Sz(400, 200)))
	if got := a.Bounds().Width(); got != 100 {
		t.Errorf("half a cell is %v wide, want 100", got)
	}
	lay(HBox(a).Wrap(true), room)
	if got := a.Bounds().Width(); got != 200 {
		t.Errorf("half a line is %v wide, want 200", got)
	}

	// A box that is as large as its content has the room its parts are of.
	a = sized(Part(.5), Hug())
	lay(VBox(HBox(a).Hug(true)), room)
	check("inside a hugging row", a, 200, 10)

	lay(VBox(sized(Hug(), Hug()), a), geometry.Constraints{MaxWidth: 400, MaxHeight: geometry.Infinity})
	b = sized(Hug(), Part(.5))
	lay(VBox(b), geometry.Constraints{MaxWidth: 400, MaxHeight: geometry.Infinity})
	check("without an end", b, 10, 10)
}

func TestMinFontSize(t *testing.T) {
	ctx := widget.NewContext()
	lay := func(w *TextWidget, width, height float32) float32 {
		widget.LayoutChild(w, ctx, geometry.Constraints{MaxWidth: width, MaxHeight: height})
		return w.FittedFontSize()
	}
	title := Text("Waterworks").FontSize(96).MinFontSize(20).MaxLines(1)
	if got := lay(title, 2000, 200); got != 96 {
		t.Errorf("with room the size is %v, want 96", got)
	}
	got := lay(title, 300, 200)
	if got >= 96 || got <= 20 || title.Bounds().Width() > 300.5 || len(title.LayoutProblems()) > 0 {
		t.Errorf("size %v, %v wide of 300", got, title.Bounds().Width())
	}
	if full := Text("Waterworks").FontSize(got + 1).MaxLines(1); lay(full, 300, 200) != got+1 || len(full.LayoutProblems()) == 0 {
		t.Errorf("%v fits too", got+1)
	}
	if got := lay(title, 20, 200); got != 20 || len(title.LayoutProblems()) == 0 {
		t.Errorf("without room the size is %v, want 20, and a problem", got)
	}
	if got := lay(title, 2000, 200); got != 96 {
		t.Errorf("the size stays small: %v", got)
	}
	if got := lay(Text("Waterworks").FontSize(96).MinFontSize(20), 300, 900); got == 96 {
		t.Error("the word is split")
	}
	if got := lay(Text("one two three four five six").FontSize(30).MinFontSize(10), 120, 80); got == 30 {
		t.Error("lines are missing")
	}
	if got := lay(Text("one two three four").FontSize(30).MinFontSize(10), 130, 900); got != 30 {
		t.Errorf("text that can wrap got smaller: %v", got)
	}
}
