package studio

import (
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/panels/browser"
	"github.com/trogonengine/trogon/content/assets/bake/glbtest"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

const testMaterial = `{"schema_version": 1, "base_color": [1, 0.8, 0.2, 1]}`

// placeStudio has a crate and a material in its assets folder, and the panel
// open.
func placeStudio(t *testing.T) (*studio, *core.App) {
	t.Helper()
	s, a := libraryStudio(t, map[string][]byte{"crate.glb": glbtest.Cube(), "gold.material": []byte(testMaterial)})
	until(t, s, a, "models", func() bool { return len(s.library.models) > 0 })
	s.toggleAssets()
	idle := func() bool {
		s.pollAssetPanel()
		return s.assetPanel.done == nil && !s.assetPanel.outdated
	}
	until(t, s, a, "scan", idle)
	if it, ok := s.assetPanel.item("assets/gold.material"); ok && it.ID.IsZero() {
		s.assetsChanged()
		until(t, s, a, "GUID", idle)
	}
	return s, a
}

func tile(t *testing.T, s *studio, file string) image.Point {
	t.Helper()
	s.paint(testSize)
	for _, b := range s.buttons {
		if b.field == "assets/file/"+file {
			return center(b.bounds)
		}
	}
	t.Fatal("no tile of ", file)
	return image.Point{}
}

// addCube adds a cube of 1 m that stands on the floor at p.
func addCube(t *testing.T, s *studio, p vec) node {
	t.Helper()
	s.view.focus = p
	addObject(t, s, "Cube")
	return s.current()
}

func TestDragModelIntoTheView(t *testing.T) {
	s, a := placeStudio(t)
	cube := addCube(t, s, vec{4, 0, 2})
	s.view.focus = cube.pose.Position
	s.redraw()
	doc := s.scene.Document
	r := s.viewRect(testSize)
	before, revision := len(s.nodes), doc.Revision()

	from := tile(t, s, "assets/crate.glb")
	s.hit(from, testSize, false)
	s.dragTo(from.Add(image.Pt(2, 0)), testSize)
	if d := s.assetDrag(); d == nil || d.moved {
		t.Fatal("a click already drags")
	}
	// Over the panel it goes nowhere.
	s.dragTo(from.Add(image.Pt(20, 0)), testSize)
	if d := s.assetDrag(); !d.moved || d.why == nil {
		t.Fatal("it can be dropped on the panel")
	}
	until(t, s, a, "the box of the model", func() bool { return s.assetDrag().model != nil })
	m := s.assetDrag().model
	if d := m.hi.Sub(m.lo); d.Len() < .1 {
		t.Fatal("size", m.lo, m.hi)
	}
	// Over the cube it stands on the cube, or against its side.
	s.dragTo(center(r), testSize)
	d := s.assetDrag()
	if d.why != nil || d.to.object != cube.id {
		t.Fatal(d.why, d.to)
	}
	s.paint(testSize)
	// On the floor beside it, it stands on the floor.
	pt := image.Pt(r.Min.X+r.Dx()/5, r.Max.Y-40)
	s.dragTo(pt, testSize)
	if d.why != nil || d.to.object != (uuid.UUID{}) {
		t.Fatal(d.why, d.to)
	}
	want := s.seat(d.to, m.lo, m.hi)
	if math.Abs(float64(want[1]+m.lo[1]-floorLevel)) > 1e-4 {
		t.Fatal("not on the floor", want, m.lo)
	}
	if doc.Revision() != revision {
		t.Fatal("dragging changed the scene")
	}
	s.release()
	if len(s.nodes) <= before || doc.Revision() != revision+1 || s.current().name != "crate" || s.current().pose.Position != want {
		t.Fatal("placed", s.current(), want, s.status)
	}
	s.execute(platform.KeyZ, true)
	if len(s.nodes) != before {
		t.Fatal("one undo must take it away", len(s.nodes), before)
	}

	// Escape lets go of it.
	s.hit(from, testSize, false)
	s.dragTo(pt, testSize)
	s.execute(platform.KeyEscape, false)
	if s.drag != nil || len(s.nodes) != before {
		t.Fatal("Escape", s.status)
	}
	// The 2D view cannot take a model, and says so.
	s.execute(keyFlat, false)
	s.hit(tile(t, s, "assets/crate.glb"), testSize, false)
	s.dragTo(pt, testSize)
	s.release()
	if len(s.nodes) != before || !strings.Contains(s.status, "3D") {
		t.Fatal(s.status)
	}
	until(t, s, a, "end of the loads", func() bool { return !strings.Contains(strings.Join(s.library.group.Running(), " "), "drag") })
}

func TestSeat(t *testing.T) {
	s, _ := placeStudio(t)
	lo, hi := vec{-1, -.5, -1}, vec{1, 1.5, 1}
	if at := s.seat(spot{at: vec{3, 2, 1}, normal: vec{0, 1, 0}, object: uuid.New()}, lo, hi); at[1]+lo[1] != 2 {
		t.Fatal("on top", at)
	}
	if at := s.seat(spot{at: vec{3, 2, 1}, normal: vec{1, 0, 0}}, lo, hi); at[0]+lo[0] != 3 || at[1]+(lo[1]+hi[1])/2 != 2 {
		t.Fatal("against the right side", at)
	}
	if at := s.seat(spot{at: vec{3, 2, 1}, normal: vec{0, 0, -1}}, lo, hi); at[2]+hi[2] != 1 {
		t.Fatal("against the back", at)
	}
}

func TestApplyMaterial(t *testing.T) {
	s, _ := placeStudio(t)
	one, two := addCube(t, s, vec{4, 0, 2}), addCube(t, s, vec{8, 0, 2})
	gold, ok := s.assetPanel.item("assets/gold.material")
	if !ok || gold.ID.IsZero() {
		t.Fatal(gold)
	}
	worn := func(id uuid.UUID) uuid.UUID { n, _ := s.find(id); return n.mesh.Material }
	doc := s.scene.Document
	click := func(field string) {
		t.Helper()
		s.paint(testSize)
		for _, b := range s.buttons {
			if b.field == field {
				s.hit(center(b.bounds), testSize, false)
				s.release()
				return
			}
		}
		t.Fatal("no ", field)
	}
	s.assetPanel.show(gold.Path)
	// Both at once are one step.
	s.pick(s.at(one.id), false)
	s.pick(s.at(two.id), true)
	revision := doc.Revision()
	click("assets/use")
	if worn(one.id) != gold.ID.UUID() || worn(two.id) != gold.ID.UUID() || doc.Revision() != revision+1 {
		t.Fatal(s.status)
	}
	click("assets/use")
	if doc.Revision() != revision+1 {
		t.Fatal("applying it again is another step")
	}
	s.execute(platform.KeyZ, true)
	if worn(one.id) == gold.ID.UUID() || worn(two.id) == gold.ID.UUID() {
		t.Fatal("undo")
	}
	// Nothing selected, and something without a mesh.
	s.selected, s.group = -1, nil
	click("assets/use")
	if !strings.Contains(s.status, "elect an object") {
		t.Fatal(s.status)
	}
	addObject(t, s, "Point light")
	revision = doc.Revision()
	click("assets/use")
	if !strings.Contains(s.status, "mesh") || doc.Revision() != revision {
		t.Fatal(s.status)
	}
	// Dragged onto an object that is not selected, it goes to that one.
	s.view.focus = one.pose.Position
	s.redraw()
	s.hit(tile(t, s, gold.Path), testSize, false)
	s.dragTo(center(s.viewRect(testSize)), testSize)
	s.paint(testSize)
	s.release()
	if worn(one.id) != gold.ID.UUID() || worn(two.id) == gold.ID.UUID() || doc.Revision() != revision+1 {
		t.Fatal(s.status)
	}
}

// Files dropped on the view are imported and stand where they were dropped.
func TestDropIntoTheView(t *testing.T) {
	s, a := placeStudio(t)
	s.closeAssets()
	dir := t.TempDir()
	var paths []string
	for _, name := range []string{"barrel.glb", "box.glb"} {
		paths = append(paths, filepath.Join(dir, name))
		if err := os.WriteFile(paths[len(paths)-1], glbtest.Cube(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r := s.viewRect(testSize)
	pt := image.Pt(r.Min.X+r.Dx()/3, r.Max.Y-60)
	want, err := s.spotAt(pt)
	if err != nil {
		t.Fatal(err)
	}
	before, revision := len(s.nodes), s.scene.Document.Revision()
	s.dropFiles(paths, pt, true)
	until(t, s, a, "placed files", func() bool {
		s.importDropped()
		s.pollAssetPanel()
		if s.assetPanel != nil && (s.assetPanel.problem || s.assetPanel.report != nil) {
			t.Fatal(s.assetPanel.note, s.assetPanel.report)
		}
		if s.failed != "" {
			t.Fatal(s.failed)
		}
		return len(s.nodes) > before
	})
	if s.scene.Document.Revision() != revision+1 || len(s.selection()) != 2 {
		t.Fatal(s.status, s.selection())
	}
	n, ok := s.find(s.selection()[0])
	if !ok || n.name != "barrel" || math.Abs(float64(n.pose.Position[0]-want.at[0])) > .51 || math.Abs(float64(n.pose.Position[2]-want.at[2])) > .51 {
		t.Fatal(n, want.at)
	}
	s.execute(platform.KeyZ, true)
	if len(s.nodes) != before {
		t.Fatal("undo left", len(s.nodes)-before)
	}
	if _, err := os.Stat(filepath.Join(s.root, "assets/box.glb.meta")); err != nil {
		t.Fatal(err)
	}
}

func TestOnlyAssetsGoIntoScenes(t *testing.T) {
	s, _ := placeStudio(t)
	if err := s.applyMaterial(browser.Item{Path: "elsewhere/gold.material"}, []uuid.UUID{uuid.New()}); err == nil || !strings.Contains(err.Error(), "assets/") {
		t.Fatal(err)
	}
}

func TestCamera(t *testing.T) {
	s, _ := libraryStudio(t, nil)
	s.view.focus, s.view.yaw, s.view.pitch, s.view.distance = vec{1, 2, 3}, .7, .3, 6
	eye, turn := s.view.stand(), s.view.rotation()
	before, revision := len(s.nodes), s.scene.Document.Revision()
	addObject(t, s, "Camera")
	n, c, _, ok := s.selectedCamera()
	if !ok || n.pose.Position != eye || !n.pose.Rotation.ApproxEqualThreshold(turn, 1e-5) || c.FovY != s.view.angle() || s.scene.Document.Revision() != revision+1 {
		t.Fatal(n, c, s.status)
	}
	if !strings.Contains(s.status, "The game") {
		t.Fatal("not a word about the game", s.status)
	}
	look := func() button {
		s.paint(testSize)
		for _, b := range s.buttons {
			if b.field == "camera/look" {
				return b
			}
		}
		return button{}
	}
	b := look()
	if !b.bounds.In(s.viewRect(testSize)) || !strings.Contains(b.tip, "the one the game makes") || !s.shot.stale {
		t.Fatal("no picture", b)
	}
	s.view.yaw, s.view.pitch, s.view.focus = 2, 1, vec{}
	s.hit(center(b.bounds), testSize, false)
	if s.view.stand().Sub(eye).Len() > 1e-3 || s.view.forward().Sub(turn.Rotate(vec{0, 0, -1})).Len() > 1e-3 {
		t.Fatal("not through the camera", s.view.stand(), eye)
	}
	addObject(t, s, "Camera")
	if b := look(); !strings.Contains(b.tip, "2 cameras") {
		t.Fatal(b.tip)
	}
	s.execute(platform.KeyZ, true)
	s.execute(platform.KeyZ, true)
	if len(s.nodes) != before || look().field != "" {
		t.Fatal("undo", len(s.nodes), before)
	}
	if s.shot.size != (image.Point{}) || s.shot.due(s.shot.last.Add(1e12)) {
		t.Fatal("a picture nobody sees is still drawn")
	}
}

func TestSearchAddMenu(t *testing.T) {
	s, _ := libraryStudio(t, nil)
	c := findCommand(s.commandList(), "add.open")
	if c.key.String() != "Shift+A" {
		t.Fatal(c.key)
	}
	s.runCommand(c)
	s.bodyText('A') // of the shortcut
	for _, r := range "lamp" {
		s.execute(platform.KeyL, false)
		s.bodyText(r)
	}
	s.paint(testSize)
	var rows []string
	for _, b := range s.buttons {
		if name, ok := strings.CutPrefix(b.field, "menu/item/"); ok {
			rows = append(rows, name)
		}
	}
	if strings.Join(rows, " ") != "Point light Spot light" {
		t.Fatal(rows)
	}
	s.execute(platform.KeyDown, false)
	s.execute(platform.KeyEnter, false)
	if s.menu != nil || s.what(s.current()) != "Spot light" {
		t.Fatal(s.status)
	}
	// The word for a new object without parts is the same everywhere.
	s.execute(platform.KeyN, true)
	if n := s.current(); !strings.HasPrefix(n.name, "Empty") || s.what(n) != "Empty" || !strings.Contains(s.status, "empty") {
		t.Fatal(n.name, s.status)
	}
}

// The assets and the output have one place under the view.
func TestBottomPanelsTakeTurns(t *testing.T) {
	s, _ := libraryStudio(t, nil)
	s.paint(testSize)
	whole := s.viewRect(testSize)
	s.openOutput(logTab)
	s.toggleAssets()
	s.paint(testSize)
	if !s.assetsShown() || s.outputShown() {
		t.Fatal("both or neither show", s.status)
	}
	s.openOutput(problemsTab)
	s.paint(testSize)
	if s.assetsShown() || !s.outputShown() || s.out.tab != problemsTab {
		t.Fatal("the problems did not take the place")
	}
	s.openOutput(problemsTab)
	if s.viewRect(testSize) != whole {
		t.Fatal("the view did not get its room back")
	}
}
