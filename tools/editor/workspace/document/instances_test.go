package document

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

type arrayPlugin struct{ labPlugin }

func (arrayPlugin) Build(a *core.App) error {
	if err := (labPlugin{}).Build(a); err != nil {
		return err
	}
	return world.Register(a, world.Define(worldtest.NewArrays()))
}

const (
	lampObj = iota + 21
	bulbObj
	switchObj
	doorObj
)

// makeRoom is a room with a lamp that has a bulb, a switch that refers to
// the bulb, and a door that nothing refers to.
func makeRoom(t *testing.T) (*core.App, string) {
	t.Helper()
	a := core.NewApp(store.NewPlugin(), arrayPlugin{})
	must(t, a.Start())
	t.Cleanup(func() { must(t, a.Shutdown()) })
	root := t.TempDir()
	id := worldtest.ID
	obj := func(i int, name, at, more string) string {
		return fmt.Sprintf(`{"id":"%s","components":{"world.name":{"text":"%s"},"world.transform":{"position":%s}%s}}`, id(i), name, at, more)
	}
	scene := fmt.Sprintf(`{"schema_version":1,"entities":[%s,%s,%s,%s]}`,
		obj(lampObj, "Lamp", "[4,0,2]", `,"game.note":{"text":"keep"}`),
		obj(bulbObj, "Bulb", "[0,1,0]", fmt.Sprintf(`,"world.parent":{"entity":"%s"},"worldtest.arrays":{"targets":["%s"]}`, id(lampObj), id(lampObj))),
		obj(switchObj, "Switch", "[1,0,0]", fmt.Sprintf(`,"worldtest.arrays":{"targets":["%s","%s"]}`, id(bulbObj), id(doorObj))),
		obj(doorObj, "Door", "[2,3,6]", ""))
	must(t, os.WriteFile(filepath.Join(root, "room.scene"), []byte(scene), 0600))
	return a, root
}

func sceneText(t *testing.T, d *Document) string {
	t.Helper()
	data, err := d.Snapshot()
	must(t, err)
	return string(data)
}

func placeOf(t *testing.T, d *Document, id uuid.UUID) [3]float32 {
	t.Helper()
	st, _ := world.StoreOf(d.World())
	obj, ok := st.Lookup(id)
	if !ok {
		t.Fatalf("%s is not in the scene", id)
	}
	return st.Get(obj, world.GlobalTransformComponentID).(*world.GlobalTransform).Position
}

func targetsOf(t *testing.T, d *Document, id uuid.UUID) []uuid.UUID {
	t.Helper()
	st, _ := world.StoreOf(d.World())
	obj, ok := st.Lookup(id)
	if !ok {
		t.Fatalf("%s is not in the scene", id)
	}
	v, ok := st.Get(obj, worldtest.ArraysComponentID).(*worldtest.Arrays).GetField(3)
	if !ok {
		t.Fatal("no targets")
	}
	var out []uuid.UUID
	for i := range v.Array().Len() {
		out = append(out, v.Array().At(i).UUID())
	}
	return out
}

func TestMakePrefab(t *testing.T) {
	a, root := makeRoom(t)
	d := openRoom(t, a, root, false)
	id := worldtest.ID
	before := sceneText(t, d)
	top, err := d.MakePrefab("assets/things/lamp.prefab", []uuid.UUID{id(bulbObj), id(lampObj)})
	must(t, err)
	in, _, ok := d.InstanceOf(top)
	if !ok || top != world.SubID(in, id(lampObj)) || len(d.InstanceMembers(in)) != 2 {
		t.Fatal("no instance in place of the objects")
	}
	bulb := world.SubID(in, id(bulbObj))
	check := func(t *testing.T, d *Document) {
		t.Helper()
		if placeOf(t, d, top) != [3]float32{4, 0, 2} || placeOf(t, d, bulb) != [3]float32{4, 1, 2} {
			t.Fatal("moved", placeOf(t, d, top), placeOf(t, d, bulb))
		}
		if got := targetsOf(t, d, id(switchObj)); !slices.Equal(got, []uuid.UUID{bulb, id(doorObj)}) {
			t.Fatal("reference from outside", got)
		}
		if got := targetsOf(t, d, bulb); !slices.Equal(got, []uuid.UUID{top}) {
			t.Fatal("reference inside", got)
		}
	}
	check(t, d)
	file := filepath.Join(root, "assets/things/lamp.prefab")
	data, err := os.ReadFile(file)
	must(t, err)
	if !bytes.Contains(data, []byte("game.note")) || bytes.Contains(data, []byte("[4, 0, 2]")) {
		t.Fatalf("%s", data)
	}

	// One step back, with the file still there, and forward again.
	after := sceneText(t, d)
	must(t, d.Undo())
	if sceneText(t, d) != before || d.IsInstance(id(lampObj)) {
		t.Fatal("undo did not restore the scene")
	}
	if _, err := os.Stat(file); err != nil {
		t.Fatal("undo took the file", err)
	}
	must(t, d.Save()) // depends on no prefab any more
	must(t, d.Redo())
	check(t, d)
	if sceneText(t, d) != after {
		t.Fatal("redo differs")
	}

	// A crash now: the journal alone brings the instance back.
	must(t, d.Edit("move", core.SetField(top, world.TransformComponentID, 1, core.Vec3Value([3]float32{9, 0, 0}))))
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	if placeOf(t, d, bulb) != [3]float32{9, 1, 0} {
		t.Fatal("recovery", placeOf(t, d, bulb))
	}
	must(t, d.Undo())
	check(t, d)
	must(t, d.Save())
	must(t, d.Close())
	d = openRoom(t, a, root, false)
	defer d.Close()
	check(t, d)
	must(t, d.Undo())
	if sceneText(t, d) != before {
		t.Fatal("undo after reopening")
	}
}

func TestMakePrefabOfSeveral(t *testing.T) {
	a, root := makeRoom(t)
	d := openRoom(t, a, root, false)
	defer d.Close()
	id := worldtest.ID
	lamp, err := d.MakePrefab("lamp.prefab", []uuid.UUID{id(lampObj)})
	must(t, err)
	// The lamp is a prefab now and stays one inside the next.
	top, err := d.MakePrefab("set.prefab", []uuid.UUID{lamp, id(doorObj), id(switchObj)})
	must(t, err)
	st, _ := world.StoreOf(d.World())
	if got := entityName(st, top); got != "set" || placeOf(t, d, top) != [3]float32{2.5, 0, 3} {
		t.Fatal(got, placeOf(t, d, top))
	}
	in, _, _ := d.InstanceOf(top)
	if placeOf(t, d, world.SubID(in, lamp)) != [3]float32{4, 0, 2} || placeOf(t, d, world.SubID(in, id(doorObj))) != [3]float32{2, 3, 6} {
		t.Fatal("moved", placeOf(t, d, world.SubID(in, lamp)))
	}
	data, err := os.ReadFile(filepath.Join(root, "set.prefab"))
	must(t, err)
	if !bytes.Contains(data, []byte(`"instances"`)) {
		t.Fatalf("the lamp is no longer a prefab: %s", data)
	}
	must(t, d.Save())
	must(t, d.Undo())
	must(t, d.Undo())
	if d.IsInstance(id(lampObj)) || len(d.original.Instances) != 0 {
		t.Fatal("undo")
	}
}

func TestMakePrefabRefuses(t *testing.T) {
	a, root := makeRoom(t)
	d := openRoom(t, a, root, false)
	defer d.Close()
	id := worldtest.ID
	before, revision := sceneText(t, d), d.Revision()
	refuse := func(want, name string, ids ...uuid.UUID) {
		t.Helper()
		_, err := d.MakePrefab(name, ids)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v, want %q", err, want)
		}
		if _, err := os.Stat(filepath.Join(root, name)); err == nil && name != "taken.prefab" {
			t.Error("left a file", name)
		}
	}
	refuse("select an object", "a.prefab")
	refuse("invalid prefab name", "../a.prefab", id(lampObj))
	refuse("would refer to", "a.prefab", id(switchObj)) // to the bulb
	refuse("would refer to Lamp", "a.prefab", id(bulbObj))
	must(t, os.WriteFile(filepath.Join(root, "taken.prefab"), []byte("mine"), 0600))
	refuse("exists already", "taken.prefab", id(lampObj))
	if got, _ := os.ReadFile(filepath.Join(root, "taken.prefab")); string(got) != "mine" {
		t.Error("overwrote a file")
	}
	must(t, os.Remove(filepath.Join(root, "taken.prefab")))
	hall := fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"world.transform":{},"worldtest.arrays":{"targets":["%s"]}}}]}`, id(40), id(lampObj))
	must(t, os.WriteFile(filepath.Join(root, "hall.scene"), []byte(hall), 0600))
	refuse("another scene", "a.prefab", id(lampObj))
	must(t, os.Remove(filepath.Join(root, "hall.scene")))
	if sceneText(t, d) != before || d.Revision() != revision {
		t.Fatal("a refusal changed the scene")
	}
	lamp, err := d.MakePrefab("lamp.prefab", []uuid.UUID{id(lampObj)})
	must(t, err)
	refuse("a prefab already", "a.prefab", lamp)
	in, _, _ := d.InstanceOf(lamp)
	refuse("part of a prefab", "a.prefab", world.SubID(in, id(bulbObj)))
}

func TestPlaceAndDeleteInstances(t *testing.T) {
	a, root := makeRoom(t)
	d := openRoom(t, a, root, false)
	id := worldtest.ID
	lamp, err := d.MakePrefab("lamp.prefab", []uuid.UUID{id(lampObj)})
	must(t, err)
	_, prefab, _ := d.InstanceOf(lamp)
	contents, err := d.PrefabContents(prefab)
	must(t, err)
	if len(contents.Entities) != 2 {
		t.Fatal(contents.Entities)
	}
	before := sceneText(t, d)
	second := world.Instance{ID: uuid.NewV7(), Prefab: prefab, Parent: id(doorObj), Overrides: []world.Override{
		{Entity: id(lampObj), Component: "world.transform", Field: "position", Value: core.Vec3Value([3]float32{0, 0, 1})},
	}}
	must(t, d.AddInstances("Place lamp", []world.Instance{second}))
	bulb := world.SubID(second.ID, id(bulbObj))
	if placeOf(t, d, bulb) != [3]float32{2, 4, 7} || placeOf(t, d, lamp) != [3]float32{4, 0, 2} {
		t.Fatal(placeOf(t, d, bulb))
	}
	placed := sceneText(t, d)
	if err := d.AddInstances("again", []world.Instance{second}); err == nil {
		t.Fatal("accepted the same instance twice")
	}
	if err := d.AddInstances("missing", []world.Instance{{ID: uuid.NewV7(), Prefab: uuid.New()}}); err == nil {
		t.Fatal("accepted a prefab that does not exist")
	}
	if err := d.AddInstances("no parent", []world.Instance{{ID: uuid.NewV7(), Prefab: prefab, Parent: uuid.New()}}); err == nil {
		t.Fatal("accepted a parent that does not exist")
	}
	if sceneText(t, d) != placed {
		t.Fatal("a refusal changed the scene")
	}

	// A change of the instance survives deletion and undo.
	must(t, d.Edit("move", core.SetField(bulb, world.TransformComponentID, 1, core.Vec3Value([3]float32{0, 5, 0}))))
	if _, err := d.Delete([]uuid.UUID{bulb}); err == nil {
		t.Fatal("deleted a part of a prefab")
	}
	changed := sceneText(t, d)
	n, err := d.Delete([]uuid.UUID{world.SubID(second.ID, id(lampObj))})
	must(t, err)
	if n != 2 || d.IsInstance(bulb) {
		t.Fatal("not deleted", n)
	}
	if sceneText(t, d) != before {
		t.Fatal("deletion left something")
	}
	must(t, d.Undo())
	if sceneText(t, d) != changed {
		t.Fatal("undo of delete lost the change")
	}
	if f, ok := d.PrefabField(core.SetField(bulb, world.TransformComponentID, 1, core.Value{}).Field); !ok || !f.Overridden {
		t.Fatal("not overridden", f)
	}
	// The switch still refers to the first lamp.
	if _, err := d.Delete([]uuid.UUID{lamp}); err == nil {
		t.Fatal("deleted what the switch refers to")
	}
	// The door takes the prefab under it along.
	if _, err := d.Delete([]uuid.UUID{id(switchObj)}); err != nil {
		t.Fatal(err)
	}
	if n, err := d.Delete([]uuid.UUID{id(doorObj)}); err != nil || n != 3 {
		t.Fatal(n, err)
	}
	for range 4 {
		must(t, d.Undo())
	}
	if sceneText(t, d) != before {
		t.Fatal("undo of all")
	}
	for range 4 {
		must(t, d.Redo())
	}
	must(t, d.Save())
	must(t, d.Close())
}
