package studio

import (
	"bytes"
	"image"
	"math"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/design/map2d"
	"github.com/trogonengine/trogon/authoring/editor/panels/inspector"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func menuPress(t *testing.T, s *studio, label string) {
	t.Helper()
	s.paint(testSize)
	for _, b := range s.buttons {
		if b.field == "menu/"+label || b.field == "menu/item/"+label {
			s.hit(center(b.bounds), testSize, false)
			s.release()
			return
		}
	}
	t.Fatalf("no %q in the menu: %+v", label, s.menu)
}

func addObject(t *testing.T, s *studio, label string) {
	t.Helper()
	pressField(t, s, "add/open", 0)
	menuPress(t, s, label)
}

func rightClick(s *studio, pt image.Point) {
	s.paint(testSize)
	s.beginLook(pt, testSize, platform.MouseRight)
	s.endLook(pt, testSize, pt, platform.MouseRight)
	s.paint(testSize)
}

func TestLookWithMouse(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 4)
	before, revision := s.view, s.scene.Document.Revision()
	from := center(s.viewRect(testSize))
	s.beginLook(from, testSize, platform.MouseRight)
	s.lookTo(from.Add(image.Pt(2, 1)), testSize)
	if s.view.yaw != before.yaw {
		t.Fatal("a click turned the view")
	}
	s.lookTo(from.Add(image.Pt(100, 40)), testSize)
	if s.view.yaw >= before.yaw || s.view.pitch <= defaultPitch {
		t.Fatal("right-drag must turn the view", s.view.yaw, s.view.pitch)
	}
	// The selected object keeps its place in the picture.
	if a, b := screenOf(&before, s.viewRect(testSize), s.current().pose.Position), screenOf(&s.view, s.viewRect(testSize), s.current().pose.Position); !near(a, b) {
		t.Fatal("the view did not turn around the selection", a, b)
	}
	s.lookTo(from.Add(image.Pt(100, 5000)), testSize)
	if s.view.pitch != steepest {
		t.Fatal("over the top", s.view.pitch)
	}
	s.lookTo(from.Add(image.Pt(100, -5000)), testSize)
	if s.view.pitch != -steepest {
		t.Fatal("under the bottom", s.view.pitch)
	}
	s.endLook(from, testSize, from, platform.MouseRight)
	if s.look != nil || s.menu != nil {
		t.Fatal("a drag must not open the menu")
	}

	// What lies at the focus follows the pointer.
	s.view.pitch, s.view.yaw = before.pitch, before.yaw
	at := s.view.focus
	r := s.viewRect(testSize)
	s.beginLook(from, testSize, platform.MouseMiddle)
	s.lookTo(from.Add(image.Pt(60, -35)), testSize)
	s.endLook(from, testSize, from, platform.MouseMiddle)
	if got, want := screenOf(&s.view, r, at), from.Add(image.Pt(60, -35)); math.Abs(float64(got.X-want.X)) > 1 || math.Abs(float64(got.Y-want.Y)) > 1 {
		t.Fatal("middle-drag must carry the scene along", got, want)
	}
	if s.view.yaw != before.yaw || s.scene.Document.Revision() != revision {
		t.Fatal("looking around changed something else")
	}
}

// The middle of the selection drags freely, its handles drag along an axis.
func TestHandlesWithoutKey(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 4)
	g, ok := s.gizmoFrame(testSize)
	if !ok || s.handles != moveHandles {
		t.Fatal("no move handles on a selection")
	}
	s.hit(g.project(g.pivot), testSize, false)
	if d := s.drag; d == nil || d.transform == nil || d.transform.handle != (transformHandle{planeHandle, 1}) {
		t.Fatal("the middle must drag over the floor")
	}
	s.execute(platform.KeyEscape, false)
	for key, mode := range map[platform.Key]gizmoMode{platform.KeyR: turnHandles, platform.KeyS: scaleHandle, platform.KeyG: moveHandles} {
		s.execute(key, false)
		s.execute(key, false)
		if s.handles != mode {
			t.Fatal("wrong tool", key, s.handles)
		}
	}
}

func TestObjectMenu(t *testing.T) {
	s := hierarchyStudio(t)
	doc := s.scene.Document
	original := fieldSnapshot(t, s)
	n, _ := s.find(worldtest.ID(4))
	rightClick(s, screenOf(&s.view, s.viewRect(testSize), n.pose.Position))
	if s.menu == nil || s.current().id != n.id {
		t.Fatal("the menu belongs to what is under the pointer", s.status)
	}

	// A press outside only closes it.
	at := center(s.viewRect(testSize))
	s.hit(image.Pt(s.viewRect(testSize).Min.X+5, topH+5), testSize, false)
	if s.menu != nil || s.current().id != n.id {
		t.Fatal("press outside")
	}

	rightClick(s, screenOf(&s.view, s.viewRect(testSize), n.pose.Position))
	menuPress(t, s, "Rename")
	for _, r := range "Lamp post" {
		s.dialogueText(r)
	}
	s.execute(platform.KeyEnter, false)
	if s.char.draft != nil || s.current().name != "Lamp post" || s.current().id != n.id {
		t.Fatal("rename", s.current().name, s.status)
	}

	// A copy takes the parts along and stands beside the original.
	selectObjects(t, s, 1)
	count := len(s.nodes)
	s.execute(platform.KeyD, true)
	copied := s.current()
	if len(s.nodes) != count+3 || copied.id == worldtest.ID(1) {
		t.Fatal("duplicate", len(s.nodes), s.status)
	}
	if old, _ := s.find(worldtest.ID(1)); copied.pose.Position[0] <= old.pose.Position[0] || copied.pose.Rotation != old.pose.Rotation {
		t.Fatal("copy at", copied.pose)
	}
	children := 0
	for _, n := range s.nodes {
		if n.parent == copied.id {
			children++
		}
	}
	if children != 1 {
		t.Fatal("the copy lost its parts")
	}
	s.execute(platform.KeyDelete, false)
	if len(s.nodes) != count {
		t.Fatal("delete takes the parts along", len(s.nodes), s.status)
	}
	for range 3 {
		s.execute(platform.KeyZ, true)
	}
	if !bytes.Equal(original, fieldSnapshot(t, s)) {
		t.Fatal("undo", s.status)
	}

	// The scene may become empty, and be filled again.
	for len(s.nodes) > 0 {
		before := len(s.nodes)
		s.execute(platform.KeyDelete, false)
		if len(s.nodes) >= before {
			t.Fatal(s.status)
		}
		s.paint(testSize)
	}
	rightClick(s, at)
	menuPress(t, s, "Cube")
	if len(s.nodes) != 1 || doc.Save() != nil {
		t.Fatal(s.status)
	}
}

func TestAddMenu(t *testing.T) {
	s, _ := libraryStudio(t, nil)
	s.paint(testSize)
	r := s.viewRect(testSize)
	at := image.Pt(r.Min.X+r.Dx()/4, r.Max.Y-60)
	want, ok := s.floorAt(r, at)
	if !ok {
		t.Fatal("no floor")
	}
	rightClick(s, at)
	if s.menu == nil || s.menu.title != "Add here" {
		t.Fatal("no menu on empty space", s.menu)
	}
	s.execute(platform.KeyDown, false) // the first is chosen already
	s.execute(platform.KeyEnter, false)
	n := s.current()
	if n.name != "Sphere" || s.what(n) != "Sphere" || n.pose.Position != (vec{s.snap(want[0]), .5, s.snap(want[2])}) || n.size != (vec{.5, .5, .5}) {
		t.Fatal("sphere", n, want, s.status)
	}
	for _, label := range []string{"Cube", "Cube", "Floor", "Point light", "Spot light", "Sun", "Camera", "Empty"} {
		before := len(s.nodes)
		addObject(t, s, label)
		if len(s.nodes) != before+1 || !strings.HasPrefix(s.current().name, label) || s.what(s.current()) != label {
			t.Fatal(label, s.current(), s.status)
		}
	}
	names := map[string]bool{}
	for _, n := range s.nodes {
		if names[n.name] {
			t.Fatal("two objects called", n.name)
		}
		names[n.name] = true
	}
	pressField(t, s, "add/open", 0)
	s.paint(testSize)
	if i := slices.IndexFunc(s.buttons, func(b button) bool { return b.name == "Sun" }); !s.buttons[i].disabled {
		t.Fatal("a second sun is on offer")
	}
}

func TestTransformFields(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 4)
	doc := s.scene.Document
	revision := doc.Revision()
	enter := func(text string, key platform.Key) {
		t.Helper()
		for _, r := range text {
			s.fieldText(r)
		}
		s.execute(key, false)
	}
	press := func(f componentField) image.Point {
		t.Helper()
		s.paint(testSize)
		pt := fieldPoint(t, s, slotID(f))
		s.hit(pt, testSize, false)
		return pt
	}
	press(positionX)
	s.release()
	enter("3", platform.KeyTab)
	enter("1/2", platform.KeyTab)
	enter("", platform.KeyEscape)
	if n := s.current(); n.local != (vec{3, .5, 0}) || doc.Revision() != revision+2 {
		t.Fatal("typed position", n.local, s.status)
	}
	press(rotationY)
	s.release()
	enter("120", platform.KeyEnter)
	if n := s.current(); s.degrees(n.id, n.turn) != (vec{0, 120, 0}) || !n.turn.ApproxEqualThreshold(inspector.Rotation(vec{0, 120, 0}), 1e-5) {
		t.Fatal("typed rotation", s.degrees(n.id, n.turn), s.status)
	}
	s.paint(testSize)
	i := slices.IndexFunc(s.buttons, func(b button) bool { return b.field == slotID(rotationY) })
	if s.buttons[i].value != "120" {
		t.Fatal("shows", s.buttons[i].value)
	}

	// A cancelled drag keeps the angles as they were typed.
	pt := press(rotationY)
	s.dragTo(pt.Add(image.Pt(20, 0)), testSize)
	if n := s.current(); s.degrees(n.id, n.turn) != (vec{0, 130, 0}) {
		t.Fatal("dragged rotation", s.degrees(n.id, n.turn))
	}
	s.execute(platform.KeyEscape, false)
	if n := s.current(); s.degrees(n.id, n.turn) != (vec{0, 120, 0}) {
		t.Fatal("cancelled rotation", s.degrees(n.id, n.turn))
	}

	press(scaleZ)
	s.release()
	enter("0", platform.KeyEnter)
	if s.drag == nil || s.failed == "" {
		t.Fatal("accepted a scale of 0")
	}
	s.execute(platform.KeyEscape, false)
	press(scaleZ)
	s.release()
	enter("2", platform.Key(0))
	s.hit(center(s.viewRect(testSize)).Add(image.Pt(0, 150)), testSize, false) // elsewhere: accepts
	s.release()
	if n, _ := s.find(worldtest.ID(4)); n.size != (vec{1, 1, 2}) {
		t.Fatal("typed scale", n.size, s.status)
	}

	// Several objects at once: absolute when typed.
	selectObjects(t, s, 1, 4)
	press(positionY)
	s.release()
	enter("2", platform.KeyEnter)
	for _, id := range []int{1, 4} {
		if n, _ := s.find(worldtest.ID(id)); n.local[1] != 2 {
			t.Fatal(id, n.local)
		}
	}
	if n, _ := s.find(uuid.UUID(worldtest.ID(3))); n.local != (vec{1, 0, 0}) {
		t.Fatal("moved a child", n.local)
	}
}

func TestFlatMenuAndPan(t *testing.T) {
	s := hierarchyStudio(t)
	s.execute(keyFlat, false)
	s.paint(testSize)
	r := s.viewRect(testSize)
	at := image.Pt(r.Max.X-60, r.Min.Y+60)
	want := s.plane(r, at)
	rightClick(s, at)
	menuPress(t, s, "Tile")
	if n := s.current(); n.role != map2d.Solid || n.local != (vec{s.snap(want[0]), s.snap(want[1]), 0}) {
		t.Fatal("tile", n.local, want, s.status)
	}
	before := s.plane(r, at)
	s.beginLook(at, testSize, platform.MouseRight)
	s.lookTo(at.Add(image.Pt(-50, 30)), testSize)
	s.endLook(at, testSize, at, platform.MouseRight)
	if after := s.plane(r, at.Add(image.Pt(-50, 30))); after.Sub(before).Len() > .001 || s.menu != nil {
		t.Fatal("pan", before, after)
	}
}
