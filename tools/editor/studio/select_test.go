package studio

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

// A cubeAt is one cube of a test scene, with half its size in metres.
type cubeAt struct {
	at, half vec
	parent   int
}

func cubesJSON(first int, cubes ...cubeAt) string {
	var out []string
	for i, c := range cubes {
		parent := ""
		if c.parent > 0 {
			parent = fmt.Sprintf(`"world.parent":{"entity":"%s"},`, worldtest.ID(c.parent))
		}
		out = append(out, fmt.Sprintf(`{"id":"%s","components":{%s"world.name":{"text":"Box %d"},"gfx.mesh_instance":{"mesh":"%s"},"world.transform":{"position":[%g,%g,%g],"scale":[%g,%g,%g]}}}`,
			worldtest.ID(first+i), parent, first+i, cubeMesh, c.at[0], c.at[1], c.at[2], 2*c.half[0], 2*c.half[1], 2*c.half[2]))
	}
	return `{"schema_version":1,"entities":[` + strings.Join(out, ",") + `]}`
}

// cubeStudio opens a scene of cubes. No mesh is loaded in a test, so each one
// has the box of its scale.
func cubeStudio(t *testing.T, cubes ...cubeAt) *studio {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "marker.scene"), []byte(cubesJSON(1, cubes...)), 0600); err != nil {
		t.Fatal(err)
	}
	copyFile(t, "../examples/minimal/scenes/marker.scene.meta", filepath.Join(root, "marker.scene.meta"))
	s, err := screenStudio(t, root, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	s.view.focus, s.view.yaw, s.view.distance = vec{}, 0, 12
	s.redraw()
	s.paint(testSize)
	return s
}

func at(s *studio, p vec) image.Point { return screenOf(&s.view, s.viewRect(testSize), p) }

func clickAt(s *studio, pt image.Point, ctrl bool) {
	s.paint(testSize)
	s.hit(pt, testSize, ctrl)
	s.release()
	s.paint(testSize)
}

func isCurrent(t *testing.T, s *studio, id int) {
	t.Helper()
	if s.current().id != worldtest.ID(id) {
		t.Fatalf("selected %q, want %d (%s)", s.current().name, id, s.status)
	}
}

func steps(t *testing.T, s *studio) int {
	t.Helper()
	n, _, err := s.scene.Document.JournalStatus()
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestSelectNothing(t *testing.T) {
	s := cubeStudio(t, cubeAt{half: vec{.5, .5, .5}}, cubeAt{at: vec{3, 0, 0}, half: vec{.5, .5, .5}})
	doc := s.scene.Document
	empty := at(s, vec{-3, 2, 0})
	clickAt(s, at(s, vec{3, 0, 0}), false)
	isCurrent(t, s, 2)
	clickAt(s, empty, true)
	isCurrent(t, s, 2) // Ctrl adds nothing, and takes nothing away
	clickAt(s, empty, false)
	if !s.none() || s.selection() != nil || len(s.view.outlines) != 0 {
		t.Fatal("still selected", s.current().name)
	}
	if _, ok := s.gizmoFrame(testSize); ok {
		t.Fatal("handles without an object")
	}
	revision := doc.Revision()
	press := func(key platform.Key, ctrl bool) {
		t.Helper()
		s.execute(key, ctrl)
		s.paint(testSize)
		if !s.none() {
			t.Fatal("something got selected by", key, ctrl)
		}
		if doc.Revision() != revision {
			t.Fatal("the scene changed by", key, ctrl)
		}
	}
	for _, key := range []platform.Key{platform.KeyDelete, platform.KeyD, platform.KeyC, platform.KeyX, platform.KeyV, platform.KeyI, platform.KeyL, platform.KeyB} {
		press(key, true)
	}
	focus := s.view.focus
	for _, key := range []platform.Key{platform.KeyDelete, platform.KeyLeft, platform.KeyPageUp, platform.KeyF, platform.KeyG, platform.KeyR, platform.KeyS, platform.KeyL,
		keyDrop, platform.KeyLeftBracket, platform.KeyEscape, platform.KeyEnter} {
		press(key, false)
	}
	if s.view.focus != focus {
		t.Fatal("F went somewhere without an object")
	}
	press(platform.KeyV, false)
	press(platform.KeyV, false)
	s.execute(keyPlay, false)
	s.advance(2)
	s.paint(testSize)
	for _, key := range []platform.Key{platform.KeyLeft, platform.KeyDelete} {
		s.execute(key, false)
	}
	s.execute(keyPlay, false)
	s.paint(testSize)
	if s.play != nil || !s.none() || doc.Revision() != revision {
		t.Fatal("Play without a selection", s.status)
	}
	if tree := s.objectTree(); slices.ContainsFunc(tree, func(o AccessibleObject) bool { return o.Selected }) {
		t.Fatal("the tree shows a selection")
	}

	// The keyboard gets back into the scene.
	s.execute(platform.KeyTab, false)
	if s.selected != 0 {
		t.Fatal("Tab", s.selected)
	}
	for _, back := range []struct {
		shift bool
		want  int
	}{{false, 0}, {true, 1}} {
		s.selectNone()
		s.access.browsing = true
		s.browseKey(platform.KeyTab, back.shift)
		if s.selected != back.want {
			t.Fatal("browsing", s.selected, back.want)
		}
		s.leaveControls()
	}
}

func TestClickReachesBehind(t *testing.T) {
	half := vec{.5, .5, .5}
	s := cubeStudio(t, cubeAt{at: vec{0, 0, 2}, half: half}, cubeAt{half: half}, cubeAt{at: vec{0, 0, -2}, half: half}, cubeAt{at: vec{4, 0, 0}, half: half})
	s.view.pitch = .02
	s.redraw()
	revision := s.scene.Document.Revision()
	pt := at(s, vec{})
	for i, want := range []int{1, 2, 3, 1, 2} {
		clickAt(s, pt.Add(image.Pt(i%2, 0)), false)
		isCurrent(t, s, want)
	}
	if s.scene.Document.Revision() != revision {
		t.Fatal("clicks moved something")
	}
	// A drag there moves the one that was reached, not the one in front.
	s.hit(pt, testSize, false)
	s.dragTo(pt.Add(image.Pt(90, 0)), testSize)
	s.release()
	isCurrent(t, s, 2)
	if n := s.current(); n.local[0] <= 0 {
		t.Fatal("not dragged", n.local, s.status)
	}
	s.execute(platform.KeyZ, true)
	// Another place starts from the front again.
	clickAt(s, pt, false)
	isCurrent(t, s, 1)
	clickAt(s, at(s, vec{4, 0, 0}), false)
	isCurrent(t, s, 4)
	clickAt(s, pt, false)
	isCurrent(t, s, 1)
	s.view.yaw += .001
	clickAt(s, pt, false)
	isCurrent(t, s, 1)
}

// The window picks from the ID pass, which must leave out what was reached.
func TestClickBehindPixels(t *testing.T) {
	half := vec{.5, .5, .5}
	s := cubeStudio(t, cubeAt{at: vec{0, 0, 2}, half: half}, cubeAt{half: half})
	s.view.pitch = .02
	s.redraw()
	pt := at(s, vec{})
	clickAt(s, pt, false)
	isCurrent(t, s, 1)
	s.queuePick(pt, pt, testSize, false)
	q := s.pendingPick
	q.skip = []uuid.UUID{s.current().id}
	s.applyPick(q, pickProxy(s, s.at(worldtest.ID(2))), true, nil)
	isCurrent(t, s, 2)
	s.queuePick(pt, pt, testSize, false)
	q = s.pendingPick
	q.skip = []uuid.UUID{worldtest.ID(1), worldtest.ID(2)}
	s.applyPick(q, uuid.UUID{}, true, nil)
	isCurrent(t, s, 1)
	if s.drag != nil {
		t.Fatal("a click behind must not start a drag")
	}
}

func TestBoxSelect(t *testing.T) {
	half := vec{.5, .5, .5}
	s := cubeStudio(t, cubeAt{at: vec{-3, 0, 0}, half: half}, cubeAt{half: half}, cubeAt{at: vec{3, 0, 0}, half: half})
	drag := func(from, to image.Point, ctrl bool) {
		t.Helper()
		s.paint(testSize)
		s.hit(from, testSize, ctrl)
		if s.drag == nil || s.drag.box == nil {
			t.Fatal("no box", s.status)
		}
		s.dragTo(from.Add(to).Div(2), testSize)
		s.dragTo(to, testSize)
		s.paint(testSize)
	}
	want := func(ids ...int) {
		t.Helper()
		got := s.selection()
		if len(got) != len(ids) {
			t.Fatal("selected", len(got), "want", ids, s.status)
		}
		for _, id := range ids {
			if !slices.Contains(got, uuid.UUID(worldtest.ID(id))) {
				t.Fatal("missing", id, s.status)
			}
		}
	}
	revision := s.scene.Document.Revision()

	// It only has to touch, in either direction.
	drag(at(s, vec{1.5, 1.5, 0}), at(s, vec{-2.7, .2, 0}), false)
	s.release()
	want(1, 2)
	drag(at(s, vec{1.5, 1.5, 0}), at(s, vec{3, 0, 0}), true)
	s.release()
	want(1, 2, 3)
	drag(at(s, vec{1.5, 1.5, 0}), at(s, vec{3, 0, 0}), false)
	s.execute(platform.KeyEscape, false)
	s.release()
	want(1, 2, 3)
	drag(at(s, vec{1.5, 1.5, 0}), at(s, vec{1.6, 2, 0}), true)
	s.release()
	want(1, 2, 3)
	drag(at(s, vec{1.5, 1.5, 0}), at(s, vec{1.6, 2, 0}), false)
	s.release()
	want()
	if s.scene.Document.Revision() != revision {
		t.Fatal("selecting changed the scene")
	}

	// A box inside one face touches it; a box around the camera does not count.
	touch := s.touches(s.viewRect(testSize), image.Rectangle{Min: at(s, vec{}), Max: at(s, vec{}).Add(image.Pt(2, 2))})
	for i := range s.nodes {
		if touch(i) != (s.nodes[i].id == worldtest.ID(2)) {
			t.Fatal("inside a face", i)
		}
	}
	sky := s.at(worldtest.ID(2))
	s.nodes[sky].pose.Scale = vec{80, 80, 80}
	if touch(sky) {
		t.Fatal("a box around the camera")
	}
}

func TestClipboard(t *testing.T) {
	root := sampleProject(t)
	if err := os.CopyFS(root, os.DirFS("../panels/character/testdata")); err != nil {
		t.Fatal(err)
	}
	half := vec{.5, .5, .5}
	for name, data := range map[string]string{
		"a.scene": cubesJSON(1, cubeAt{at: vec{2, 0, 0}, half: vec{1, 1, 1}}, cubeAt{at: vec{0, 2, 0}, half: half, parent: 1}, cubeAt{at: vec{0, 1, 0}, half: half, parent: 2}),
		"b.scene": cubesJSON(20, cubeAt{at: vec{-4, 0, 0}, half: half}),
	} {
		if err := os.WriteFile(filepath.Join(root, "scenes", name), []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		meta := fmt.Sprintf(`{"schema_version":1,"guid":"%s","importer":"world.scene"}`, uuid.NewV4())
		if err := os.WriteFile(filepath.Join(root, "scenes", name+".meta"), []byte(meta), 0600); err != nil {
			t.Fatal(err)
		}
	}
	e := settingsProject(t, root, "scenes/a.scene,scenes/b.scene", DefaultSettings())
	e.view.focus = vec{}
	e.pick(e.at(worldtest.ID(1)), false)
	e.paint(testSize)
	before := steps(t, e)
	start, _ := e.scene.Document.Snapshot()

	e.execute(platform.KeyV, true)
	if e.flat || len(e.nodes) != 3 || e.status != "copy an object first" {
		t.Fatal("paste of nothing", e.status)
	}
	e.execute(platform.KeyC, true)
	e.execute(platform.KeyV, true)
	copied := e.current()
	if len(e.nodes) != 6 || steps(t, e) != before+1 || copied.id == worldtest.ID(1) || copied.name == "Box 1" {
		t.Fatal("paste", len(e.nodes), copied.name, e.status)
	}
	// The children follow the copy, and nothing is on top of something else.
	children := func(of uuid.UUID) (out []node) {
		for _, n := range e.nodes {
			if n.parent == of {
				out = append(out, n)
			}
		}
		return out
	}
	kids := children(copied.id)
	if len(kids) != 1 || len(children(kids[0].id)) != 1 || kids[0].local != (vec{0, 2, 0}) {
		t.Fatal("children", kids)
	}
	if old, _ := e.find(worldtest.ID(1)); old.pose.Position.Sub(copied.pose.Position).Len() < .5 || copied.pose.Position[1] != 0 {
		t.Fatal("place", copied.pose.Position)
	}
	e.execute(platform.KeyZ, true)
	if now, _ := e.scene.Document.Snapshot(); !bytes.Equal(start, now) {
		t.Fatal("one undo must take the paste back")
	}

	// A child on its own stays where its parent put it, also in a scene
	// that does not have the parent. It lands under the pointer there.
	e.pick(e.at(worldtest.ID(2)), false)
	from := e.current().pose
	e.execute(platform.KeyC, true)
	e.execute(platform.KeyTab, true)
	if e.scene.Path != "scenes/b.scene" {
		t.Fatal(e.scene.Path)
	}
	e.paint(testSize)
	r := e.viewRect(testSize)
	e.mouse = center(r).Add(image.Pt(60, 40))
	want, _ := e.floorAt(r, e.mouse)
	e.execute(platform.KeyV, true)
	n := e.current()
	if len(e.nodes) != 3 || n.parent != (uuid.UUID{}) || n.pose.Scale != from.Scale || n.pose.Position != (vec{e.snap(want[0]), from.Position[1], e.snap(want[2])}) {
		t.Fatal("other scene", len(e.nodes), n.pose, want, e.status)
	}
	if len(children(n.id)) != 1 {
		t.Fatal("lost its part")
	}
	e.execute(platform.KeyV, true)
	if e.current().pose.Position.Sub(n.pose.Position).Len() < .5 {
		t.Fatal("two copies in one place")
	}
	if err := e.saveAll(false); err != nil {
		t.Fatal(err)
	}

	// Cut takes away what Del would, and refuses the same.
	e.execute(platform.KeyX, true)
	if len(e.nodes) != 3 {
		t.Fatal("cut", len(e.nodes), e.status)
	}
	e.execute(platform.KeyV, true)
	if len(e.nodes) != 5 {
		t.Fatal("paste after cut", len(e.nodes), e.status)
	}
	clip, count := e.clip, steps(t, e)
	lockObject(t, e, e.current().id)
	e.execute(platform.KeyX, true)
	if e.clip != clip || len(e.nodes) != 5 || steps(t, e) != count+1 || !strings.Contains(e.status, "locked") {
		t.Fatal("cut of a locked object", len(e.nodes), e.status)
	}
	e.execute(keyPlay, false)
	for _, key := range []platform.Key{platform.KeyC, platform.KeyX, platform.KeyV} {
		e.execute(key, true)
		if e.play == nil || e.flat || !strings.Contains(e.status, "stop Play") {
			t.Fatal("during Play", key, e.status)
		}
	}
	e.execute(keyPlay, false)
}

func lockObject(t *testing.T, e *studio, id uuid.UUID) {
	t.Helper()
	es, err := e.scene.Document.Capture([]uuid.UUID{id})
	if err != nil {
		t.Fatal(err)
	}
	var info world.EditorInfo
	info.Locked = true
	var c world.SceneComponent
	ct, _ := e.store().Types().ByID(world.EditorInfoComponentID)
	c.Name = ct.Name()
	for _, f := range info.Schema().Fields {
		if v, ok := info.GetField(f.ID); ok {
			c.Fields = append(c.Fields, world.SceneField{ID: f.ID, Value: v})
		}
	}
	es[0].Components = append(es[0].Components, c)
	if err := e.scene.Document.Replace("Lock", []uuid.UUID{id}, es); err != nil {
		t.Fatal(err)
	}
	e.refresh(id)
}

func TestClipboardMenu(t *testing.T) {
	s := cubeStudio(t, cubeAt{half: vec{.5, .5, .5}})
	rightClick(s, at(s, vec{}))
	menuPress(t, s, "Copy")
	pt := at(s, vec{2, floorLevel, 1})
	rightClick(s, pt)
	menuPress(t, s, "Paste here")
	if n := s.current(); len(s.nodes) != 2 || n.pose.Position != (vec{2, 0, 1}) || n.name != "Box 1 2" {
		t.Fatal("menu paste", n.name, n.pose.Position, s.status)
	}
	rightClick(s, at(s, vec{2, 0, 1}))
	menuPress(t, s, "Cut")
	if len(s.nodes) != 1 {
		t.Fatal(s.status)
	}
}

func TestDragCopy(t *testing.T) {
	s := cubeStudio(t, cubeAt{half: vec{.5, .5, .5}}, cubeAt{at: vec{0, 2, 0}, half: vec{.5, .5, .5}, parent: 1})
	doc := s.scene.Document
	start, _ := doc.Snapshot()
	for _, shift := range []bool{true, false} {
		selectObjects(t, s, 1)
		s.access.shift, s.alt = shift, !shift
		before := steps(t, s)
		g, _ := selectHandle(t, s, moveHandles, axisHandle, 0)
		s.dragTo(g.project(vec{g.radius + 1, 0, 0}), testSize)
		s.dragTo(g.project(vec{g.radius + 2, 0, 0}), testSize)
		s.access.shift, s.alt = false, false
		if now, _ := doc.Snapshot(); len(s.nodes) != 4 || !bytes.Equal(start, now) {
			t.Fatal("the preview must show both and write nothing", len(s.nodes))
		}
		checkPlaces(t, s)
		s.paint(testSize)
		s.execute(platform.KeyEscape, false)
		s.release()
		if len(s.nodes) != 2 || doc.Dirty() {
			t.Fatal("Esc left something", len(s.nodes))
		}
		s.access.shift, s.alt = shift, !shift
		s.paint(testSize)
		selectHandle(t, s, moveHandles, axisHandle, 0)
		s.dragTo(g.project(vec{g.radius + 2, 0, 0}), testSize)
		s.access.shift, s.alt = false, false
		s.release()
		n := s.current()
		if len(s.nodes) != 4 || n.id == worldtest.ID(1) || n.pose.Position != (vec{2, 0, 0}) || steps(t, s) != before+1 {
			t.Fatal("copy", len(s.nodes), n.pose.Position, s.status)
		}
		checkPosition(t, s, 1, vec{})
		s.execute(platform.KeyZ, true)
		if now, _ := doc.Snapshot(); !bytes.Equal(start, now) {
			t.Fatal("one undo must remove the copy")
		}
	}
	// A click with Shift copies nothing.
	selectObjects(t, s, 1)
	s.access.shift = true
	clickAt(s, at(s, vec{}), false)
	if len(s.nodes) != 2 || doc.Dirty() {
		t.Fatal("click made a copy")
	}
}

func TestStretchAndSnap(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 1) // turned by 90 degrees, with parts under it
	start := s.current().size
	doc := s.scene.Document
	pull := func(times float32, ctrl bool) vec {
		t.Helper()
		selectObjects(t, s, 1)
		g, pt := selectHandle(t, s, scaleHandle, stretchHandle, 1)
		s.ctrl = ctrl
		s.dragTo(pt.Add(image.Pt(0, -10)), testSize)
		s.dragTo(g.project(g.pivot.Add(g.axes[1].Mul(g.radius*times))), testSize)
		s.release()
		s.ctrl = false
		return s.current().size
	}
	if got := pull(1.52, false); got.Sub(vec{start[0], start[1] * 1.5, start[2]}).Len() > 1e-4 {
		t.Fatal("scale one axis in steps", got, s.status)
	}
	s.execute(platform.KeyZ, true)
	if got := pull(1.52, true); math.Abs(float64(got[1]/start[1]-1.52)) > .015 || got[1] == start[1]*1.5 {
		t.Fatal("Ctrl must scale freely", got, s.status)
	}
	s.execute(platform.KeyZ, true)
	if doc.Dirty() || s.current().size != start {
		t.Fatal("undo")
	}

	// Turns land on 15 degrees. Ctrl changes a drag that is going on.
	selectObjects(t, s, 4)
	g, _ := selectHandle(t, s, turnHandles, ringHandle, 1)
	paths := g.paths(turnHandles)
	to := paths[1].points[8+4] // 20 degrees on
	s.mouse = to
	s.dragTo(to, testSize)
	turned := func() float64 { return 2 * math.Acos(float64(min(1, s.current().turn.W))) * 180 / math.Pi }
	if a := turned(); math.Abs(a-15) > .01 {
		t.Fatal("snapped to", a)
	}
	s.ctrl = true
	s.redrag()
	if a := turned(); math.Abs(a-20) > 1.5 || math.Abs(a-15) < 1 {
		t.Fatal("free", a)
	}
	s.ctrl = false
	s.redrag()
	if a := turned(); math.Abs(a-15) > .01 {
		t.Fatal("snapped again to", a)
	}
	s.execute(platform.KeyEscape, false)

	// With snapping off in the settings, Ctrl turns it on.
	opts := DefaultSettings()
	opts.GridSnap = false
	s.prefs = &opts
	if s.snapping() || s.snap(.3) != .3 {
		t.Fatal("setting")
	}
	s.drag, s.ctrl = &drag{}, true
	if !s.snapping() || s.snap(.3) != .25 {
		t.Fatal("Ctrl with the setting off")
	}
}

// Ctrl+click still adds an object that lies under a handle, and a Ctrl+drag
// of the handle moves without snapping.
func TestCtrlOnHandle(t *testing.T) {
	half := vec{.5, .5, .5}
	s := cubeStudio(t, cubeAt{half: half}, cubeAt{at: vec{1.6, 0, 0}, half: half})
	selectObjects(t, s, 1)
	g, ok := s.gizmoFrame(testSize)
	if !ok {
		t.Fatal("no handles")
	}
	tip := g.paths(moveHandles)
	i := slices.IndexFunc(tip, func(p handlePath) bool { return p.transformHandle == transformHandle{axisHandle, 0} })
	pt := tip[i].points[1]
	s.ctrl = true
	s.hit(pt, testSize, true)
	s.release()
	if len(s.group) != 2 {
		t.Fatal("Ctrl+click under a handle", s.group, s.status)
	}
	selectObjects(t, s, 1)
	s.hit(pt, testSize, true)
	s.dragTo(pt.Add(image.Pt(0, 0)).Add(image.Pt(31, 0)), testSize)
	s.release()
	x := s.current().local[0]
	if len(s.group) != 0 || x < .1 || x == s.snap(x) {
		t.Fatal("Ctrl+drag of a handle", x, s.status)
	}
}

func TestPutOnSurface(t *testing.T) {
	half := vec{.5, .5, .5}
	s := cubeStudio(t,
		cubeAt{at: vec{0, 5, 0}, half: half},                   // over the table
		cubeAt{at: vec{0, 1, 0}, half: vec{2, .25, 2}},         // the table, its top at 1.25
		cubeAt{at: vec{0, 2, 0}, half: half, parent: 1},        // on top of 1
		cubeAt{at: vec{8, 3, 0}, half: half},                   // over nothing but the grid
		cubeAt{at: vec{0, 9, 0}, half: vec{.25, .25, .25}},     // over 1 and 3
		cubeAt{at: vec{-1.5, 1.4, 1.5}, half: vec{.5, .5, .5}}) // sunk into the table
	doc := s.scene.Document
	start, _ := doc.Snapshot()
	bottom := func(id int) float32 {
		n, _ := s.find(worldtest.ID(id))
		lo, _ := s.view.bounds(&n)
		return lo[1]
	}
	is := func(id int, want float32) {
		t.Helper()
		if got := bottom(id); math.Abs(float64(got-want)) > 1e-3 {
			t.Fatalf("%d stands at %v, want %v (%s)", id, got, want, s.status)
		}
	}
	before := steps(t, s)
	selectObjects(t, s, 1)
	s.execute(keyDrop, false)
	is(1, 1.25)
	if steps(t, s) != before+1 || !strings.Contains(s.status, "Box 2") {
		t.Fatal(s.status)
	}
	s.execute(keyDrop, false)
	if steps(t, s) != before+1 || !strings.Contains(s.status, "Already") {
		t.Fatal("dropped twice", s.status)
	}
	selectObjects(t, s, 6)
	s.execute(keyDrop, false)
	is(6, 1.25)
	selectObjects(t, s, 4)
	s.execute(keyDrop, false)
	is(4, floorLevel)
	for range 3 {
		s.execute(platform.KeyZ, true)
	}
	if now, _ := doc.Snapshot(); !bytes.Equal(start, now) {
		t.Fatal("undo")
	}
	// Together: the upper one lands on the lower one, in one step.
	selectObjects(t, s, 5, 1)
	rightClick(s, at(s, vec{0, 5, 0}))
	menuPress(t, s, "Put on surface below")
	is(1, 1.25)
	n, _ := s.find(worldtest.ID(3))
	_, hi := s.view.bounds(&n)
	is(5, hi[1])
	s.execute(platform.KeyZ, true)
	if now, _ := doc.Snapshot(); !bytes.Equal(start, now) {
		t.Fatal("one undo for both")
	}
	lockObject(t, s, worldtest.ID(1))
	s.execute(keyDrop, false)
	if !strings.Contains(s.status, "locked") {
		t.Fatal(s.status)
	}
}

func TestAlignAndSpace(t *testing.T) {
	s := cubeStudio(t,
		cubeAt{at: vec{-3, 0, 0}, half: vec{.5, .5, .5}},
		cubeAt{at: vec{0, 1, 0}, half: vec{1, 1, 1}},
		cubeAt{at: vec{4, 2, 1}, half: vec{.5, .25, .5}})
	doc := s.scene.Document
	start, _ := doc.Snapshot()
	selectObjects(t, s, 1, 2)
	pt := at(s, vec{0, 1, 0})
	menu := func(label string) {
		t.Helper()
		rightClick(s, pt)
		menuPress(t, s, "Align and space")
		menuPress(t, s, label)
	}
	rightClick(s, pt)
	menuPress(t, s, "Align and space")
	s.paint(testSize)
	for _, b := range s.buttons {
		if strings.HasPrefix(b.name, "Space") && !b.disabled {
			t.Fatal("two objects have one gap")
		}
	}
	s.closeMenu()
	selectObjects(t, s, 1, 2, 3)
	for _, c := range []struct {
		label string
		want  [3]vec
	}{
		{"Align bottoms on Y", [3]vec{{-3, 0, 0}, {0, .5, 0}, {4, -.25, 1}}},
		{"Align centres on X", [3]vec{{.5, 0, 0}, {.5, 1, 0}, {.5, 2, 1}}},
		{"Align high sides on Z", [3]vec{{-3, 0, 1}, {0, 1, .5}, {4, 2, 1}}},
		{"Space evenly on X", [3]vec{{-3, 0, 0}, {.5, 1, 0}, {4, 2, 1}}},
	} {
		before := steps(t, s)
		menu(c.label)
		for i, want := range c.want {
			checkPosition(t, s, i+1, want)
		}
		if steps(t, s) != before+1 || len(s.group) != 3 {
			t.Fatal(c.label, s.status)
		}
		s.execute(platform.KeyZ, true)
		if now, _ := doc.Snapshot(); !bytes.Equal(start, now) {
			t.Fatal("undo of", c.label)
		}
	}
}

// Both menus fit in the smallest window, with every row on it.
func TestObjectMenusFit(t *testing.T) {
	s := cubeStudio(t, cubeAt{half: vec{.5, .5, .5}}, cubeAt{at: vec{2, 0, 0}, half: vec{.5, .5, .5}})
	small := image.Pt(960, 600)
	selectObjects(t, s, 1, 2)
	s.execute(platform.KeyC, true)
	s.paint(small)
	fits := func(rows int) {
		t.Helper()
		s.paint(small)
		n := 0
		for _, b := range s.buttons {
			if strings.HasPrefix(b.field, "menu/") {
				n++
				if !b.bounds.In(image.Rectangle{Max: small}) || b.name == "" || b.role != "menuitem" {
					t.Fatal("cut off", b.name, b.bounds)
				}
			}
		}
		if n != rows {
			t.Fatal("rows", n)
		}
	}
	s.openMenu(0, image.Pt(700, 560))
	fits(16)
	i := slices.IndexFunc(s.menu.items, func(it popupItem) bool { return it.label == "Align and space" })
	s.runMenu(i)
	fits(12)
}

func TestBoxSelectFlat(t *testing.T) {
	s := cubeStudio(t, cubeAt{at: vec{-2, 0, 0}, half: vec{.5, .5, .5}}, cubeAt{at: vec{2, 0, 0}, half: vec{.5, .5, .5}})
	s.execute(keyFlat, false)
	s.paint(testSize)
	r := s.viewRect(testSize)
	point := func(x, y float32) image.Point {
		c := s.camera2D(r)
		return image.Pt(int(c.OffsetX+x*c.Scale), int(c.OffsetY-y*c.Scale))
	}
	s.hit(point(0, 1), testSize, false)
	s.dragTo(point(-2, 0), testSize)
	s.paint(testSize)
	s.release()
	isCurrent(t, s, 1)
	clickAt(s, point(0, 1), false)
	if !s.none() {
		t.Fatal("still selected", s.status)
	}
	clickAt(s, point(2, 0), false)
	isCurrent(t, s, 2)
	before := s.current().local
	s.execute(platform.KeyC, true)
	s.mouse = point(0, 1)
	s.execute(platform.KeyV, true)
	if n := s.current(); len(s.nodes) != 3 || !s.flat || n.local[2] != before[2] || n.local[0] != 0 || n.local[1] != 1 {
		t.Fatal("paste in 2D", n.local, s.status)
	}
}

// The box follows the picture without perspective too.
func TestBoxSelectWithoutPerspective(t *testing.T) {
	half := vec{.5, .5, .5}
	s := cubeStudio(t, cubeAt{at: vec{-3, 0, 0}, half: half}, cubeAt{half: half}, cubeAt{at: vec{3, 0, 0}, half: half})
	s.toggleOrtho()
	s.paint(testSize)
	s.hit(at(s, vec{1.5, 1.5, 0}), testSize, false)
	s.dragTo(at(s, vec{-2.7, .2, 0}), testSize)
	s.release()
	if got := s.selection(); len(got) != 2 || slices.Contains(got, uuid.UUID(worldtest.ID(3))) {
		t.Fatal("selected", len(got), s.status)
	}
}

func TestSelectAll(t *testing.T) {
	h := vec{.5, .5, .5}
	s := cubeStudio(t, cubeAt{at: vec{0, 0, 0}, half: h}, cubeAt{at: vec{3, 0, 0}, half: h}, cubeAt{at: vec{6, 0, 0}, half: h})
	s.nodes[1].locked = true
	locked := s.nodes[1].id
	first := s.current().id
	s.runCommand(findCommand(s.commandList(), "edit.all"))
	if got := s.selection(); len(got) != 2 || slices.Contains(got, locked) || s.current().id != first {
		t.Fatal("selected", got, "current", s.current().id, s.status)
	}
}
