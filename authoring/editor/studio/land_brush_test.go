package studio

import (
	"image"
	"testing"

	"github.com/trogonengine/trogon/environment/worlds/terrain"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func TestLandscapeBrushHeights(t *testing.T) {
	e, _ := terrainStudio(t)
	addObject(t, e, "Terrain")
	e.view.focus, e.view.distance = vec{0, 2, 0}, 40
	e.redraw()
	e.editLandscape()
	choose := func(label string) { t.Helper(); e.runRow(toolRow(t, e, label)) }
	s := e.sheet
	choose("Raise or lower")
	e.sheetKey(platform.KeyZ, true) // no history, keep the brush
	choose("Height change")
	logicCheck(t, e.sheet.enter("-75"))
	dab := func(want int32) {
		t.Helper()
		e.paint(testSize)
		s.stroke(center(s.canvas), true)
		layers, err := terrain.DecodeLandscape(e.current().land.Landscape)
		logicCheck(t, err)
		if len(layers) == 0 {
			t.Fatal(s.problem)
		}
		points := layers[len(layers)-1].Points
		if points[len(points)-1].HeightCM != want {
			t.Fatal(want, points, s.problem)
		}
		e.paint(testSize)
	}
	dab(-75)
	choose("Back to layers")
	choose("Draw road")
	choose("Road height")
	logicCheck(t, e.sheet.enter("340"))
	dab(340)
	choose("Road height")
	logicCheck(t, e.sheet.enter(""))
	if toolRow(t, e, "Road height").note != "Follow ground" {
		t.Fatal("road still fixed")
	}
	choose("Back to layers")
	choose("Draw river")
	choose("Bed height")
	if e.sheet.enter("0") == nil {
		t.Fatal("dry river")
	}
	logicCheck(t, e.sheet.enter("-210"))
	dab(-210)
	e.leaveSheet()
	if e.current().land.Landscape.Len() != 0 {
		t.Fatal("cancelled terrain changed the scene")
	}
}

func TestLandscapePlantingPreview(t *testing.T) {
	e, _ := terrainStudio(t)
	addObject(t, e, "Terrain")
	e.view.focus, e.view.distance = vec{0, 2, 0}, 40
	e.redraw()
	e.editLandscape()
	choose := func(label string) { t.Helper(); e.runRow(toolRow(t, e, label)) }
	choose("Plant or clear")
	choose("Brush radius")
	logicCheck(t, e.sheet.enter("1"))
	choose("Control points")
	logicCheck(t, e.sheet.enter("0 0 0"))
	count := func() int {
		e.paint(testSize)
		view := e.viewRect(testSize)
		m, _ := e.view.terrain()
		h, _ := m.Height(0, 0)
		g := e.viewFrame(view)
		pt, ok := projectKey(g, vec{0, h, 0})
		if !ok {
			t.Fatal("point outside view")
		}
		n := 0
		e.visitVisibleSites(g, image.Rectangle{Min: axisPixel(pt), Max: axisPixel(pt).Add(image.Pt(1, 1))}, func(got axisPoint, registered bool) {
			if registered {
				t.Fatal("unexpected prop mesh")
			}
			n++
		})
		return n
	}
	if n := count(); n != 1 {
		t.Fatalf("expected one planting marker, got %d", n)
	}
	choose("Prop name")
	logicCheck(t, e.sheet.enter(""))
	if n := count(); n != 0 {
		t.Fatal("cleared site is still marked", n)
	}
}
