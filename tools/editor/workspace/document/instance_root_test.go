package document

import (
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

func TestPrefabRoot(t *testing.T) {
	r, c, g, s, added := worldtest.ID(5), worldtest.ID(6), worldtest.ID(7), worldtest.ID(8), worldtest.ID(9)
	xf := `"world.transform":{"position":[0,0,0],"rotation":[0,0,0,1],"scale":[1,1,1]}`
	ent := func(id, parent uuid.UUID) string {
		if parent == (uuid.UUID{}) {
			return fmt.Sprintf(`{"id":"%s","components":{%s}}`, id, xf)
		}
		return fmt.Sprintf(`{"id":"%s","components":{%s,"world.parent":{"entity":"%s"}}}`, id, xf, parent)
	}
	// The prefab: r > c > g, and a second root s.
	prefab := fmt.Sprintf(`{"schema_version":1,"entities":[%s,%s,%s,%s]}`, ent(r, uuid.UUID{}), ent(c, r), ent(g, c), ent(s, uuid.UUID{}))
	open := func(t *testing.T, instance string) *Document {
		a := core.NewApp(store.NewPlugin(), labPlugin{})
		must(t, a.Start())
		t.Cleanup(func() { must(t, a.Shutdown()) })
		root := t.TempDir()
		scene := fmt.Sprintf(`{"schema_version":1,"entities":[%s],"instances":[%s]}`, ent(lampID, uuid.UUID{}), instance)
		must(t, os.WriteFile(filepath.Join(root, "room.scene"), []byte(scene), 0600))
		src := func(id uuid.UUID) (*world.Scene, bool) {
			if id != prefabID {
				return nil, false
			}
			st, _ := world.StoreOf(a.Worlds()[0])
			sc, err := world.ParseScene([]byte(prefab), st.Types(), nil)
			return sc, err == nil
		}
		d, err := OpenWithPrefabs(a, root, "room.scene", Recovery{}, src)
		must(t, err)
		return d
	}
	sub := func(id uuid.UUID) uuid.UUID { return world.SubID(instID, id) }
	check := func(t *testing.T, d *Document, id, want uuid.UUID, ok bool) {
		t.Helper()
		got, gotOK := d.PrefabRoot(id)
		if gotOK != ok || got != want {
			t.Errorf("PrefabRoot(%s) = %s %v, want %s %v", id, got, gotOK, want, ok)
		}
	}

	t.Run("whole", func(t *testing.T) {
		d := open(t, fmt.Sprintf(`{"id":"%s","prefab":"%s","added":[%s,%s]}`, instID, prefabID, ent(added, c), ent(worldtest.ID(10), uuid.UUID{})))
		check(t, d, sub(g), sub(r), true)
		check(t, d, sub(c), sub(r), true)
		check(t, d, sub(r), sub(r), true)
		check(t, d, sub(s), sub(s), true) // a second root heads its own subtree
		check(t, d, added, sub(r), true)  // added under a prefab entity
		check(t, d, worldtest.ID(10), worldtest.ID(10), true)
		check(t, d, lampID, uuid.UUID{}, false) // the scene's own entity
	})
	t.Run("root removed", func(t *testing.T) {
		d := open(t, fmt.Sprintf(`{"id":"%s","prefab":"%s","removed":["%s"]}`, instID, prefabID, r))
		check(t, d, sub(g), sub(c), true) // c is rehomed and heads what is left
		check(t, d, sub(r), uuid.UUID{}, false)
	})
}
