package studio

import (
	"bytes"
	"image"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func hasPart(s *studio, field string) bool {
	s.parts.top = 0
	for more := true; more; more = s.rollParts(1) {
		s.paint(testSize)
		if slices.ContainsFunc(s.buttons, func(b button) bool { return b.field == field }) {
			return true
		}
	}
	return false
}

// Every rule names fields and choices that exist, so that a renamed one does
// not leave a field hidden for good.
func TestShownWhen(t *testing.T) {
	types := map[string]core.ComponentSchema{}
	for _, s := range []core.ComponentSchema{gfx.SceneLight{}.Schema(), gfx.Sun{}.Schema(), gfx.SceneFog{}.Schema(), gfx.SceneLens{}.Schema()} {
		types[s.Name] = s
	}
	for _, ct := range []world.ComponentType{world.Define[physics.Collider](physics.DefaultCollider()), world.Define[physics.Joint](physics.DefaultJoint()), world.Define[gfx.SceneLight](gfx.DefaultSceneLight())} {
		types[ct.Name()] = *ct.Schema()
	}
	find := func(component, field string) *core.FieldSchema {
		s := types[component]
		i := slices.IndexFunc(s.Fields, func(f core.FieldSchema) bool { return f.Name == field })
		if i < 0 {
			t.Errorf("%s has no field %s", component, field)
			return nil
		}
		return &s.Fields[i]
	}
	for id, rule := range shownWhen {
		component, field, _ := strings.Cut(id, "/")
		find(component, field)
		for c := range strings.FieldsSeq(strings.ReplaceAll(rule, " or ", " ")) {
			at := strings.IndexAny(c, "=>")
			f := find(component, c[:at])
			if f == nil || c[at] == '>' {
				continue
			}
			known := strings.Split(f.Enum, "|")
			if f.Kind == core.KindBool {
				known = []string{"on", "off"}
			}
			for v := range strings.SplitSeq(c[at+1:], "|") {
				if !slices.Contains(known, v) {
					t.Errorf("%s: %s has no choice %s in %v", id, c[:at], v, known)
				}
			}
		}
	}
}

func TestOnlyFieldsThatCount(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 1)
	if hasPart(s, "part/gfx.light/inner") || hasPart(s, "part/gfx.light/width") {
		t.Fatal("a point light shows an angle or a size")
	}
	s.setPart(partKey{comp: gfx.SceneLightComponentID, field: 1}, "", func(core.Value) (core.Value, error) { return core.UintValue(1), nil })
	if !hasPart(s, "part/gfx.light/inner") || hasPart(s, "part/gfx.light/width") {
		t.Fatal("a spot light", s.status)
	}
	s.setPart(partKey{comp: gfx.SceneLightComponentID, field: 1}, "", func(core.Value) (core.Value, error) { return core.UintValue(3), nil })
	if hasPart(s, "part/gfx.light/inner") || !hasPart(s, "part/gfx.light/width") || hasPart(s, "part/gfx.light/height") {
		t.Fatal("a disc", s.status)
	}
	// Two kinds together show what either of them uses.
	selectObjects(t, s, 1, 2)
	if !hasPart(s, "part/gfx.light/inner") || !hasPart(s, "part/gfx.light/width") {
		t.Fatal("a disc and a spot")
	}
}

func TestInspectorSearch(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 4)
	pressPart(t, s, "inspector/search")
	typeText(s, "swing")
	s.paint(testSize)
	if hasPart(s, "part/physics.joint/swing") {
		t.Fatal("found a value that does nothing on a fixed joint")
	}
	s.execute(platform.KeyA, true)
	typeText(s, "break for")
	if !hasPart(s, "part/physics.joint/break_force") || hasPart(s, "part/physics.joint/kind") || hasPart(s, "part/physics.ragdoll") || hasPart(s, slotID(positionX)) {
		t.Fatal("search", s.parts.search)
	}
	if s.current().id != worldtest.ID(4) || s.scene.Document.Dirty() {
		t.Fatal("typing reached the scene")
	}
	s.execute(platform.KeyA, true)
	typeText(s, "ragdoll")
	if !hasPart(s, "part/physics.ragdoll/doll") {
		t.Fatal("the name of a component finds its values")
	}
	s.execute(platform.KeyA, true)
	typeText(s, "nothing here")
	s.paint(testSize)
	s.execute(platform.KeyEscape, false)
	if s.parts.search.open || !hasPart(s, slotID(positionX)) {
		t.Fatal("Esc")
	}
}

func TestPartOrder(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 1)
	names := func() (out []string) {
		for _, ct := range s.sharedParts() {
			out = append(out, ct.Name())
		}
		return out
	}
	if got := names(); !slices.Equal(got, []string{"gfx.mesh_instance", "gfx.light"}) {
		t.Fatal(got)
	}
	pressPart(t, s, "part/gfx.light/menu")
	menuPress(t, s, "Keep on top")
	if got := names(); got[0] != "gfx.light" || s.scene.Document.Dirty() {
		t.Fatal(got)
	}
	pressPart(t, s, "part/gfx.light/menu")
	menuPress(t, s, "Back to its usual place")
	if got := names(); got[0] != "gfx.mesh_instance" {
		t.Fatal(got)
	}
}

// Play changes the running copy with the same controls, and Keep changes
// offers what was changed by hand.
func TestInspectorInPlay(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 1)
	before := snapshotOf(t, s)
	s.execute(keyPlay, false)
	s.paint(testSize)
	if s.play == nil {
		t.Fatal(s.status)
	}
	typePart(t, s, "part/gfx.light/intensity", "20")
	if light(t, s, 1).Intensity != 20 || !strings.Contains(s.status, "running copy") {
		t.Fatal(light(t, s, 1).Intensity, s.status)
	}
	// The game goes on while a number is typed: the other axes stay its own.
	pressPart(t, s, slotID(positionX))
	obj, _ := s.store().Lookup(worldtest.ID(1))
	tr := s.store().Get(obj, world.TransformComponentID).(*world.Transform)
	tr.Position[1] = 7
	typeText(s, "3")
	s.execute(platform.KeyEnter, false)
	if tr.Position != (vec{3, 7, 0}) {
		t.Fatal(tr.Position, s.status)
	}
	// A drag shows at once, and Esc takes it back.
	b := partAt(t, s, "part/gfx.light/range")
	was := light(t, s, 1).Range
	s.hit(center(b.bounds), testSize, false)
	s.dragTo(center(b.bounds).Add(image.Pt(40, 0)), testSize)
	if light(t, s, 1).Range == was {
		t.Fatal("the drag does not show", s.status)
	}
	s.execute(platform.KeyEscape, false)
	if light(t, s, 1).Range != was || s.play == nil {
		t.Fatal("Esc", light(t, s, 1).Range, was)
	}
	// A list opens too.
	pressPart(t, s, "part/gfx.light/type")
	if s.menu == nil {
		t.Fatal("no list", s.status)
	}
	menuPress(t, s, "Spot")
	if light(t, s, 1).Type != 1 {
		t.Fatal(s.status)
	}
	// What an object is made of stays.
	if b := partAt(t, s, "part/add"); !b.disabled || b.unavailable == nil {
		t.Error("components can be added during Play")
	}
	pressPart(t, s, "part/gfx.light/menu")
	if i := slices.IndexFunc(s.menu.items, func(it popupItem) bool { return it.label == "Remove" }); !s.menu.items[i].off {
		t.Error("components can be removed during Play")
	}
	s.closeMenu()
	s.execute(keyPlay, false)
	if s.play != nil || !bytes.Equal(before, snapshotOf(t, s)) {
		t.Fatal("Play changed the scene")
	}
	if s.kept == nil || s.kept.yours != 3 {
		t.Fatalf("kept %+v", s.kept)
	}
	s.keepChanges()
	if l := light(t, s, 1); l.Intensity != 20 || l.Type != 1 {
		t.Fatal(l, s.status)
	}
	undoOne(t, s)
	if light(t, s, 1).Intensity != 8 {
		t.Fatal("undo")
	}
}

func TestInspectorLock(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 1)
	pressPart(t, s, "inspector/lock")
	selectObjects(t, s, 2)
	typePart(t, s, "part/gfx.light/intensity", "9")
	if light(t, s, 1).Intensity != 9 || light(t, s, 2).Intensity != 3 || s.current().id != worldtest.ID(2) {
		t.Fatal(s.status)
	}
	typePart(t, s, slotID(positionX), "5")
	if n, _ := s.find(worldtest.ID(1)); n.local[0] != 5 || s.current().local[0] != 2 {
		t.Fatal(n.local, s.current().local, s.status)
	}
	s.selected, s.group = -1, nil
	s.paint(testSize)
	if !hasPart(s, "part/gfx.light/intensity") {
		t.Fatal("the lock went with the selection")
	}
	pressPart(t, s, "inspector/lock")
	selectObjects(t, s, 3)
	if hasPart(s, "part/gfx.light/intensity") {
		t.Fatal("still locked")
	}
	// The lock ends with its object.
	selectObjects(t, s, 1)
	pressPart(t, s, "inspector/lock")
	s.execute(platform.KeyDelete, false)
	selectObjects(t, s, 2)
	if s.subject().id != worldtest.ID(2) {
		t.Fatal("locked to nothing")
	}
}

// cubes has a cube of one metre for every mesh.
type cubes struct{ assets.Registry }

func (cubes) Request(assets.ScopeID, assets.GUID, assets.Kind) (h assets.Handle, err error) {
	return h, nil
}
func (cubes) Release(assets.ScopeID, assets.Handle) error { return nil }
func (cubes) Status(assets.Handle) assets.Status {
	return assets.Status{State: assets.StateReady, Revision: 1}
}
func (cubes) Mesh(assets.Handle) (*assets.Mesh, bool) {
	m := &assets.Mesh{}
	m.Bounds.Min, m.Bounds.Max = [3]float32{-.5, -.5, -.5}, [3]float32{.5, .5, .5}
	return m, true
}

// The size in metres is that of the object the inspector is locked to.
func TestInspectorLockSize(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 1, 3)
	ct, _ := s.store().Types().ByName("gfx.mesh_instance")
	s.changeParts("Add", func(w entityEdit) error { w.put(s.newPart(ct.Name())); return nil })
	s.view.meshes.loaded, s.view.meshes.reg = map[uuid.UUID]*meshState{}, cubes{}
	scale := func(id int) [3]float32 { return partGet[world.Transform](t, s, id, world.TransformComponentID).Scale }
	selectObjects(t, s, 1)
	s.setPart(partKey{comp: world.TransformComponentID, field: 3}, "", func(core.Value) (core.Value, error) { return core.Vec3Value([3]float32{5, 5, 5}), nil })
	pressPart(t, s, "inspector/lock")
	selectObjects(t, s, 3)
	if b := partAt(t, s, "lane/size/Width/value"); b.value != "5" {
		t.Error("width", b.value)
	}
	pressPart(t, s, "lane/size/Width/value")
	s.numberInput(core.InputEvent{Kind: core.InputText, X: '4'}, 0, 0, false)
	s.numberInput(core.InputEvent{Kind: core.InputPress, Device: core.DeviceKeyboard, Code: platform.KeyEnter}, 0, 0, false)
	if scale(1) != [3]float32{4, 5, 5} || scale(3) != [3]float32{1, 1, 1} {
		t.Error("scales", scale(1), scale(3), s.status)
	}
	s.selected, s.group = -1, nil
	if b := partAt(t, s, "lane/size/Width/value"); b.value != "4" {
		t.Error("width with nothing selected", b.value)
	}
}

func TestPointAtReference(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 4)
	other := func() uuid.UUID { return partGet[physics.Joint](t, s, 4, physics.JointComponentID).Other }
	const field = "part/physics.joint/other"
	if hasPart(s, field+"/open") {
		t.Fatal("a way to nothing")
	}
	pressPart(t, s, field+"/point")
	s.hit(rowOf(t, s, 4), testSize, false)
	s.release()
	if other() != (uuid.UUID{}) || s.points() == nil || s.status != s.failed {
		t.Fatal("pointed at itself", s.status)
	}
	s.execute(platform.KeyEscape, false)
	if s.points() != nil || s.current().id != worldtest.ID(4) {
		t.Fatal("Esc", s.status)
	}
	pressPart(t, s, field+"/point")
	s.hit(rowOf(t, s, 2), testSize, false)
	s.release()
	if other() != worldtest.ID(2) || s.current().id != worldtest.ID(4) || s.points() != nil {
		t.Fatal(other(), s.status)
	}
	undoOne(t, s)
	if other() != (uuid.UUID{}) {
		t.Fatal("undo")
	}
	// The same in the view.
	pressPart(t, s, field+"/point")
	n, _ := s.find(worldtest.ID(3))
	s.selectAt(slices.IndexFunc(s.nodes, func(o node) bool { return o.id == n.id }), image.Pt(600, 400), testSize, false)
	if other() != worldtest.ID(3) || s.current().id != worldtest.ID(4) {
		t.Fatal(other(), s.status)
	}
	pressPart(t, s, field+"/open")
	if s.current().id != worldtest.ID(3) {
		t.Fatal("open", s.status)
	}
	// A mesh comes from the object that draws it.
	selectObjects(t, s, 1)
	s.setPart(partKey{comp: gfx.MeshInstanceComponentID, field: 1}, "", func(core.Value) (core.Value, error) { return core.UUIDValue(basicShapes[1].mesh), nil })
	s.addPart(func() *world.ComponentType {
		selectObjects(t, s, 3)
		ct, _ := s.store().Types().ByID(gfx.MeshInstanceComponentID)
		return ct
	}())
	pressPart(t, s, "part/gfx.mesh_instance/mesh/point")
	s.hit(rowOf(t, s, 1), testSize, false)
	if m := partGet[gfx.MeshInstance](t, s, 3, gfx.MeshInstanceComponentID); m.Mesh != basicShapes[1].mesh {
		t.Fatal(m.Mesh, s.status)
	}
}

func TestShapePictures(t *testing.T) {
	s := partStudio(t)
	for _, shape := range basicShapes {
		img := s.shapePicture(shape.mesh)
		if img == nil || !slices.ContainsFunc(img.Pix, func(v uint8) bool { return v != 0 }) {
			t.Error("no picture of", shape.name)
		}
	}

	// Files get their pictures too, without the assets panel.
	s, a := libraryStudio(t, map[string][]byte{"gold.material": []byte(testMaterial)})
	until(t, s, a, "files", func() bool { return len(s.library.items) > 0 })
	addCube(t, s, vec{4, 0, 2})
	pressPart(t, s, "part/gfx.mesh_instance/material")
	until(t, s, a, "picture", func() bool {
		s.paint(testSize)
		s.pollAssetPanel()
		pic := s.parts.pictures.thumbs["assets/gold.material"]
		return pic != nil && pic.img != nil
	})
	if s.assetsShown() {
		t.Error("the list opened the assets panel")
	}
}

func TestJoinedScale(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 1)
	typePart(t, s, slotID(scaleY), "2")
	pressPart(t, s, "lane/join")
	typePart(t, s, slotID(scaleX), "3")
	if n := s.current(); n.size != (vec{3, 6, 3}) {
		t.Fatal(n.size, s.status)
	}
	undoOne(t, s)
	if n := s.current(); n.size != (vec{1, 2, 1}) {
		t.Fatal("one step", n.size)
	}
	b := partAt(t, s, slotID(scaleZ))
	s.hit(center(b.bounds), testSize, false)
	s.dragTo(center(b.bounds).Add(image.Pt(100, 0)), testSize)
	s.release()
	if n := s.current(); n.size.Sub(vec{2, 4, 2}).Len() > 1e-4 {
		t.Fatal("drag", n.size)
	}
	pressPart(t, s, "lane/join")
	typePart(t, s, slotID(scaleX), "1")
	if n := s.current(); n.size.Sub(vec{1, 4, 2}).Len() > 1e-4 {
		t.Fatal("apart", n.size)
	}
}

func TestRecentColours(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 2)
	pressPart(t, s, "part/gfx.light/color")
	typeText(s, "FF0000")
	s.execute(platform.KeyEnter, false)
	s.paint(testSize)
	typeText(s, "00FF00")
	s.execute(platform.KeyEnter, false)
	s.paint(testSize)
	// One visit to the picker leaves one colour.
	if len(s.parts.colours) != 1 || s.parts.colours[0] != ([3]float32{0, 1, 0}) {
		t.Fatal(s.parts.colours)
	}
	s.closeMenu()
	selectObjects(t, s, 1)
	pressPart(t, s, "part/gfx.light/color")
	pressPart1(t, s, "menu/colour/recent/#00FF00")
	if c := light(t, s, 1).Color; c != (vec{0, 4, 0}) {
		t.Fatal("the strength goes", c, s.status)
	}
	undoOne(t, s)
	// A colour from the view.
	s.closeMenu()
	s.beginPointing("Colour", partKey{comp: gfx.SceneLightComponentID, field: 2}, &[]core.FieldSchema{{ID: 2, Kind: core.KindVec3, Colour: true}}[0])
	if s.points() == nil || !s.pointColour(image.Pt(600, 400)) || !s.asking.asked {
		t.Fatal(s.status)
	}
	s.takeColour([3]uint8{0, 0, 255})
	if c := light(t, s, 1).Color; c != (vec{0, 0, 4}) || s.points() != nil || len(s.parts.colours) != 2 {
		t.Fatal(c, s.parts.colours, s.status)
	}
	undoOne(t, s)
	if c := light(t, s, 1).Color; c != (vec{4, 2, 1}) {
		t.Fatal("undo", c)
	}
}

func pressPart1(t *testing.T, s *studio, field string) {
	t.Helper()
	s.paint(testSize)
	for _, b := range s.buttons {
		if b.field == field {
			s.hit(center(b.bounds), testSize, false)
			s.paint(testSize)
			return
		}
	}
	t.Fatal("no control", field, s.status)
}

func TestPrefabOverrides(t *testing.T) {
	a := core.NewApp(store.NewPlugin(), previewTypes{})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = a.Shutdown() })
	s := &studio{root: t.TempDir(), path: "lamps.scene"}
	if err := os.CopyFS(s.root, os.DirFS("../examples/prefabs")); err != nil {
		t.Fatal(err)
	}
	if err := s.Init(a); err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(s.nodes, func(n node) bool { return n.name == "Custom" })
	s.pick(i, false)
	const reset = "part/gfx.mesh_instance/color/reset"
	before := snapshotOf(t, s)
	if !hasPart(s, reset) {
		t.Fatal("no way back to the prefab")
	}
	if hasPart(s, "lane/reset/Scale") {
		t.Fatal("the scale is the prefab's own")
	}
	pressPart(t, s, reset)
	if c := s.current().mesh.Color; c != (mgl32.Vec4{.8, .15, .08, 1}) {
		t.Fatal(c, s.status)
	}
	if hasPart(s, reset) {
		t.Fatal("still marked")
	}
	undoOne(t, s)
	if !bytes.Equal(before, snapshotOf(t, s)) {
		t.Fatal("undo")
	}
	typePart(t, s, slotID(scaleX), "2")
	if s.current().size != (vec{2, 1, 1}) || !hasPart(s, "lane/reset/Scale") {
		t.Fatal(s.current().size, s.status)
	}
	pressPart(t, s, "lane/reset/Scale")
	if s.current().size != (vec{1, 1, 1}) {
		t.Fatal(s.status)
	}
	// Links and components are the prefab's.
	if b := partAt(t, s, "part/gfx.mesh_instance/mesh"); !b.disabled || !strings.Contains(b.tip, "comes from the prefab") || hasPart(s, b.field+"/point") {
		t.Fatalf("a link of a prefab looks open: %+v", b)
	}
	s.setPart(partKey{comp: gfx.MeshInstanceComponentID, field: 1}, "", func(core.Value) (core.Value, error) { return core.UUIDValue(basicShapes[1].mesh), nil })
	if s.current().mesh.Mesh != (uuid.UUID{}) || s.status != s.failed {
		t.Fatal("a link changed", s.status)
	}
	if b := partAt(t, s, "part/add"); !b.disabled || !strings.Contains(b.tip, "prefab") {
		t.Fatal("a prefab's object can get components", b.tip)
	}
	pressPart(t, s, "part/gfx.mesh_instance/menu")
	menuPress(t, s, "Back to the prefab")
	if c := s.current().mesh.Color; c != (mgl32.Vec4{.8, .15, .08, 1}) {
		t.Fatal(c, s.status)
	}
}

func TestNotes(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 2)
	before := snapshotOf(t, s)
	typePart(t, s, "object/note", "Needs a shade é")
	if s.noteOf(worldtest.ID(2)) != "Needs a shade é" {
		t.Fatal(s.status)
	}
	typePart(t, s, "object/note", "Done")
	undoOne(t, s)
	if s.noteOf(worldtest.ID(2)) != "Needs a shade é" {
		t.Fatal("undo")
	}
	s.execute(platform.KeyS, true)
	data, err := os.ReadFile(filepath.Join(s.root, s.path))
	if err != nil || !bytes.Contains(data, []byte("Needs a shade é")) {
		t.Fatal("not saved", err, s.status)
	}
	// A game does not know the component and leaves it out.
	a := core.NewApp(store.NewPlugin())
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Shutdown() }()
	w, err := a.CreateWorld(core.WorldConfig{Name: "game", Mode: core.WorldPlay})
	if err != nil {
		t.Fatal(err)
	}
	st, _ := world.StoreOf(w)
	sc, err := world.ParseScene(data, st.Types(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := world.Instantiate(st, sc, core.ScenePersist); err != nil {
		t.Fatal(err)
	}
	if _, ok := st.Types().ByName(noteName); ok {
		t.Fatal("the game knows the note")
	}
	// An empty note goes away with its component.
	pressPart(t, s, "object/note")
	s.execute(platform.KeyA, true)
	s.execute(platform.KeyBackspace, false)
	s.execute(platform.KeyEnter, false)
	if !bytes.Equal(before, snapshotOf(t, s)) {
		t.Fatal("left something behind", s.status)
	}
	s.execute(keyPlay, false)
	s.beginNote()
	if s.drag != nil {
		t.Fatal("a note can be written during Play")
	}
}

// A drag that goes back to its start leaves the running copy as it was.
func TestDragBackInPlay(t *testing.T) {
	s := partStudio(t)
	selectObjects(t, s, 1)
	s.execute(keyPlay, false)
	obj, _ := s.store().Lookup(worldtest.ID(1))
	place := func() float64 {
		return float64(s.store().Get(obj, world.TransformComponentID).(*world.Transform).Position[0])
	}
	size := func() float64 { return float64(light(t, s, 1).Range) }
	for _, c := range []struct {
		field string
		value func() float64
	}{{"part/gfx.light/range", size}, {slotID(positionX), place}} {
		b, was := partAt(t, s, c.field), c.value()
		at := center(b.bounds)
		s.hit(at, testSize, false)
		for _, dx := range []int{40, 8, 0} {
			s.dragTo(at.Add(image.Pt(dx, 0)), testSize)
			if moved := c.value() != was; moved != (dx != 0) {
				t.Fatalf("%s at %d: %v, was %v", c.field, dx, c.value(), was)
			}
		}
		s.release()
		if c.value() != was {
			t.Fatal(c.field, "after the release", c.value(), was)
		}
	}
	s.execute(keyPlay, false)
	if s.kept != nil {
		t.Fatalf("kept %+v", s.kept.list)
	}
}
