package game

import (
	"testing"
	"testing/fstest"

	"github.com/trogonengine/trogon/presentation/ui/geometry"
)

// Text fields and dropdowns have the colors and corners of the style.
func TestFields(t *testing.T) {
	w := start(t)
	w.o.Files = Files(fstest.MapFS{"fields.screen": {Data: []byte(`Column {
    style: panel
    anchor: center
    width: 300
    align: stretch
    TextField { id: name; placeholder: "Name" }
    TextField { id: none; placeholder: "Off"; enabled: false }
    Dropdown { id: level; items: ["Easy", "Normal", "Hard"]; selected: 1 }
    Dropdown { id: empty; items: ["One"]; placeholder: "Choose"; selected: -1 }
}`)}})
	if err := w.Open("fields"); err != nil {
		t.Fatal(err)
	}
	edge := func(id string) geometry.Point {
		b, ok := w.Screen("fields").View().Widget(id).(interface{ ScreenBounds() geometry.Rect })
		if !ok {
			t.Fatalf("there is no %s", id)
		}
		r := b.ScreenBounds()
		return geometry.Pt(r.Min.X+1, r.Center().Y)
	}
	for _, id := range []string{"name", "level"} {
		w.Focus(id)
		img, _ := w.Image()
		for _, other := range []string{"name", "level", "empty", "none"} {
			if is(img, edge(other), amber) != (other == id) {
				at := edge(other)
				t.Errorf("with the focus on %s, the edge of %s is %v", id, other, img.RGBAAt(int(at.X), int(at.Y)))
			}
		}
	}
	w.Focus("name")
	for _, r := range "Ada" {
		w.Type(r)
	}
	w.Image()
	w.shot(t, "fields")

	w.Focus("level")
	w.tap(Accept)
	img, _ := w.Image()
	found := 0
	for i := 0; i < len(img.Pix); i += 4 {
		if is(img, geometry.Pt(float32(i/4%img.Rect.Dx()), float32(i/4/img.Rect.Dx())), amber) {
			found++
		}
	}
	if found < 3000 { // a line of the list, and not only a frame
		t.Errorf("the open list has %d pixels of the focus", found)
	}
	w.shot(t, "list")
}

func TestOn(t *testing.T) {
	for name, s := range Styles() {
		p := s.Skin()
		if p.On(p.Ink) != p.Ground || p.On(p.Ground) != p.Ink {
			t.Errorf("%s: texts have the color of what they stand on", name)
		}
	}
}
