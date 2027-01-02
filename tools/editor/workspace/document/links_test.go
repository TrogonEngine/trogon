package document

import (
	"bytes"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// TestMoveLinks: a room move qualifies what the moved entity refers to in
// the room it leaves, links the room it leaves to its new room, drops a
// link to an entity that became local, and survives undo, redo, journal
// replay, save and reopen.
func TestMoveLinks(t *testing.T) {
	a := core.NewApp(store.NewPlugin(), arraysPlugin{})
	must(t, a.Start())
	defer a.Shutdown()
	root := t.TempDir()
	guid := map[string]uuid.UUID{"a": worldtest.ID(101), "b": worldtest.ID(102), "c": worldtest.ID(103)}
	r, m, k, l := worldtest.ID(1), worldtest.ID(2), worldtest.ID(3), worldtest.ID(4)
	q, p, x := worldtest.ID(5), worldtest.ID(6), worldtest.ID(7)
	entity := func(id uuid.UUID, targets ...uuid.UUID) string {
		c := `"world.transform":{"position":[0,0,0]}`
		if len(targets) > 0 {
			list := ""
			for i, t := range targets {
				if i > 0 {
					list += ","
				}
				list += `"` + t.String() + `"`
			}
			c += `,"worldtest.arrays":{"targets":[` + list + `]}`
		}
		return `{"id":"` + id.String() + `","components":{` + c + `}}`
	}
	files := map[string]string{
		"a": `{"schema_version":1,"entities":[` + entity(r) + `,` + entity(m, k, x) + `,` + entity(k) + `,` + entity(l, m) + `],"links":{"` + x.String() + `":"` + guid["c"].String() + `"}}`,
		"b": `{"schema_version":1,"entities":[` + entity(q) + `,` + entity(p, m) + `],"links":{"` + m.String() + `":"` + guid["a"].String() + `"}}`,
		"c": `{"schema_version":1,"entities":[` + entity(x) + `]}`,
	}
	for name, body := range files {
		must(t, os.WriteFile(filepath.Join(root, name+".scene"), []byte(body), 0600))
		must(t, os.WriteFile(filepath.Join(root, name+".scene.meta"), fmt.Appendf(nil, `{"schema_version": 1, "guid": "%s", "importer": "scene"}`, guid[name]), 0600))
	}
	open := func(name string, recoverEdits bool) *Document {
		t.Helper()
		d, err := Open(a, root, name+".scene", recoverEdits)
		must(t, err)
		return d
	}
	da, db := open("a", false), open("b", false)
	st, _ := world.StoreOf(da.World())
	types := st.Types()
	index := world.NewRefIndex()
	for _, name := range []string{"a", "b", "c"} {
		data, err := os.ReadFile(filepath.Join(root, name+".scene"))
		must(t, err)
		must(t, index.IndexFile(guid[name], data, types, world.SceneMigrations(), nil))
	}
	snap := func(d *Document) []byte {
		t.Helper()
		data, err := d.Snapshot()
		must(t, err)
		return data
	}
	links := func(d *Document) map[uuid.UUID]uuid.UUID {
		t.Helper()
		sc, err := world.ParseScene(snap(d), types, nil)
		must(t, err)
		return sc.Links
	}
	expect := func(d *Document, want map[uuid.UUID]uuid.UUID) {
		t.Helper()
		if got := links(d); !maps.Equal(got, want) {
			t.Fatalf("links %v, want %v", got, want)
		}
	}
	origA, origB := snap(da), snap(db)
	if err := da.MoveTo(db, []uuid.UUID{m}, index, true); err == nil {
		t.Fatal("moved with referrer l under fail")
	}
	must(t, da.MoveTo(db, []uuid.UUID{m}, index, false))
	moved := func() {
		t.Helper()
		expect(da, map[uuid.UUID]uuid.UUID{m: guid["b"]})
		expect(db, map[uuid.UUID]uuid.UUID{k: guid["a"], x: guid["c"]})
	}
	moved()
	// The two halves of a move are one step of the history.
	if undo, redo, err := Steps([]*Document{da, db}, 10); err != nil || len(undo) != 1 || len(redo) != 0 {
		t.Fatal(undo, redo, err)
	}
	must(t, Navigate([]*Document{da, db}, false))
	if undo, redo, err := Steps([]*Document{da, db}, 10); err != nil || len(undo) != 0 || len(redo) != 1 {
		t.Fatal(undo, redo, err)
	}
	if !bytes.Equal(snap(da), origA) || !bytes.Equal(snap(db), origB) {
		t.Fatalf("undo:\n%s\n%s", snap(da), snap(db))
	}
	must(t, Navigate([]*Document{da, db}, true))
	moved()
	wantA, wantB := snap(da), snap(db)
	// Journal replay: close unsaved and recover both rooms.
	must(t, da.Close())
	must(t, db.Close())
	da, db = open("a", true), open("b", true)
	if !bytes.Equal(snap(da), wantA) || !bytes.Equal(snap(db), wantB) {
		t.Fatalf("replay:\n%s\n%s", snap(da), snap(db))
	}
	must(t, SaveAll([]*Document{da, db}))
	must(t, da.Close())
	must(t, db.Close())
	da, db = open("a", false), open("b", false)
	if !bytes.Equal(snap(da), wantA) || !bytes.Equal(snap(db), wantB) {
		t.Fatalf("reopen:\n%s\n%s", snap(da), snap(db))
	}
	must(t, da.Close())
	must(t, db.Close())
}

// TestRelinkOpenReferrer: an open room that refers to an entity moved
// between two other rooms keeps its old link until Relink, which updates
// it from the index, marks the room dirty without an undo step, and is
// saved; a second Relink finds nothing to change.
func TestRelinkOpenReferrer(t *testing.T) {
	a := core.NewApp(store.NewPlugin(), arraysPlugin{})
	must(t, a.Start())
	defer a.Shutdown()
	root := t.TempDir()
	guid := map[string]uuid.UUID{"a": worldtest.ID(101), "b": worldtest.ID(102), "c": worldtest.ID(103)}
	r, m, q, y := worldtest.ID(1), worldtest.ID(2), worldtest.ID(5), worldtest.ID(8)
	entity := func(id uuid.UUID, target ...uuid.UUID) string {
		c := `"world.transform":{"position":[0,0,0]}`
		if len(target) > 0 {
			c += `,"worldtest.arrays":{"targets":["` + target[0].String() + `"]}`
		}
		return `{"id":"` + id.String() + `","components":{` + c + `}}`
	}
	files := map[string]string{
		"a": `{"schema_version":1,"entities":[` + entity(r) + `,` + entity(m) + `]}`,
		"b": `{"schema_version":1,"entities":[` + entity(q) + `]}`,
		"c": `{"schema_version":1,"entities":[` + entity(y, m) + `],"links":{"` + m.String() + `":"` + guid["a"].String() + `"}}`,
	}
	for name, body := range files {
		must(t, os.WriteFile(filepath.Join(root, name+".scene"), []byte(body), 0600))
		must(t, os.WriteFile(filepath.Join(root, name+".scene.meta"), fmt.Appendf(nil, `{"schema_version": 1, "guid": "%s", "importer": "scene"}`, guid[name]), 0600))
	}
	open := func(name string) *Document {
		t.Helper()
		d, err := Open(a, root, name+".scene", false)
		must(t, err)
		return d
	}
	da, db, dc := open("a"), open("b"), open("c")
	st, _ := world.StoreOf(da.World())
	types := st.Types()
	// The index describes the open rooms as they are now.
	index := func() *world.RefIndex {
		t.Helper()
		x := world.NewRefIndex()
		for name, d := range map[string]*Document{"a": da, "b": db, "c": dc} {
			data, err := d.Snapshot()
			must(t, err)
			must(t, x.IndexFile(guid[name], data, types, nil, nil))
		}
		return x
	}
	link := func() uuid.UUID {
		t.Helper()
		data, err := dc.Snapshot()
		must(t, err)
		sc, err := world.ParseScene(data, types, nil)
		must(t, err)
		return sc.Links[m]
	}
	if changed, err := dc.Relink(index()); err != nil || changed || dc.Dirty() {
		t.Fatal("relink with nothing moved", changed, err)
	}
	must(t, da.MoveTo(db, []uuid.UUID{m}, index(), false))
	if link() != guid["a"] || dc.Dirty() {
		t.Fatal("referrer changed by a move it was not part of")
	}
	changed, err := dc.Relink(index())
	if err != nil || !changed || !dc.Dirty() || link() != guid["b"] {
		t.Fatal("relink", changed, err, link())
	}
	if dc.Undo() == nil || link() != guid["b"] {
		t.Fatal("relink left an undo step")
	}
	must(t, SaveAll([]*Document{da, db, dc}))
	if dc.Dirty() {
		t.Fatal("dirty after save")
	}
	must(t, dc.Close())
	dc = open("c")
	if link() != guid["b"] {
		t.Fatal("relink not saved")
	}
	if changed, err := dc.Relink(index()); err != nil || changed || dc.Dirty() {
		t.Fatal("second relink", changed, err)
	}
	for _, d := range []*Document{da, db, dc} {
		must(t, d.Close())
	}
}

// TestCrossSceneReferenceEdit: the entity kind is EntityRef{scene, uuid}.
// A command that points a field at another room's entity writes the bare
// UUID; Relink qualifies it from the index, and the link follows the field
// through undo, redo, journal replay, save and reopen.
func TestCrossSceneReferenceEdit(t *testing.T) {
	a := core.NewApp(store.NewPlugin(), arraysPlugin{})
	must(t, a.Start())
	defer a.Shutdown()
	root := t.TempDir()
	guid := map[string]uuid.UUID{"a": worldtest.ID(101), "c": worldtest.ID(103)}
	m, y := worldtest.ID(2), worldtest.ID(8)
	files := map[string]string{
		"a": `{"schema_version":1,"entities":[{"id":"` + m.String() + `","components":{"world.transform":{"position":[0,0,0]}}}]}`,
		"c": `{"schema_version":1,"entities":[{"id":"` + y.String() + `","components":{"world.transform":{"position":[0,0,0]},"worldtest.arrays":{}}}]}`,
	}
	for name, body := range files {
		must(t, os.WriteFile(filepath.Join(root, name+".scene"), []byte(body), 0600))
		must(t, os.WriteFile(filepath.Join(root, name+".scene.meta"), fmt.Appendf(nil, `{"schema_version": 1, "guid": "%s", "importer": "scene"}`, guid[name]), 0600))
	}
	open := func(name string, recoverEdits bool) *Document {
		t.Helper()
		d, err := Open(a, root, name+".scene", recoverEdits)
		must(t, err)
		return d
	}
	da, dc := open("a", false), open("c", false)
	st, _ := world.StoreOf(dc.World())
	types := st.Types()
	index := world.NewRefIndex()
	for name, d := range map[string]*Document{"a": da, "c": dc} {
		data, err := d.Snapshot()
		must(t, err)
		must(t, index.IndexFile(guid[name], data, types, nil, nil))
	}
	scene := func() *world.Scene {
		t.Helper()
		data, err := dc.Snapshot()
		must(t, err)
		sc, err := world.ParseScene(data, types, nil)
		must(t, err)
		return sc
	}
	qualified := func(want bool) {
		t.Helper()
		sc := scene()
		targets := world.EntityTargets(sc, types)
		if want != (len(targets) == 1 && targets[0] == m && sc.Links[m] == guid["a"]) || !want && sc.Links != nil {
			t.Fatalf("targets %v links %v, want qualified %v", targets, sc.Links, want)
		}
	}
	orig := scene()
	list, err := core.NewArray(core.KindUUID, []core.Value{core.UUIDValue(m)})
	must(t, err)
	must(t, dc.Edit("target", core.SetField(y, worldtest.ArraysComponentID, 3, core.ArrayValue(list))))
	if sc := scene(); sc.Links != nil || len(world.EntityTargets(sc, types)) != 1 {
		t.Fatal("unqualified edit", sc.Links)
	}
	if changed, err := dc.Relink(index); err != nil || !changed {
		t.Fatal("relink", changed, err)
	}
	qualified(true)
	must(t, dc.Undo())
	if sc := scene(); sc.Links != nil || len(world.EntityTargets(sc, types)) != 0 || len(sc.Entities) != len(orig.Entities) {
		t.Fatal("undo kept the reference", sc.Links)
	}
	must(t, dc.Redo())
	qualified(true)
	must(t, SaveAll([]*Document{dc}))
	must(t, dc.Close())
	dc = open("c", false)
	qualified(true)
	// An unsaved edit on top: journal replay keeps the saved link.
	empty, err := core.NewArray(core.KindUUID, nil)
	must(t, err)
	must(t, dc.Edit("clear", core.SetField(y, worldtest.ArraysComponentID, 3, core.ArrayValue(empty))))
	qualified(false)
	must(t, dc.Close())
	dc = open("c", true)
	qualified(false)
	must(t, dc.Undo())
	qualified(true)
	must(t, da.Close())
	must(t, dc.Close())
}
