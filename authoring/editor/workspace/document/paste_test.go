package document

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// Entities pasted into another scene say where what they refer to lives, and
// one undo takes them out again.
func TestInsertFromScene(t *testing.T) {
	a := core.NewApp(store.NewPlugin(), arraysPlugin{})
	must(t, a.Start())
	defer a.Shutdown()
	root := t.TempDir()
	sceneA, sceneB := worldtest.ID(101), worldtest.ID(102)
	from, target := worldtest.ID(1), worldtest.ID(2)
	open := func(name string, guid uuid.UUID, entities string) *Document {
		t.Helper()
		must(t, os.WriteFile(filepath.Join(root, name), []byte(`{"schema_version":1,"entities":[`+entities+`]}`), 0600))
		must(t, os.WriteFile(filepath.Join(root, name+".meta"), fmt.Appendf(nil, `{"schema_version": 1, "guid": "%s", "importer": "world.scene"}`, guid), 0600))
		d, err := Open(a, root, name, false)
		must(t, err)
		return d
	}
	const plain = `{"id":"%s","components":{"world.transform":{}}}`
	da := open("a.scene", sceneA, fmt.Sprintf(`{"id":"%s","components":{"world.transform":{},"worldtest.arrays":{"targets":["%s"]}}},`+plain, from, target, target))
	db := open("b.scene", sceneB, fmt.Sprintf(plain, worldtest.ID(3)))
	before, err := db.Snapshot()
	must(t, err)
	es, err := da.Capture([]uuid.UUID{from})
	must(t, err)
	es[0].ID = worldtest.ID(9)
	must(t, db.Insert("Paste", da, es))
	data, err := db.Snapshot()
	must(t, err)
	st, _ := world.StoreOf(db.World())
	sc, err := world.ParseScene(data, st.Types(), nil)
	must(t, err)
	if len(sc.Entities) != 2 || len(sc.Links) != 1 || sc.Links[target] != sceneA {
		t.Fatal("links", len(sc.Entities), sc.Links)
	}
	must(t, db.Undo())
	if now, _ := db.Snapshot(); !bytes.Equal(before, now) {
		t.Fatal("undo")
	}
	if db.Insert("Paste", da, nil) == nil {
		t.Fatal("inserted nothing")
	}
	must(t, da.Close())
	must(t, db.Close())
}
