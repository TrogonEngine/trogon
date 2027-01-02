package desk

import (
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	"github.com/trogonengine/trogon/presentation/ui/screen"
)

const menuDesign = `Column {
    gap: 20
    padding: [12, 20]
    Text {
        text: "Select a ship"
        size: 24
        when width < 600 { size: 16 }
        // Preserve my note.
    }
    Button { text: "Depart" }
    Column {
        gap: 8
        Button { text: "Later" }
    }
    Text { text: "Harbor"; size: 32 } // locked: keep this note
}
`

func TestVariationControls(t *testing.T) {
	b := setup(t, menuDesign)
	b.Select(screen.Path{0})
	b.frame()
	b.press("Protect in variations")
	i := slices.IndexFunc(b.menu, func(c Command) bool { return c.Label == nameOf("size") })
	if i < 0 {
		t.Fatal("no protection for size", b.menu)
	}
	b.menu[i].Do()
	b.Select(screen.Path{2})
	if err := b.Protect("*", true); err != nil {
		t.Fatal(err)
	}
	b.frame()
	was := b.ed.Text()
	b.press("Variations")
	if !b.compare.variants || len(b.compare.views) != 3 {
		t.Fatal("no previews")
	}
	for i, v := range b.compare.views {
		if v.ed.Err() != nil || v.picture == nil || v.ed.Size() != b.ed.Size() {
			t.Fatalf("preview %d: %v", i, v.ed.Err())
		}
		if i > 0 && v.changes != 3 {
			t.Fatal("wrong count", i, v.changes, v.ed.Text())
		}
		for _, p := range []screen.Path{{0}, {2}, {3}} {
			if v.ed.File().At(p).String() != b.ed.File().At(p).String() {
				t.Fatalf("changed protected %v: %s", p, v.ed.Text())
			}
		}
	}
	if b.ed.Text() != was {
		t.Fatal("a preview wrote the file")
	}
	v := b.compare.views[2]
	at := v.at.Center().Sub(b.compare.Bounds().Min).Add(b.compare.ScreenOrigin())
	b.click(at, 0)
	b.mouse(event.MousePress, at, 0)
	if b.Comparing() || b.ed.Text() != v.ed.Text() {
		t.Fatalf("choosing Spacious got %s, want %s", b.ed.Text(), v.ed.Text())
	}
	if !strings.Contains(b.ed.Text(), "padding: [15, 25]") || !strings.Contains(b.ed.Text(), "gap: 25") || !strings.Contains(b.ed.Text(), "size: large") {
		t.Fatal(b.ed.Text())
	}
	b.undone(was)
}

func TestVariationRebuildsAndCancels(t *testing.T) {
	b := setup(t, menuDesign)
	b.ToggleVariations()
	b.frame()
	if !strings.Contains(b.compare.views[1].ed.Text(), "size: 12.75") {
		t.Fatal("responsive value left unchanged", b.compare.views[1].ed.Text())
	}
	b.ed.SetSize(geometry.Sz(400, 800))
	b.frame()
	if b.compare.views[2].ed.Size() != b.ed.Size() {
		t.Fatal("stale size")
	}
	b.Select(screen.Path{})
	if err := b.Protect("*", true); err != nil {
		t.Fatal(err)
	}
	if err := b.applyVariation(2); err == nil {
		t.Fatal("accepted stale preview")
	}
	b.frame()
	if b.compare.views[2].changes != 0 {
		t.Fatal("protected root")
	}
	before := b.ed.Text()
	if err := b.applyVariation(0); err != nil || b.Comparing() || b.ed.Text() != before {
		t.Fatal("cancel", err)
	}
	b = setup(t, before)
	b.Select(screen.Path{})
	if err := b.Protect("*", false); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(b.ed.Text(), protection) || !strings.Contains(b.ed.Text(), "Preserve my note.") {
		t.Fatal(b.ed.Text())
	}
	b.ToggleVariations()
	b.ToggleCompare()
	b.frame()
	if b.compare.variants || b.compare.views[0].ed.Size() != shapes[0].size {
		t.Fatal("switch to size comparison")
	}
}
