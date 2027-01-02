package document

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestDeleteLeaf(t *testing.T) {
	app := core.NewApp(store.NewPlugin(), arraysPlugin{})
	must(t, app.Start())
	defer app.Shutdown()
	root := t.TempDir()
	id, other := worldtest.ID(1), worldtest.ID(2)
	put := func(name, contents string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(contents), 0600)) }
	put("main.scene", fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"world.transform":{"position":[1,2,3]}}}]}`, id))
	put("other.scene", fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"worldtest.arrays":{"targets":["%s"]}}}]}`, other, id))
	d, err := Open(app, root, "main.scene", false)
	must(t, err)
	if d.DeleteLeaf(id) == nil {
		t.Fatal("unloaded referrer ignored")
	}
	put("other.scene", `{"schema_version":1,"entities":[]}`)
	must(t, d.DeleteLeaf(id))
	must(t, d.Undo())
	must(t, d.Redo())
	must(t, d.Close())
	d, err = Open(app, root, "main.scene", true)
	must(t, err)
	if d.DeleteLeaf(id) == nil {
		t.Fatal("journal lost deletion")
	}
	must(t, d.Undo())
	must(t, d.DeleteLeaf(id))
}

func TestDeleteWithDescendants(t *testing.T) {
	app := core.NewApp(store.NewPlugin(), arraysPlugin{})
	must(t, app.Start())
	defer app.Shutdown()
	root := t.TempDir()
	parent, child, other := worldtest.ID(1), worldtest.ID(2), worldtest.ID(3)
	put := func(name, contents string) { must(t, os.WriteFile(filepath.Join(root, name), []byte(contents), 0600)) }
	put("main.scene", fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"world.transform":{}}},{"id":"%s","components":{"world.parent":{"entity":"%s"},"world.transform":{}}}]}`, parent, child, parent))
	put("other.scene", fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"worldtest.arrays":{"targets":["%s"]}}}]}`, other, child))
	d, err := Open(app, root, "main.scene", false)
	must(t, err)
	defer d.Close()
	st, _ := world.StoreOf(d.w)
	alive := func() (n int) {
		for _, id := range []uuid.UUID{parent, child} {
			if _, ok := st.Lookup(id); ok {
				n++
			}
		}
		return n
	}
	if _, err := d.Delete([]uuid.UUID{parent}); err == nil || alive() != 2 {
		t.Fatal("deleted a child that another scene refers to", err)
	}
	put("other.scene", `{"schema_version":1,"entities":[]}`)
	if n, err := d.Delete([]uuid.UUID{parent, child}); n != 2 || err != nil || alive() != 0 {
		t.Fatal(n, err, alive())
	}
	must(t, d.Undo())
	if alive() != 2 {
		t.Fatal("one undo must bring both back")
	}
}

// A check parses only the scenes that changed since the last one, and still
// sees what they refer to now, also through a prefab.
func TestDeleteParsesChangedScenes(t *testing.T) {
	app := core.NewApp(store.NewPlugin(), arraysPlugin{})
	must(t, app.Start())
	defer app.Shutdown()
	root := t.TempDir()
	prefab := uuid.New()
	old := time.Now().Add(-time.Hour)
	put := func(name, contents string) {
		t.Helper()
		path := filepath.Join(root, name)
		must(t, os.WriteFile(path, []byte(contents), 0600))
		must(t, os.Chtimes(path, old, old))
		old = old.Add(time.Second)
	}
	entity := func(id uuid.UUID, target string) string {
		return fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"world.transform":{},"worldtest.arrays":{"targets":[%s]}}}]}`, id, target)
	}
	put("main.scene", fmt.Sprintf(`{"schema_version":1,"entities":[{"id":"%s","components":{"world.transform":{}}},{"id":"%s","components":{"world.transform":{}}},{"id":"%s","components":{"world.transform":{}}},{"id":"%s","components":{"world.transform":{}}}]}`, worldtest.ID(1), worldtest.ID(2), worldtest.ID(3), worldtest.ID(4)))
	for i := range 5 {
		put(fmt.Sprintf("other%d.scene", i), entity(worldtest.ID(10+i), ""))
	}
	put("thing.prefab", entity(worldtest.ID(20), ""))
	put("thing.prefab.meta", fmt.Sprintf(`{"schema_version":1,"guid":"%s","importer":"world.prefab"}`, prefab))
	put("placed.scene", fmt.Sprintf(`{"schema_version":1,"entities":[],"instances":[{"id":"%s","prefab":"%s"}]}`, worldtest.ID(21), prefab))
	d, err := Open(app, root, "main.scene", false)
	must(t, err)
	defer func() { must(t, d.Close()) }()
	x := d.projectIndex()
	remove := func(id uuid.UUID, refused bool, parsed int) {
		t.Helper()
		was := x.parsed
		if _, err := d.Delete([]uuid.UUID{id}); (err != nil) != refused {
			t.Fatal(err)
		}
		if n := x.parsed - was; n != parsed {
			t.Fatalf("parsed %d scenes, want %d", n, parsed)
		}
	}
	remove(worldtest.ID(1), false, 6)
	remove(worldtest.ID(2), false, 0)
	name := func(id uuid.UUID) string { return `"` + id.String() + `"` }
	put("other3.scene", entity(worldtest.ID(13), name(worldtest.ID(3))))
	remove(worldtest.ID(3), true, 1)
	must(t, os.Remove(filepath.Join(root, "other3.scene")))
	remove(worldtest.ID(3), false, 0)
	put("thing.prefab", entity(worldtest.ID(20), name(worldtest.ID(4))))
	remove(worldtest.ID(4), true, 1)

	// An open scene counts with its unsaved edits, and as on disk after that.
	put("thing.prefab", entity(worldtest.ID(20), ""))
	peer, err := Open(app, root, "other1.scene", false)
	must(t, err)
	list, err := core.NewArray(core.KindUUID, []core.Value{core.UUIDValue(worldtest.ID(4))})
	must(t, err)
	must(t, peer.Edit("point", core.SetField(worldtest.ID(11), worldtest.ArraysComponentID, 3, core.ArrayValue(list))))
	remove(worldtest.ID(4), true, 1)
	must(t, peer.Undo())
	must(t, peer.Close())
	remove(worldtest.ID(4), false, 1)
}
