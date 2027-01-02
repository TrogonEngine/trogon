package studio

import (
	"bytes"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func hierarchyStudio(t *testing.T) *studio {
	t.Helper()
	root := t.TempDir()
	id := worldtest.ID
	scene := fmt.Sprintf(`{"schema_version":1,"entities":[
	{"id":"%s","components":{"world.transform":{"rotation":[0,0.70710677,0,0.70710677],"scale":[2,3,0.5]}}},
	{"id":"%s","components":{"world.parent":{"entity":"%s"},"world.transform":{"position":[0,0,2]}}},
	{"id":"%s","components":{"world.parent":{"entity":"%s"},"world.transform":{"position":[1,0,0]}}},
	{"id":"%s","components":{"world.transform":{"position":[-2,1,0]}}}
	]}`, id(1), id(2), id(1), id(3), id(2), id(4))
	if err := os.WriteFile(filepath.Join(root, "marker.scene"), []byte(scene), 0600); err != nil {
		t.Fatal(err)
	}
	copyFile(t, "../examples/minimal/scenes/marker.scene.meta", filepath.Join(root, "marker.scene.meta"))
	s, err := screenStudio(t, root, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	s.view.focus, s.view.yaw, s.view.distance = vec{}, .52, 9
	s.paint(testSize)
	return s
}

func selectObjects(t *testing.T, s *studio, ids ...int) {
	t.Helper()
	for j, id := range ids {
		i := slices.IndexFunc(s.nodes, func(n node) bool { return n.id == worldtest.ID(id) })
		if i < 0 {
			t.Fatalf("missing entity %d", id)
		}
		s.pick(i, j > 0)
	}
	s.paint(testSize)
}

func checkPosition(t *testing.T, s *studio, id int, want vec) {
	t.Helper()
	n, ok := s.find(worldtest.ID(id))
	if !ok || n.pose.Position.Sub(want).Len() > .0001 {
		t.Fatalf("node %d world position %v, want %v (%s)", id, n.pose.Position, want, s.status)
	}
}

func selectHandle(t *testing.T, s *studio, mode gizmoMode, kind handleKind, axis int) (gizmoFrame, image.Point) {
	t.Helper()
	if s.handles != mode {
		field := "transform/" + handleTools[mode].name
		i := slices.IndexFunc(s.buttons, func(b button) bool { return b.field == field })
		if i < 0 {
			t.Fatalf("no inspector control for %s", field)
		}
		s.hit(center(s.buttons[i].bounds), testSize, false)
		s.paint(testSize)
	}
	g, ok := s.gizmoFrame(testSize)
	if !ok {
		t.Fatal("no gizmo", s.status)
	}
	h := transformHandle{kind, axis}
	for _, path := range g.paths(mode) {
		if path.transformHandle != h {
			continue
		}
		pt := path.points[1]
		switch kind {
		case planeHandle:
			pt = path.points[0].Add(path.points[2]).Div(2)
		case ringHandle:
			pt = path.points[8]
		}
		s.hit(pt, testSize, false)
		if s.drag == nil || s.drag.transform == nil || s.drag.transform.handle != h {
			t.Fatalf("missed %v at %v, status %s", h, pt, s.status)
		}
		return g, pt
	}
	t.Fatalf("no path for %v", h)
	return g, image.Point{}
}

func TestTransformHierarchy(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 3, 2, 4)
	doc := s.scene.Document
	start, err := doc.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	revision := doc.Revision()
	before, _, _ := doc.JournalStatus()
	move := func() {
		g, pt := selectHandle(t, s, moveHandles, axisHandle, 0)
		if len(s.drag.transform.edit.roots) != 2 {
			t.Fatal("nested selection transformed twice")
		}
		for _, step := range []float32{.5, .75, 1} {
			s.dragTo(g.project(g.pivot.Add(g.axes[0].Mul(g.radius+step))), testSize)
		}
		checkPosition(t, s, 1, vec{})
		checkPosition(t, s, 2, vec{2, 0, 0})
		checkPosition(t, s, 3, vec{2, 0, -2})
		checkPosition(t, s, 4, vec{-1, 1, 0})
		if current, err := doc.Snapshot(); err != nil || !bytes.Equal(start, current) || doc.Revision() != revision {
			t.Fatal("preview wrote through to the document", pt, err)
		}
	}
	move()
	s.execute(platform.KeyEscape, false)
	s.release()
	if doc.Dirty() || s.drag != nil {
		t.Fatal("Escape committed")
	}
	checkPosition(t, s, 3, vec{1, 0, -2})
	move()
	s.lostFocus()
	s.release()
	if doc.Dirty() {
		t.Fatal("lost focus committed")
	}
	move()
	s.release()
	if count, _, _ := doc.JournalStatus(); count != before+1 {
		t.Fatal("expected exactly one history record", s.status)
	}
	checkPosition(t, s, 2, vec{2, 0, 0})
	checkPosition(t, s, 3, vec{2, 0, -2})
	checkPosition(t, s, 4, vec{-1, 1, 0})
	n, _ := s.find(worldtest.ID(3))
	if n.local != (vec{1, 0, 0}) {
		t.Fatal("child local transform changed", n.local)
	}
	s.execute(platform.KeyZ, true)
	if restored, err := doc.Snapshot(); err != nil || !bytes.Equal(start, restored) || doc.Dirty() {
		t.Fatal("undo did not restore the complete selection")
	}
	s.execute(platform.KeyY, true)
	checkPosition(t, s, 3, vec{2, 0, -2})
}

func TestTransformPlaneAndPivot(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 2, 3)
	g, _ := selectHandle(t, s, moveHandles, planeHandle, 2)
	pt := g.project(g.pivot.Add(vec{g.radius*.36 + .5, g.radius*.36 + .75, 0}))
	s.dragTo(pt, testSize)
	s.release()
	checkPosition(t, s, 2, vec{1.5, .75, 0})
	checkPosition(t, s, 3, vec{1.5, .75, -2})
	s.execute(platform.KeyZ, true)
	s.execute(platform.KeyL, false)
	s.paint(testSize)
	g, _ = selectHandle(t, s, moveHandles, axisHandle, 0)
	if g.pivot.Sub(vec{1, 0, -2}).Len() > .0001 || g.axes[0].Sub(vec{0, 0, -1}).Len() > .0001 {
		t.Fatal("local pivot", g)
	}
	s.dragTo(g.project(g.pivot.Add(g.axes[0].Mul(g.radius+1))), testSize)
	s.release()
	checkPosition(t, s, 2, vec{1, 0, -1})
	checkPosition(t, s, 3, vec{1, 0, -3})
}

func TestTransformRotationAndScale(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 2, 3)
	s.view.yaw = 0
	g, _ := selectHandle(t, s, turnHandles, ringHandle, 2)
	next := g.paths(turnHandles)[2].points[8+72/4]
	s.dragTo(next, testSize)
	s.release()
	n, _ := s.find(worldtest.ID(2))
	if n.pose.Rotation.Rotate(vec{0, 0, 1}).Sub(vec{0, 1, 0}).Len() > .03 {
		t.Fatal("ring rotation", n.pose, s.status)
	}
	checkPosition(t, s, 3, vec{1, 0, -2})
	s.execute(platform.KeyZ, true)
	s.paint(testSize)
	_, pt := selectHandle(t, s, scaleHandle, uniformHandle, 0)
	s.dragTo(pt.Add(image.Pt(52, -52)), testSize)
	s.release()
	checkPosition(t, s, 2, vec{1, 0, 1})
	checkPosition(t, s, 3, vec{1, 0, -3})
	n, _ = s.find(worldtest.ID(3))
	if n.pose.Scale != (vec{4, 6, 1}) {
		t.Fatal("scale propagated twice", n.pose.Scale)
	}
	s.execute(platform.KeyZ, true)
	if s.scene.Document.Dirty() {
		t.Fatal("scale undo")
	}
}

func TestLocalRotationAxisSwitch(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 2, 3)
	s.execute(platform.KeyL, false)
	s.execute(platform.KeyR, false)
	start := fieldSnapshot(t, s)
	if !s.pressKey(platform.KeyX, false) || !s.dragRune('9') || !s.dragRune('0') {
		t.Fatal("could not start typed rotation", s.status)
	}
	// Switch to Y after previewing 90 degrees about X. The child is
	// the local pivot, so the parent swings from +Z to +X around it.
	s.execute(platform.KeyY, false)
	s.execute(platform.KeyEnter, false)
	checkPosition(t, s, 2, vec{3, 0, -2})
	checkPosition(t, s, 3, vec{1, 0, -2})
	end := fieldSnapshot(t, s)
	s.execute(platform.KeyZ, true)
	if !bytes.Equal(start, fieldSnapshot(t, s)) {
		t.Fatal("undo rotation")
	}
	s.execute(platform.KeyY, true)
	if !bytes.Equal(end, fieldSnapshot(t, s)) {
		t.Fatal("redo rotation")
	}
}

func TestTransformProjection(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 2)
	s.execute(platform.KeyG, false)
	for _, yaw := range []float32{0, .6, -1.2} {
		for _, fov := range []float32{.55, 1.35} {
			s.view.yaw, s.view.fov = yaw, fov
			for _, distance := range []float32{6, 16} {
				s.view.distance = distance
				g, ok := s.gizmoFrame(testSize)
				if !ok {
					t.Fatal("invisible pivot")
				}
				for _, path := range g.paths(moveHandles) {
					pt := path.points[1]
					eye, ray := s.view.ray(g.viewport, pt)
					if path.kind == axisHandle {
						end := g.pivot.Add(g.axes[path.axis].Mul(g.radius))
						if residual := end.Sub(eye).Cross(ray.Normalize()).Len(); float64(residual) > math.Sqrt2*float64(distance/g.focal) {
							t.Fatal("projection disagrees with picking", residual)
						}
					}
				}
			}
		}
	}
}

func TestTransformInvalidParent(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 2, 4)
	st := s.store()
	obj, _ := st.Lookup(worldtest.ID(1))
	st.Get(obj, world.TransformComponentID).(*world.Transform).Scale[0] = 0
	st.Touch()
	s.refresh(s.current().id)
	_, pt := selectHandle(t, s, moveHandles, axisHandle, 1)
	s.dragTo(pt.Sub(image.Pt(0, 55)), testSize)
	s.release()
	if s.scene.Document.Dirty() || s.failed == "" {
		t.Fatal("invalid parent committed", s.status)
	}
	checkPosition(t, s, 4, vec{-2, 1, 0})
}

func TestTransformDirectGroup(t *testing.T) {
	s := hierarchyStudio(t)
	// The selected descendant has an unselected intermediate parent.
	selectObjects(t, s, 1, 3, 4)
	vp := s.viewRect(testSize)
	start := screenOf(&s.view, vp, vec{-2, 1, 0})
	s.hit(start, testSize, false)
	if s.drag == nil || len(s.selection()) != 3 {
		t.Fatal("press lost group", s.status)
	}
	s.dragTo(screenOf(&s.view, vp, vec{-1, 1, 1}), testSize)
	s.release()
	checkPosition(t, s, 1, vec{1, 0, 1})
	checkPosition(t, s, 2, vec{2, 0, 1})
	checkPosition(t, s, 3, vec{2, 0, -1})
	checkPosition(t, s, 4, vec{-1, 1, 1})
	s.execute(platform.KeyS, true)
	if s.scene.Document.Dirty() {
		t.Fatal("save", s.status)
	}
	reopened, err := screenStudio(t, s.root, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	checkPosition(t, reopened, 3, vec{2, 0, -1})
	reopened.execute(platform.KeyZ, true)
	checkPosition(t, reopened, 1, vec{})
	checkPosition(t, reopened, 3, vec{1, 0, -2})
	checkPosition(t, reopened, 4, vec{-2, 1, 0})
}

func TestTransformStaleAndLocked(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 2, 4)
	_, pt := selectHandle(t, s, moveHandles, axisHandle, 1)
	s.dragTo(pt.Sub(image.Pt(0, 65)), testSize)
	if err := s.place(worldtest.ID(4), vec{2, 2, 1}); err != nil {
		t.Fatal(err)
	}
	s.release()
	checkPosition(t, s, 4, vec{2, 2, 1})
	checkPosition(t, s, 2, vec{1, 0, 0})
	if s.failed == "" {
		t.Fatal("stale gesture not reported")
	}
	s.execute(platform.KeyZ, true)
	st := s.store()
	obj, _ := st.Lookup(worldtest.ID(2))
	info, err := st.Add(obj, world.EditorInfoComponentID)
	if err != nil {
		t.Fatal(err)
	}
	info.(*world.EditorInfo).Locked = true
	s.refresh(s.current().id)
	s.grab(center(s.viewRect(testSize)), testSize)
	if s.drag != nil || s.scene.Document.Dirty() {
		t.Fatal("locked group moved")
	}
}

func TestTransformEdgeOn(t *testing.T) {
	s := hierarchyStudio(t)
	selectObjects(t, s, 1)
	s.view.yaw = 0
	_, pt := selectHandle(t, s, turnHandles, ringHandle, 0)
	if !s.drag.transform.edgeOn {
		t.Fatal("expected edge-on ring")
	}
	s.dragTo(pt.Add(image.Pt(0, 35)), testSize)
	s.release()
	if !s.scene.Document.Dirty() {
		t.Fatal("edge-on ring didn't turn")
	}
	s.execute(platform.KeyZ, true)
	s.paint(testSize)
	_, pt = selectHandle(t, s, turnHandles, ringHandle, 0)
	s.dragTo(pt.Add(image.Pt(0, 35)), testSize)
	s.dragTo(pt, testSize)
	s.release()
	if s.scene.Document.Dirty() {
		t.Fatal("returning to start committed")
	}
}

// A child of a turned and scaled object lands under the pointer, in the 2D
// view and in the 3D view during Play.
func TestDragChild(t *testing.T) {
	root := t.TempDir()
	id := worldtest.ID
	scene := fmt.Sprintf(`{"schema_version":1,"entities":[
	{"id":"%s","components":{"world.transform":{"rotation":[0,0,0.70710677,0.70710677],"scale":[2,2,2]}}},
	{"id":"%s","components":{"world.parent":{"entity":"%s"},"world.transform":{"position":[1,0,0.5]}}}
	]}`, id(1), id(2), id(1))
	if err := os.WriteFile(filepath.Join(root, "marker.scene"), []byte(scene), 0600); err != nil {
		t.Fatal(err)
	}
	copyFile(t, "../examples/minimal/scenes/marker.scene.meta", filepath.Join(root, "marker.scene.meta"))
	s, err := screenStudio(t, root, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	s.show(1)
	s.paint(testSize)
	selectObjects(t, s, 2)
	checkPosition(t, s, 2, vec{0, 2, 1})
	c := s.camera2D(s.viewRect(testSize))
	pt := image.Pt(int(c.OffsetX), int(c.OffsetY-2*c.Scale))
	s.hit(pt, testSize, false)
	s.dragTo(pt.Add(image.Pt(int(2*c.Scale), 0)), testSize)
	checkPosition(t, s, 2, vec{2, 2, 1})
	s.release()
	checkPosition(t, s, 2, vec{2, 2, 1})
	if n := s.current(); n.local.Sub(vec{1, -1, .5}).Len() > .0001 {
		t.Fatal("local", n.local, s.status)
	}
	s.execute(platform.KeyZ, true)
	checkPosition(t, s, 2, vec{0, 2, 1})

	s.show(0)
	s.view.focus, s.view.yaw, s.view.distance = vec{}, 0, 12
	s.execute(keyPlay, false)
	s.paint(testSize)
	selectObjects(t, s, 2)
	s.grab(at(s, vec{0, 2, 1}), testSize)
	s.dragTo(at(s, vec{2, 2, 2}), testSize)
	checkPosition(t, s, 2, vec{2, 2, 2})
	s.release()
	checkPosition(t, s, 2, vec{2, 2, 2})
	if s.play == nil || s.scene.Document.Dirty() {
		t.Fatal("not in Play", s.status)
	}
}

// Keeping a uniform scale to one axis goes on from the size under the pointer:
// that drag starts on the pivot, where nothing can be measured against.
func TestStretchFromUniform(t *testing.T) {
	half := vec{.5, .5, .5}
	s := cubeStudio(t, cubeAt{at: vec{.3, .2, .1}, half: half})
	opts := DefaultSettings()
	opts.GridSnap = false
	s.prefs = &opts
	s.view.yaw = .5
	s.redraw()
	s.paint(testSize)
	selectObjects(t, s, 1)
	g, pt := selectHandle(t, s, scaleHandle, uniformHandle, 0)
	s.mouse = pt.Add(image.Pt(20, 0))
	s.dragTo(s.mouse, testSize)
	s.execute(platform.KeyX, false)
	for _, move := range []float32{.25, 1, -.5} {
		s.dragTo(g.project(g.pivot.Add(g.axes[0].Mul(g.radius*move))), testSize)
		if got := s.current().size; got.Sub(vec{1 + move, 1, 1}).Len() > .03 {
			t.Fatalf("%v of the handle's length: size %v (%s)", move, got, s.status)
		}
	}
}

// Ctrl turns corner snapping on in the middle of a drag as it does before one.
func TestCornerSnapMidDrag(t *testing.T) {
	half := vec{.5, .5, .5}
	for _, late := range []bool{false, true} {
		s := cubeStudio(t, cubeAt{half: half}, cubeAt{at: vec{3.3, 0, 0}, half: half})
		selectObjects(t, s, 1)
		g, pt := selectHandle(t, s, moveHandles, axisHandle, 0)
		s.mouse = pt.Add(g.project(vec{2.23, 0, 0}).Sub(g.project(vec{})))
		s.ctrl = !late
		s.dragTo(s.mouse, testSize)
		s.ctrl = true
		s.redrag()
		s.release()
		checkPosition(t, s, 1, vec{2.3, 0, 0})
	}
}
