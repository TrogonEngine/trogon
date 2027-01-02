package radio

import (
	"testing"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

func TestColumns(t *testing.T) {
	items := make([]ItemDef, 5)
	for i := range items {
		items[i] = ItemDef{Value: string(rune('a' + i)), Label: "Label"}
	}
	g := NewGroup(Items(items...), Columns(2))
	size := g.Layout(widget.NewContext(), geometry.Loose(geometry.Sz(800, 600)))
	at := func(i int) geometry.Rect { return g.ItemAt(i).Bounds() }
	if at(2).Min.X != 0 || at(3).Min.Y != 0 || at(3).Min.X < at(0).Max.X || at(4).Min.Y != at(1).Min.Y {
		t.Errorf("the items are at %v %v %v %v %v", at(0), at(1), at(2), at(3), at(4))
	}
	if size.Width != at(3).Max.X || size.Height != at(2).Max.Y {
		t.Errorf("the group is %v", size)
	}
	if s := NewGroup(Columns(3)).Layout(widget.NewContext(), geometry.Loose(geometry.Sz(800, 600))); s != (geometry.Size{}) {
		t.Errorf("an empty one is %v", s)
	}
}
