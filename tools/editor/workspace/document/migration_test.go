package document

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// Two builds of the same component. Both read the same named JSON field,
// but its numeric ID changed. The old bytes would write the wrong field.
type offsetV1 struct{ world.Transform }
type offsetV2 struct{ world.Transform }

const offsetID core.ComponentID = 8001

func offsetSchema(version uint32, id core.FieldID) core.ComponentSchema {
	return core.ComponentSchema{ID: offsetID, Name: "test.offset", Version: version, Fields: []core.FieldSchema{{ID: id, Name: "offset", Kind: core.KindVec3, Class: core.Authored}}}
}
func (offsetV1) Schema() core.ComponentSchema { return offsetSchema(1, 1) }
func (offsetV2) Schema() core.ComponentSchema { return offsetSchema(2, 3) }

type offsets struct {
	core.BasePlugin
	old     bool
	migrate bool
}

func (offsets) ID() string                  { return "test.offsets" }
func (offsets) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (o offsets) Build(a *core.App) error {
	if o.old {
		return world.Register(a, world.Define(offsetV1{}))
	}
	if o.migrate {
		a.SetResource[FieldMigrations](FieldMigrations{{offsetID, 1}: func(id core.FieldID, v core.Value) (core.FieldID, core.Value, error) {
			if id != 1 {
				return 0, v, ErrHistory
			}
			return 3, v, nil
		}})
	}
	return world.Register(a, world.Define(offsetV2{}))
}

func TestRelaunchMigratesJournal(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "room.scene")
	must(t, os.WriteFile(path, []byte(`{"schema_version":1,"entities":[{"id":"605d5733-5305-8f06-ac0d-941349190ef3","components":{"test.offset":{"offset":[1,0,0]}}}]}`), 0600))
	old := core.NewApp(store.NewPlugin(), offsets{old: true})
	must(t, old.Start())
	d := openRoom(t, old, root, false)
	cmd := move(5)
	cmd.Field.Component = offsetID
	must(t, d.Edit("offset", cmd))
	must(t, d.Close())
	must(t, old.Shutdown())
	journal := journalPath(root, "room.scene")
	original, err := os.ReadFile(journal)
	must(t, err)
	missing := core.NewApp(store.NewPlugin(), offsets{})
	must(t, missing.Start())
	if _, err := Open(missing, root, "room.scene", true); err == nil || !strings.Contains(err.Error(), "missing journal migration") {
		t.Fatal(err)
	}
	must(t, missing.Shutdown())
	current := core.NewApp(store.NewPlugin(), offsets{migrate: true})
	must(t, current.Start())
	defer current.Shutdown()
	d = openRoom(t, current, root, true)
	check := func(want float32) {
		t.Helper()
		st, _ := world.StoreOf(d.World())
		e, _ := st.Lookup(cmd.Field.Entity)
		if got := st.Get(e, offsetID).(*offsetV2).Scale[0]; got != want {
			t.Fatalf("offset %v want %v", got, want)
		}
	}
	check(5)
	recovered, err := os.ReadFile(journal)
	must(t, err)
	if !bytes.Equal(original, recovered) {
		t.Fatal("replay rewrote original journal")
	}
	must(t, d.Undo())
	check(1)
	must(t, d.Redo())
	check(5)
	must(t, d.Close())
	d = openRoom(t, current, root, true)
	check(5)
	must(t, d.Undo())
	check(1)
}
