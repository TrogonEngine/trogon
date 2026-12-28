package document

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/world"
	"github.com/trogonengine/trogon/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/core/store"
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
