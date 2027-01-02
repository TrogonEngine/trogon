package designer

import (
	"slices"
	"testing"
	"testing/fstest"
	"time"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// The editor offers a widget that the program draws, and shows it moving,
// without the values of the program.
func TestDrawnWidget(t *testing.T) {
	lib := screen.NewLibrary()
	lib.Register(screen.Type{
		Name: "Radar", Example: `Radar { range: 20 }`, Props: []screen.Prop{{Name: "range", Kind: screen.KindNumber, Live: true}},
		Size: func(*screen.Args) geometry.Size { return geometry.Sz(30, 30) },
		Draw: func(p *screen.Painting) {
			p.Time()
			p.Canvas.DrawRect(p.Bounds, widget.RGBA(p.Number("range", 0)*2, 0, 0, 1)) // a value without a program is 0.5
		},
	})
	e, err := Open("a.screen", screen.Options{Library: lib, Files: fstest.MapFS{"a.screen": {Data: []byte(`Stack { Radar { range: player.range } }`)}}})
	if err != nil {
		t.Fatal(err)
	}
	if i := slices.IndexFunc(e.Items(), func(i Item) bool { return i.Name == "Radar" }); i < 0 || e.Items()[i].Text != `Radar { range: 20 }` {
		t.Error("the editor does not offer it")
	}
	img, animated := e.PictureAt(1, time.Now())
	if e.Err() != nil || img == nil || !animated || img.RGBAAt(15, 15).R != 255 {
		t.Errorf("animated %v: %v", animated, e.Err())
	}
}
