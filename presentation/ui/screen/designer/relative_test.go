package designer

import (
	"slices"
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/screen"
)

func TestRelativeInspector(t *testing.T) {
	e := open(t, `Relative { Column { id: panel }; Column { id: badge }; Column {} }`)
	e.Select(e.File().Root.Kids()[1])
	_, groups := e.inspectorGroups(e.Selected())
	if len(groups[0]) != 4 || !slices.Equal(groups[0][0].Choices, []string{"panel"}) || len(groups[2]) != 2 {
		t.Fatal(groups)
	}
	for _, key := range []string{"xTarget", "yTarget"} {
		if err := e.Set(key, screen.Value{Kind: screen.Name, Text: "panel"}); err != nil {
			t.Fatal(err)
		}
	}
	before := e.Text()
	v, err := readValue(screen.KindSides, "8, 6, 10, 12")
	if err != nil {
		t.Fatal(err)
	}
	if err = e.Set("margin", v); err != nil {
		t.Fatal(err)
	}
	e.Undo()
	if e.Text() != before {
		t.Fatal("undo lost a link", e.Text())
	}
	if err = e.Set("xTarget", screen.Value{Kind: screen.Name, Text: "badge"}); err == nil || e.Text() != before {
		t.Fatal("accepted self reference")
	}
}

func TestStructureCaptions(t *testing.T) {
	file, err := screen.Parse("art.screen", `Column { Image { source: "art/items/rope.png" }; Text { text: "Rope" } }`)
	if err != nil {
		t.Fatal(err)
	}
	if got := structureLabel(file.Root); got != "Column  Rope" {
		t.Fatal(got)
	}
	if got := structureLabel(file.Root.Kids()[0]); got != "Image  rope.png" {
		t.Fatal(got)
	}
}
