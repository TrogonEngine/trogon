package studio

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// saveLayer keeps the painted interface for review with STUDIO_PICTURES.
func saveLayer(t *testing.T, e *studio, name string) {
	t.Helper()
	dir := os.Getenv("STUDIO_PICTURES")
	if dir == "" {
		return
	}
	f, err := os.Create(filepath.Join(dir, name))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, e.layer); err != nil {
		t.Fatal(err)
	}
}

func TestImpostorControls(t *testing.T) {
	e, _ := fieldStudio(t)
	id := e.current().id
	e.execute(platform.KeyI, true) // back to the inspector
	size := image.Pt(960, 600)
	click := func(field string) {
		t.Helper()
		e.parts.top = 0
		for more := true; more; more = e.rollParts(1) {
			e.paint(size)
			for _, b := range e.buttons {
				if b.field == field {
					if !b.bounds.In(e.layer.Rect) {
						t.Fatal("control out of bounds", b.field, b.bounds)
					}
					e.hit(center(b.bounds), size, false)
					return
				}
			}
		}
		t.Fatal("missing control", field)
	}
	proxy := func() float32 {
		t.Helper()
		if err := e.view.sync(&e.session); err != nil {
			t.Fatal(err)
		}
		st, _ := world.StoreOf(e.view.w)
		if c, ok := st.Get(e.view.cubes[e.selected], gfx.SceneImpostorComponentID).(*gfx.SceneImpostor); ok {
			return c.Distance
		}
		return 0
	}
	click("impostor/make")
	at := e.current().impostor
	if at < 5 || proxy() != at {
		t.Fatalf("made at %v, the view has %v: %s", at, proxy(), e.status)
	}
	click("impostor/farther")
	if now := e.current().impostor; now <= at || proxy() != now {
		t.Fatalf("moved from %v to %v, the view has %v", at, now, proxy())
	}
	e.paint(size)
	saveLayer(t, e, "impostor.png")
	click("impostor/nearer")
	if now := e.current().impostor; now != at {
		t.Fatalf("moved back to %v, not %v", now, at)
	}
	click("impostor/remove")
	if e.current().impostor != 0 || proxy() != 0 {
		t.Fatal("the impostor stayed")
	}
	if err := e.scene.Document.Undo(); err != nil {
		t.Fatal(err)
	}
	e.refresh(id)
	if e.current().impostor != at || proxy() != at {
		t.Fatal("undo did not bring the impostor back")
	}
}

func TestImpostorSteps(t *testing.T) {
	for _, c := range []struct{ from, down, up float32 }{{5, 5, 10}, {37, 35, 40}, {40, 35, 45}, {100, 95, 125}, {1000, 975, 1100}, {300, 275, 325}} {
		if down, up := impostorStep(c.from, false), impostorStep(c.from, true); down != c.down || up != c.up {
			t.Errorf("%v steps to %v and %v, want %v and %v", c.from, down, up, c.down, c.up)
		}
	}
	d := float32(5)
	for range 60 {
		d = impostorStep(d, true)
	}
	for range 200 {
		d = impostorStep(d, false)
	}
	if d != 5 {
		t.Error("does not come back to 5:", d)
	}
}

func TestThinFilmControls(t *testing.T) {
	e, click, id := surfacePanel(t)
	click("film")
	o := e.surfaceEditor.doc.Values().Optics
	if o.Film != 1 || o.FilmIOR != 1.3 || o.FilmThickness != 400 {
		t.Fatalf("%+v", o)
	}
	click("film-strength/0")
	click("film-thickness/1")
	click("film-ior/1")
	if o = e.surfaceEditor.doc.Values().Optics; o.Film != .9 || o.FilmIOR != 1.35 || o.FilmThickness != 425 {
		t.Fatalf("%+v %s", o, e.surfaceEditor.message)
	}
	click("add") // the panel is at its longest with a node
	e.paint(image.Pt(960, 600))
	saveLayer(t, e, "film.png")
	click("film-ior/0")
	click("undo")
	click("save")
	click("close")
	e.openSurface(id)
	if got := e.surfaceEditor.doc.Values().Optics; got != o {
		t.Fatalf("saved %+v, want %+v", got, o)
	}
	click("film")
	if o = e.surfaceEditor.doc.Values().Optics; o.Film != 0 || o.FilmThickness != 0 {
		t.Fatalf("%+v", o)
	}
}
