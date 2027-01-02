package screen

import (
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/offscreen"
	"github.com/trogonengine/trogon/presentation/ui/uitest"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

var updateGolden = flag.Bool("update", false, "write the golden files of the tests again")

// mirrorScreen has a row with a spacer, start padding, a column that leans
// to the start and a row whose children are justified to the end.
const mirrorScreen = `Column { width: 240; height: 120; padding: [16, 8, 4, 8]; gap: 8
	Row { id: bar; gap: 8; height: 24
		Column { id: a; width: 40; background: "#cc0000" }
		Column { id: b; width: 60; background: "#00cc00" }
		Spacer {}
		Column { id: c; width: 20; background: "#0000cc" }
	}
	Column { id: d; width: 100; height: 20; background: "#888888" }
	Row { justify: end; Column { id: e; width: 30; height: 10; background: "#cccc00" } }
	Reading { direction: leftToRight
		Row { id: kept; gap: 4
			Column { id: f; width: 10; height: 10; background: "#00cccc" }
			Column { id: g; width: 10; height: 10; background: "#cc00cc" }
		}
	}
}`

// A right-to-left screen is the mirror image of the left-to-right one, but
// for the part in a left-to-right Reading, whose children keep their order.
func TestMirroredScreen(t *testing.T) {
	ltr := load(t, Options{}, "a.screen", mirrorScreen)
	rtl := load(t, Options{Direction: widget.RightToLeft}, "a.screen", mirrorScreen)
	render := func(v *View) *offscreen.Renderer {
		r := offscreen.NewRenderer(240, 120)
		r.Render(v.Root)
		return r
	}
	a, b := render(ltr).Image(), render(rtl).Image()

	bounds := func(v *View, id string) geometry.Rect {
		return v.Widget(id).(interface{ ScreenBounds() geometry.Rect }).ScreenBounds()
	}
	// Pixels outside the kept row are mirrored.
	kept := bounds(rtl, "kept")
	keptL := bounds(ltr, "kept")
	for y := range 120 {
		for x := range 240 {
			inKept := func(r geometry.Rect, x int) bool {
				return float32(y) >= r.Min.Y && float32(y) < r.Max.Y && float32(x) >= r.Min.X && float32(x) < r.Max.X
			}
			if inKept(kept, x) || inKept(keptL, 239-x) {
				continue
			}
			if b.RGBAAt(x, y) != a.RGBAAt(239-x, y) {
				t.Fatalf("pixel %d,%d is %v, its mirror image %v", x, y, b.RGBAAt(x, y), a.RGBAAt(239-x, y))
			}
		}
	}

	var got strings.Builder
	for _, id := range []string{"bar", "a", "b", "c", "d", "e", "kept", "f", "g"} {
		l, r := bounds(ltr, id), bounds(rtl, id)
		fmt.Fprintf(&got, "%-4s ltr %v rtl %v\n", id, l, r)
	}
	const golden = "testdata/mirror.golden"
	if *updateGolden {
		if err := os.WriteFile(golden, []byte(got.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if got.String() != string(want) {
		t.Errorf("bounds\n%s\nwant\n%s", got.String(), want)
	}

	// The kept row is in the same place, in the same order, in both.
	if f, g := bounds(rtl, "f"), bounds(rtl, "g"); f.Min.X > g.Min.X || f != bounds(ltr, "f").Translate(geometry.Pt(kept.Min.X-keptL.Min.X, 0)) {
		t.Errorf("the left-to-right part was mirrored: f %v g %v", f, g)
	}
}

// Text with start alignment, and text without letters of a direction, start
// at the right of a right-to-left screen.
func TestMirroredScreenText(t *testing.T) {
	v := load(t, Options{Direction: widget.RightToLeft}, "a.screen", `Column { width: 200
		Text { text: "12:30" }
		Text { text: "Score"; align: start }
		Text { text: "Score"; align: left }
	}`)
	ctx := widget.NewContext()
	widget.LayoutChild(v.Root, ctx, geometry.Loose(geometry.Sz(200, 200)))
	canvas := &uitest.MockCanvas{}
	widget.DrawTree(v.Root, ctx, canvas)
	aligns := make([]widget.TextAlign, 0, len(canvas.StyledTexts)+len(canvas.Texts))
	for _, c := range canvas.StyledTexts {
		aligns = append(aligns, c.Style.Align)
	}
	for _, c := range canvas.Texts {
		aligns = append(aligns, c.Align)
	}
	want := []widget.TextAlign{widget.TextAlignRight, widget.TextAlignLeft, widget.TextAlignLeft}
	if !slices.Equal(aligns, want) {
		t.Errorf("aligned %v, want %v", aligns, want)
	}
}
