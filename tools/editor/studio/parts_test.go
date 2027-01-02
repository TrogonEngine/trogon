package studio

import (
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
	sim "github.com/trogonengine/trogon/simulation/physics"
	"github.com/trogonengine/trogon/simulation/physics/ragdoll"
)

// partTypes stand for a game's components: Studio knows nothing about them
// but their schemas.
type partTypes struct{ core.BasePlugin }

func (partTypes) ID() string                  { return "test.parts" }
func (partTypes) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (partTypes) Build(a *core.App) error {
	if err := registerParts(a); err != nil {
		return err
	}
	return world.Register(a, world.Define[sim.CompoundShape](sim.CompoundShape{
		Counts: emptyList(core.KindUint), Points: emptyList(core.KindVec3), Positions: emptyList(core.KindVec3), Rotations: emptyList(core.KindQuat)}),
		world.Define[ragdoll.Ragdoll](ragdoll.Ragdoll{}), world.Define[gfx.SceneFog](gfx.DefaultSceneFog()),
		world.Define[worldtest.Body](worldtest.Body{Mass: 2}), world.Define[worldtest.Marker](worldtest.Marker{}))
}

func emptyList(k core.ValueKind) core.Array {
	a, err := core.NewArray(k, nil)
	if err != nil {
		panic(err)
	}
	return a
}

func partStudio(t *testing.T) *studio {
	t.Helper()
	root, id := t.TempDir(), worldtest.ID
	scene := fmt.Sprintf(`{"schema_version":1,"entities":[
	{"id":"%s","components":{"world.name":{"text":"Lamp"},"world.transform":{},"gfx.light":{"type":0,"color":[4,2,1],"intensity":8},"gfx.mesh_instance":{"color":[1,0,0,0.5]}}},
	{"id":"%s","components":{"world.name":{"text":"Spot"},"world.transform":{"position":[2,0,0]},"gfx.light":{"type":1,"intensity":3}}},
	{"id":"%s","components":{"world.name":{"text":"Empty"},"world.transform":{"position":[-2,1,0]}}},
	{"id":"%s","components":{"world.name":{"text":"Game"},"world.transform":{"position":[0,0,3]},"physics.compound":{},"physics.joint":{},"physics.ragdoll":{},"worldtest.body":{}}},
	{"id":"%s","components":{"world.name":{"text":"Fixed"},"world.transform":{"position":[0,0,-3]},"world.editor_info":{"locked":true},"gfx.light":{}}}
	]}`, id(1), id(2), id(3), id(4), id(5))
	if err := os.WriteFile(filepath.Join(root, "marker.scene"), []byte(scene), 0o600); err != nil {
		t.Fatal(err)
	}
	copyFile(t, "../examples/minimal/scenes/marker.scene.meta", filepath.Join(root, "marker.scene.meta"))
	a := core.NewApp(store.NewPlugin(), previewTypes{}, logicTypes{}, partTypes{})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Shutdown() })
	s := &studio{root: root, path: "marker.scene"}
	if err := s.Init(a); err != nil {
		t.Fatal(err)
	}
	return s
}

// partAt scrolls the inspector until a control shows.
func partAt(t *testing.T, s *studio, field string) button {
	t.Helper()
	s.paint(testSize)
	s.parts.top = 0
	for more := true; more; more = s.rollParts(1) {
		s.paint(testSize)
		for _, b := range s.buttons {
			if b.field == field {
				return b
			}
		}
	}
	t.Fatalf("no control %s: %s", field, s.status)
	return button{}
}

func pressPart(t *testing.T, s *studio, field string) {
	t.Helper()
	s.hit(center(partAt(t, s, field).bounds), testSize, false)
	s.release()
	s.paint(testSize)
}

func typeText(s *studio, text string) {
	for _, r := range text {
		s.fieldText(r)
	}
}

func typePart(t *testing.T, s *studio, field, text string) {
	t.Helper()
	pressPart(t, s, field)
	typeText(s, text)
	s.execute(platform.KeyEnter, false)
	s.paint(testSize)
}

func partGet[T any](t *testing.T, s *studio, id int, comp core.ComponentID) *T {
	t.Helper()
	obj, ok := s.store().Lookup(worldtest.ID(id))
	if !ok {
		t.Fatal("missing object", id)
	}
	c, _ := s.store().Get(obj, comp).(*T)
	return c
}

// undoOne takes back exactly one step.
func undoOne(t *testing.T, s *studio) {
	t.Helper()
	if err := s.scene.Document.Undo(); err != nil {
		t.Fatal(err)
	}
	s.refresh(s.current().id)
	s.redraw()
	s.paint(testSize)
}

func light(t *testing.T, s *studio, id int) *gfx.SceneLight {
	t.Helper()
	return partGet[gfx.SceneLight](t, s, id, gfx.SceneLightComponentID)
}

func TestPartsFromSchemas(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 4)
	// Every authored or editor field that does something now shows, and none
	// that only the engine writes.
	for _, ct := range s.sharedParts() {
		for _, f := range ct.Schema().Fields {
			id := "part/" + ct.Name() + "/" + f.Name
			found := false
			s.parts.top = 0
			for more := true; more; more = s.rollParts(1) {
				s.paint(testSize)
				found = found || slices.ContainsFunc(s.buttons, func(b button) bool {
					return b.field == id || strings.HasPrefix(b.field, id+".") || b.field == id+"/add"
				})
			}
			if found != (f.Class.Revisioned() && s.counts(ct, &f)) {
				t.Errorf("%s: shown %v, class %v", id, found, f.Class)
			}
		}
	}
	typePart(t, s, "part/physics.ragdoll/doll", "Knight é")
	if d := partGet[ragdoll.Ragdoll](t, s, 4, ragdoll.RagdollComponentID); d.Doll.String() != "Knight é" {
		t.Errorf("text %q: %s", d.Doll, s.status)
	}
	undoOne(t, s)
	typePart(t, s, "part/worldtest.body/position.y", "1.5*2")
	typePart(t, s, "part/worldtest.body/mass", "10/4")
	body := partGet[worldtest.Body](t, s, 4, worldtest.BodyComponentID)
	if body.Position != (vec{0, 3, 0}) || body.Mass != 2.5 {
		t.Errorf("%+v: %s", body, s.status)
	}
	typePart(t, s, "part/worldtest.body/folder", "3*4")
	if body.Folder != 12 {
		t.Errorf("a sum in a whole number gave %d: %s", body.Folder, s.status)
	}
	typePart(t, s, "part/worldtest.body/folder", "5/2")
	if body.Folder != 12 || s.componentGesture() == nil || !strings.Contains(s.status, "whole number") {
		t.Errorf("5/2 gave %d: %s", body.Folder, s.status)
	}
	s.execute(platform.KeyEscape, false)
	typePart(t, s, "part/worldtest.body/mass", "-1")
	if body.Mass != 2.5 || !strings.Contains(s.status, "0 or more") {
		t.Errorf("mass %v: %s", body.Mass, s.status)
	}
	s.execute(platform.KeyEscape, false)

	// Tab types on in the next field, also when that is below the fold.
	pressPart(t, s, "part/worldtest.body/position.z")
	typeText(s, "7")
	s.execute(platform.KeyTab, false)
	g := s.componentGesture()
	if body.Position[2] != 7 || g == nil || !g.typing || g.part.whole.Name != "folder" {
		t.Errorf("Tab went to %+v", g)
	}
	s.execute(platform.KeyEscape, false)

	// References to objects are picked by name.
	pressPart(t, s, "part/physics.joint/other")
	typeText(s, "spo")
	s.execute(platform.KeyEnter, false)
	joint := partGet[physics.Joint](t, s, 4, physics.JointComponentID)
	if joint.Other != worldtest.ID(2) || partAt(t, s, "part/physics.joint/other").value != "Spot" {
		t.Errorf("joint to %v: %s", joint.Other, s.status)
	}
	pressPart(t, s, "part/physics.joint/kind")
	menuPress(t, s, "Hinge")
	if joint.Kind != 2 {
		t.Error("kind", joint.Kind)
	}
	pressPart(t, s, "part/physics.joint/limited")
	if !joint.Limited {
		t.Error("the switch did nothing", s.status)
	}
	undoOne(t, s)
	if joint = partGet[physics.Joint](t, s, 4, physics.JointComponentID); joint.Limited || joint.Kind != 2 {
		t.Errorf("one undo left %+v", joint)
	}
}

func TestPartLists(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 4)
	points := func() []core.Value {
		return arrayValues(core.ArrayValue(partGet[sim.CompoundShape](t, s, 4, sim.CompoundShapeComponentID).Points))
	}
	pressPart(t, s, "part/physics.compound/points/add")
	pressPart(t, s, "part/physics.compound/points/add")
	typePart(t, s, "part/physics.compound/points#2.x", "2+3")
	if p := points(); len(p) != 2 || p[1].Vec3()[0] != 5 || p[0].Vec3()[0] != 0 {
		t.Fatalf("%v: %s", p, s.status)
	}
	pressPart(t, s, "part/physics.compound/points#1/remove")
	if p := points(); len(p) != 1 || p[0].Vec3()[0] != 5 {
		t.Fatalf("%v: %s", p, s.status)
	}
	undoOne(t, s)
	if p := points(); len(p) != 2 {
		t.Fatalf("undo left %v", p)
	}
}

// The buttons of the last paint are in use until the next one.
func TestRemoveTwiceBeforeAPaint(t *testing.T) {
	twice := func(t *testing.T, e *studio, size image.Point, field string) {
		t.Helper()
		e.paint(size)
		for _, b := range e.buttons {
			if b.field == field && !b.disabled {
				e.hit(center(b.bounds), size, false)
				e.hit(center(b.bounds), size, false)
				e.paint(size)
				return
			}
		}
		t.Fatal("no control", field)
	}
	for _, item := range []int{1, 3} {
		s := partStudio(t)
		selectObjects(t, s, 4)
		const list = "part/physics.compound/points"
		for range 3 {
			pressPart(t, s, list+"/add")
		}
		field := fmt.Sprintf("%s#%d/remove", list, item)
		partAt(t, s, field)
		twice(t, s, testSize, field)
		if p := arrayValues(core.ArrayValue(partGet[sim.CompoundShape](t, s, 4, sim.CompoundShapeComponentID).Points)); len(p) != 2 {
			t.Errorf("item %d: %d of 3 are left", item, len(p))
		}
	}

	e, click := projectPanel(t)
	size := image.Pt(960, 600)
	e.openEffects()
	click("preview/copy")
	twice(t, e, size, "preview/remove")
	click("preview/key+")
	twice(t, e, size, "preview/delete")
	e.previewDoc = nil
	e.openCamera()
	click("preview/add")
	twice(t, e, size, "preview/remove")
}

func TestPartsOfSeveral(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 1, 2)
	for _, ct := range s.sharedParts() {
		if ct.ID() != gfx.SceneLightComponentID {
			t.Errorf("%s is not shared", ct.Name())
		}
	}
	for field, mixed := range map[string]bool{"intensity": true, "type": true, "range": false} {
		if v := partAt(t, s, "part/gfx.light/"+field).value; (v == "Mixed") != mixed {
			t.Errorf("%s shows %q", field, v)
		}
	}
	typePart(t, s, "part/gfx.light/intensity", "2*2.5")
	if light(t, s, 1).Intensity != 5 || light(t, s, 2).Intensity != 5 {
		t.Fatal(s.status)
	}
	undoOne(t, s)
	if light(t, s, 1).Intensity != 8 || light(t, s, 2).Intensity != 3 {
		t.Fatal("undo gave", light(t, s, 1).Intensity, light(t, s, 2).Intensity)
	}
	// Enter without typing must not write what the field shows.
	pressPart(t, s, "part/gfx.light/intensity")
	was := s.scene.Document.Revision()
	s.execute(platform.KeyEnter, false)
	if s.scene.Document.Revision() != was {
		t.Error("an untouched field was written")
	}
	// A relative drag keeps the difference.
	b := partAt(t, s, "part/gfx.light/intensity")
	at := center(b.bounds)
	s.hit(at, testSize, false)
	s.dragTo(at.Add(image.Pt(100, 0)), testSize)
	s.release()
	if a, c := light(t, s, 1).Intensity, light(t, s, 2).Intensity; math.Abs(float64(a-9)) > 1e-4 || math.Abs(float64(c-4)) > 1e-4 {
		t.Error("dragged to", a, c)
	}
	undoOne(t, s)

	selectObjects(t, s, 1, 5) // the second one is locked
	typePartRefused(t, s, "part/gfx.light/intensity", "locked")
}

func typePartRefused(t *testing.T, s *studio, field, why string) {
	t.Helper()
	was := s.scene.Document.Revision()
	pressPart(t, s, field)
	if s.drag != nil || s.scene.Document.Revision() != was || !strings.Contains(s.status, why) {
		t.Errorf("%s: no refusal, %s", field, s.status)
	}
}

func TestLightSliders(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 2)
	if b := partAt(t, s, "part/gfx.light/outer"); b.value != "30" || !strings.Contains(b.tip, "degrees") {
		t.Errorf("outer angle %q, %q", b.value, b.tip)
	}
	typePart(t, s, "part/gfx.light/outer", "90/2")
	if v := light(t, s, 2).Outer; math.Abs(float64(v)-math.Pi/4) > 1e-6 {
		t.Error("45 degrees gave", v)
	}
	b := partAt(t, s, "part/gfx.light/intensity/slider")
	s.hit(center(b.bounds), testSize, false)
	for i := range 10 {
		s.dragTo(center(b.bounds).Add(image.Pt(3*i, 0)), testSize)
	}
	if s.current().light.Intensity == 3 {
		t.Error("the view does not follow the slider")
	}
	if light(t, s, 2).Intensity != 3 {
		t.Error("the document changed before release")
	}
	s.dragTo(image.Pt(b.bounds.Max.X+50, b.bounds.Min.Y), testSize)
	s.release()
	if light(t, s, 2).Intensity != 100 {
		t.Error("the end of the slider gave", light(t, s, 2).Intensity, s.status)
	}
	undoOne(t, s)
	if light(t, s, 2).Intensity != 3 {
		t.Error("a slide is not one undo step")
	}
	// Escape drops a slide.
	s.hit(center(b.bounds), testSize, false)
	s.execute(platform.KeyEscape, false)
	if s.drag != nil || s.current().light.Intensity != 3 {
		t.Error("Escape kept", s.current().light.Intensity)
	}
	// The arrow keys move a slider that has the focus.
	partAt(t, s, "part/gfx.light/range/slider")
	s.access.focus = "part/gfx.light/range/slider"
	s.paint(testSize)
	s.execute(platform.KeyRight, false)
	if v := light(t, s, 2).Range; v <= 10 {
		t.Error("the right arrow gave", v, s.status)
	}
	if s.access.focus != "part/gfx.light/range/slider" {
		t.Error("the slider lost the focus")
	}
}

// The arrow keys reach both ends of a short slider.
func TestArrowsMoveShortSlider(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 1)
	s.changeParts("Add", func(w entityEdit) error { w.put(world.SceneComponent{Name: "gfx.sun"}); return nil })
	typePart(t, s, "part/gfx.sun/ambient", "1")
	partAt(t, s, "part/gfx.sun/ambient/slider")
	s.access.focus = "part/gfx.sun/ambient/slider"
	for range 25 {
		s.paint(testSize)
		s.execute(platform.KeyRight, false)
	}
	if b := partAt(t, s, "part/gfx.sun/ambient"); b.value != "2" {
		t.Error("the right arrow stops at", b.value)
	}
	for _, r := range []slideRange{{0, 2, 1}, {0, 1.5, 1}, {-3, 3, 1}, {0, 10, 1}, {0, 25, 1}, {0, 1000, 1}, {0, .3, 1}} {
		for _, scale := range []float64{1, 180 / math.Pi} {
			for v := r.lo; v < r.hi-(r.hi-r.lo)/100; {
				next := r.round(r.at(r.share(v)+1./50), scale)
				if next <= v {
					t.Errorf("%v, scale %v: stuck at %v", r, scale, v)
					break
				}
				v = next
			}
		}
	}
}

func TestPartReset(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 1, 2)
	partAt(t, s, "part/gfx.light/range")
	if slices.ContainsFunc(s.buttons, func(b button) bool { return b.field == "part/gfx.light/range/reset" }) {
		t.Error("a default value offers a reset")
	}
	pressPart(t, s, "part/gfx.light/intensity/reset")
	if light(t, s, 1).Intensity != 1 || light(t, s, 2).Intensity != 1 {
		t.Fatal(s.status)
	}
	undoOne(t, s)
	pressPart(t, s, "part/gfx.light/menu")
	menuPress(t, s, "Reset all")
	if *light(t, s, 1) != gfx.DefaultSceneLight() || *light(t, s, 2) != gfx.DefaultSceneLight() {
		t.Fatal(s.status)
	}
	undoOne(t, s)
	if light(t, s, 1).Intensity != 8 || light(t, s, 2).Type != 1 {
		t.Fatal("undo")
	}
	selectObjects(t, s, 2)
	pressPart(t, s, "lane/reset/Position")
	if n := s.current(); n.local != (vec{}) {
		t.Fatal(n.local, s.status)
	}
	undoOne(t, s)
	if n := s.current(); n.local != (vec{2, 0, 0}) {
		t.Fatal(n.local)
	}
}

func TestAddAndRemoveParts(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 3)
	pressPart(t, s, "part/add")
	l := s.menu.body.(*listBox)
	for _, it := range l.items {
		for _, bad := range []string{"world.", "map2d.", "worlds.", "gameplay.", "physics.compound"} {
			if strings.HasPrefix(it.words, bad) {
				t.Error("internal component offered:", it.words)
			}
		}
	}
	typeText(s, "rigid")
	s.paint(testSize)
	if got := l.rows(); len(got) != 1 || got[0].label != "Rigid body" {
		t.Fatalf("%+v", got)
	}
	s.execute(platform.KeyEnter, false)
	if s.menu != nil || partGet[physics.RigidBody](t, s, 3, physics.RigidBodyComponentID) == nil || partGet[physics.Collider](t, s, 3, physics.ColliderComponentID) == nil {
		t.Fatal("no body with its collider:", s.status)
	}
	partAt(t, s, "part/physics.body/mass")
	was := s.scene.Document.Revision()
	pressPart(t, s, "part/physics.collider/menu")
	menuPress(t, s, "Remove")
	if s.scene.Document.Revision() != was || !strings.Contains(s.status, "Rigid body needs collider") {
		t.Error("removed what the body needs:", s.status)
	}
	pressPart(t, s, "part/physics.body/menu")
	menuPress(t, s, "Remove")
	if partGet[physics.RigidBody](t, s, 3, physics.RigidBodyComponentID) != nil {
		t.Error(s.status)
	}
	undoOne(t, s)
	undoOne(t, s)
	if len(s.sharedParts()) != 0 {
		t.Error("one undo did not take the added pair away")
	}
	// The transform stays.
	pressPart(t, s, "part/world.transform/menu")
	if !slices.ContainsFunc(s.menu.items, func(it popupItem) bool { return it.label == "Remove" && it.off }) {
		t.Error("the transform can be removed")
	}
	s.execute(platform.KeyEscape, false)
	ct, _ := s.store().Types().ByID(world.TransformComponentID)
	was = s.scene.Document.Revision()
	if s.removePart(ct); s.scene.Document.Revision() != was {
		t.Error("the transform was removed")
	}
	// A scene has one fog.
	pressPart(t, s, "part/add")
	typeText(s, "fog")
	s.execute(platform.KeyEnter, false)
	selectObjects(t, s, 1)
	pressPart(t, s, "part/add")
	for _, it := range s.menu.body.(*listBox).items {
		if it.words == "gfx.fog" || it.words == "gfx.light" {
			t.Error("offered again:", it.words)
		}
	}
	s.execute(platform.KeyEscape, false)
	selectObjects(t, s, 5)
	was = s.scene.Document.Revision()
	pressPart(t, s, "part/add")
	typeText(s, "mesh")
	s.execute(platform.KeyEnter, false)
	if s.scene.Document.Revision() != was || !strings.Contains(s.status, "locked") {
		t.Error("changed a locked object:", s.status)
	}
}

func TestCopyPart(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 1)
	pressPart(t, s, "part/gfx.light/menu")
	if !slices.ContainsFunc(s.menu.items, func(it popupItem) bool { return it.label == "Paste" && it.off }) {
		t.Error("Paste is on with nothing copied")
	}
	menuPress(t, s, "Copy")
	selectObjects(t, s, 2, 3)
	pressPart(t, s, "part/world.transform/menu")
	menuPress(t, s, "Paste light")
	for _, id := range []int{2, 3} {
		if l := light(t, s, id); l == nil || *l != *light(t, s, 1) {
			t.Fatalf("%d has %+v: %s", id, l, s.status)
		}
	}
	undoOne(t, s)
	if light(t, s, 3) != nil || light(t, s, 2).Intensity != 3 {
		t.Error("one undo did not take the paste back")
	}
}

func TestColourPicker(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 1)
	open := func(field string) *colourBox {
		t.Helper()
		pressPart(t, s, field)
		c, ok := s.menu.body.(*colourBox)
		if !ok {
			t.Fatal("no picker", s.status)
		}
		return c
	}
	was := light(t, s, 1).Color
	c := open("part/gfx.light/color")
	if fieldExists(s, "menu/colour/alpha") {
		t.Error("a colour without alpha has a slider for it")
	}
	s.hit(center(c.parts[0]), testSize, false)
	for i := range 20 {
		s.dragTo(center(c.parts[0]).Add(image.Pt(i, -i)), testSize)
		s.paint(testSize)
	}
	if s.current().light.Color == was || light(t, s, 1).Color != was {
		t.Error("the preview is not live, or it is in the document")
	}
	s.release()
	s.paint(testSize)
	now := light(t, s, 1).Color
	if now == was || math.Abs(float64(max(now[0], now[1], now[2])-4)) > .01 {
		t.Error("the drag did not keep the strength:", now)
	}
	if s.menu == nil {
		t.Fatal("the picker closed")
	}
	// Down in brightness and up again keeps the hue.
	hue := c.at
	s.hit(center(c.parts[1]), testSize, false)
	s.dragTo(c.parts[1].Max.Add(image.Pt(0, 20)), testSize)
	s.dragTo(image.Pt(c.parts[1].Min.X, c.parts[1].Min.Y-20), testSize)
	s.release()
	s.paint(testSize)
	if math.Abs(c.at.h-hue.h) > .001 || math.Abs(c.at.s-hue.s) > .001 {
		t.Errorf("hue %+v became %+v", hue, c.at)
	}
	s.execute(platform.KeyEscape, false)
	if s.menu != nil {
		t.Error("Escape left the picker open")
	}
	for light(t, s, 1).Color != was {
		undoOne(t, s)
	}
	if s.scene.Document.Undo() == nil {
		t.Error("more undo steps than drags")
	}

	c = open("part/gfx.mesh_instance/color")
	typeText(s, "00ff00")
	s.execute(platform.KeyEnter, false)
	s.paint(testSize)
	mesh := func() [4]float32 {
		return partGet[gfx.MeshInstance](t, s, 1, gfx.MeshInstanceComponentID).Color
	}
	if mesh() != [4]float32{0, 1, 0, .5} {
		t.Error("hex gave", mesh(), s.status)
	}
	s.hit(image.Pt(center(c.parts[2]).X, c.parts[2].Max.Y-1), testSize, false)
	s.dragTo(image.Pt(center(c.parts[2]).X, c.parts[2].Max.Y+9), testSize)
	s.release()
	if mesh() != [4]float32{0, 1, 0, 0} {
		t.Error("alpha gave", mesh(), s.status)
	}
	s.paint(testSize)
	s.execute(platform.KeyTab, false)
	s.execute(platform.KeyDown, false)
	if m := mesh(); m[1] == 1 && m[3] == 0 && c.focus == 1 {
		t.Error("the arrow keys do nothing", m)
	}
	s.paint(testSize)
	typeText(s, "zz")
	was2 := s.scene.Document.Revision()
	s.execute(platform.KeyEnter, false)
	if s.scene.Document.Revision() != was2 || !strings.Contains(s.status, "hex") {
		t.Error("accepted zz:", s.status)
	}
}

func fieldExists(s *studio, field string) bool {
	return slices.ContainsFunc(s.buttons, func(b button) bool { return b.field == field })
}

func TestHSV(t *testing.T) {
	for r := 0; r <= 255; r += 51 {
		for g := 0; g <= 255; g += 51 {
			for b := 0; b <= 255; b += 51 {
				x, y, z := float64(r)/255, float64(g)/255, float64(b)/255
				a, c, d := toHSV(x, y, z).rgb()
				if math.Abs(a-x)+math.Abs(c-y)+math.Abs(d-z) > 1e-9 {
					t.Fatalf("%v %v %v came back as %v %v %v", x, y, z, a, c, d)
				}
			}
		}
	}
}

func TestRenameInPlace(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 1)
	typePart(t, s, "object/name", "Lâmpada 2")
	if s.current().name != "Lâmpada 2" || s.drag != nil {
		t.Fatal(s.current().name, s.status)
	}
	undoOne(t, s)
	if s.current().name != "Lamp" {
		t.Fatal("undo gave", s.current().name)
	}
	pressPart(t, s, "object/name")
	s.execute(platform.KeyEnd, false)
	s.execute(platform.KeyBackspace, false)
	typeText(s, "a")
	s.hit(image.Pt(s.size.X-3, 200), testSize, false) // a press elsewhere accepts
	if s.current().name != "Lama" {
		t.Error(s.current().name, s.status)
	}
	pressPart(t, s, "object/name")
	typeText(s, "x")
	s.execute(platform.KeyEscape, false)
	if s.current().name != "Lama" {
		t.Error("Escape renamed")
	}
	selectObjects(t, s, 1, 2)
	if fieldExists(s, "object/name") {
		t.Error("several objects have one name to type")
	}
}

func TestTips(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 2)
	now := time.Now()
	b := partAt(t, s, "part/gfx.light/range")
	s.mouse = center(b.bounds)
	step := func(after time.Duration, pressed bool) {
		now = now.Add(after)
		s.stepTip(now, pressed)
	}
	step(0, false)
	s.paint(testSize)
	step(300*time.Millisecond, false)
	if s.tips.shown || s.painted.X == 0 {
		t.Fatal("too early, or it paints while it waits")
	}
	step(300*time.Millisecond, false)
	if !s.tips.shown || s.painted.X != 0 {
		t.Fatal("no tip")
	}
	s.paint(testSize)
	step(time.Second, false)
	if s.painted.X == 0 {
		t.Error("a tip that shows keeps painting")
	}
	step(0, true)
	s.paint(testSize)
	step(time.Second, false)
	if s.tips.shown {
		t.Error("it came back under a pointer that pressed")
	}
	// The name of a field has the tip too, and so has the focus.
	s.mouse = image.Pt(s.parts.r.Min.X+pad+4, center(b.bounds).Y)
	step(0, false)
	step(time.Second, false)
	if !s.tips.shown || !strings.HasPrefix(s.tips.at.text, "Range\n") {
		t.Errorf("%+v", s.tips.at)
	}
	s.access.focus = "part/gfx.light/intensity"
	s.paint(testSize)
	step(0, false)
	s.paint(testSize)
	step(time.Second, false)
	if !s.tips.shown || !strings.HasPrefix(s.tips.at.text, "Strength\n") {
		t.Errorf("%+v", s.tips.at)
	}
	for _, size := range []image.Point{{960, 600}, {1280, 800}} {
		s.paint(size)
	}
}

// The list must not overlap or cut anything, at any place of the scroll.
func TestPartsFit(t *testing.T) {
	s := partStudio(t)
	for _, size := range []image.Point{{960, 600}, {1280, 800}} {
		for _, ids := range [][]int{{1}, {3}, {4}, {1, 2}} {
			selectObjects(t, s, ids...)
			s.parts.top = 0
			for more := true; more; more = s.rollParts(1) {
				s.paint(size)
				_, _, dock := s.docks(size)
				var in []button
				for _, b := range s.buttons {
					if b.bounds.Overlaps(dock) {
						in = append(in, b)
					}
				}
				for i, b := range in {
					if !b.bounds.In(dock) {
						t.Errorf("%v: %s leaves the panel", size, b.field)
					}
					if b.name == "" && b.key == 0 {
						t.Errorf("%s has no name", b.field)
					}
					for _, other := range in[:i] {
						if b.bounds.Overlaps(other.bounds) {
							t.Errorf("%v: %s overlaps %s", size, b.field, other.field)
						}
					}
				}
			}
			for _, b := range []string{"part/add"} {
				pressPart(t, s, b)
				s.paint(size)
				s.closeMenu()
			}
		}
	}
}

func TestPartsScroll(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 4)
	at := center(s.parts.r)
	s.scrollView(at, 1)
	if s.parts.top != 2 {
		t.Fatal("the wheel moved to", s.parts.top)
	}
	for range 8 {
		s.scrollView(at, .125) // a touchpad
	}
	if s.parts.top != 4 {
		t.Fatal("small steps", s.parts.top)
	}
	for range 200 {
		s.scrollView(at, 1)
	}
	if s.parts.top != s.parts.last || s.parts.top == 0 {
		t.Error("the end is", s.parts.top, s.parts.last)
	}
	// Keyboard focus walks the whole list.
	s.parts.top = 0
	s.redraw()
	s.paint(testSize)
	s.access.focus = "part/world.transform/menu"
	s.paint(testSize)
	for range 400 {
		if s.access.focus == "part/add" {
			break
		}
		s.execute(platform.KeyTab, false)
		s.paint(testSize)
	}
	if s.access.focus != "part/add" || s.parts.top != s.parts.last {
		t.Error("the focus stopped at", s.access.focus, s.parts.top, s.parts.last)
	}
	// A fold hides the fields, and stays for the next object.
	pressPart(t, s, "part/physics.joint")
	if fieldExists(s, "part/physics.joint/kind") {
		t.Error("folded fields show")
	}
	selectObjects(t, s, 1)
	if s.parts.top != 0 {
		t.Error("another object starts scrolled")
	}
	selectObjects(t, s, 4)
	partAt(t, s, "part/physics.joint")
	if fieldExists(s, "part/physics.joint/kind") {
		t.Error("the fold was forgotten")
	}
}

func TestPlainWords(t *testing.T) {
	for _, c := range [][4]string{
		{"Wait is how long the NPC stands at each stop.", "wait", "Wait", "Wait is how long the NPC stands at each stop."},
		{"Doll names the description in [Config.Dolls]; empty cannot fall.", "doll", "Doll", "Doll names the description in Config.Dolls; empty cannot fall."},
		{"OtherAnchor is its place. It is cut off in the", "other_anchor", "Other anchor", "Other anchor is its place."},
		{"", "x", "X", ""},
	} {
		if got := plainDoc(c[0], c[1], c[2]); got != c[3] {
			t.Errorf("%q", got)
		}
	}
}

func TestSumsElsewhere(t *testing.T) {
	if d, err := typedDuration("1.5*2"); err != nil || d != 3*time.Second {
		t.Error(d, err)
	}
	if d, err := typedDuration("800ms"); err != nil || d != 800*time.Millisecond {
		t.Error(d, err)
	}
	if n, err := typedWhole("12*2"); err != nil || n != 24 {
		t.Error(n, err)
	}
	for _, bad := range []string{"", "5/2", "x", "1/0"} {
		if n, err := typedWhole(bad); err == nil {
			t.Error(bad, "gave", n)
		}
	}
}

// The 2D inspector steps its values, and a click on the number types it.
func TestTypeIn2D(t *testing.T) {
	s := partStudio(t)
	s.execute(keyFlat, false)
	s.execute(platform.KeyN, true) // a tile
	s.paint(testSize)
	const field = "physics.collider/half_extents.x"
	find := func() button {
		t.Helper()
		s.fieldTop = 0
		for range 10 {
			s.paint(testSize)
			for _, b := range s.buttons {
				if b.field == field+"/value" {
					return b
				}
			}
			s.fieldTop += s.fieldPage
		}
		t.Fatal("no field", s.status)
		return button{}
	}
	half := func() float32 {
		obj, _ := s.store().Lookup(s.current().id)
		return s.store().Get(obj, physics.ColliderComponentID).(*physics.Collider).HalfExtents[0]
	}
	was := half()
	for _, c := range []struct {
		text string
		want float32
	}{{"1.5*2", 3}, {"9/4", 2.25}} {
		s.hit(center(find().bounds), testSize, false)
		s.release()
		typeText(s, c.text)
		s.execute(platform.KeyEnter, false)
		if half() != c.want {
			t.Fatalf("%s gave %v: %s", c.text, half(), s.status)
		}
	}
	undoOne(t, s)
	undoOne(t, s)
	if half() != was {
		t.Error("two undos gave", half(), "not", was)
	}
	s.hit(center(find().bounds), testSize, false)
	typeText(s, "-4")
	s.execute(platform.KeyEnter, false)
	if half() != was {
		t.Error("a negative size was taken")
	}
	s.execute(platform.KeyEscape, false)
}

func TestPreviewLightSlider(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	a.key(platform.KeyH, false, 1)
	c := &a.s.char
	for _, b := range a.s.buttons {
		if b.field != "light/pitch/slider" {
			continue
		}
		a.s.hit(center(b.bounds), a.size, false)
		a.s.dragTo(image.Pt(b.bounds.Max.X+30, b.bounds.Min.Y), a.size)
		a.s.release()
		if l := c.mesh.lighting.settings(); l.pitch != 90 || a.s.drag != nil || c.ed.Dirty() {
			t.Fatal(l, a.s.drag, c.ed.Dirty())
		}
		return
	}
	t.Fatal("no slider")
}
