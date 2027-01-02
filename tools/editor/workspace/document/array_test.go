package document

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

type arraysPlugin struct{ core.BasePlugin }

func (arraysPlugin) ID() string                  { return "test.arrays" }
func (arraysPlugin) Requires() []core.Capability { return []core.Capability{world.Capability} }
func (arraysPlugin) Build(a *core.App) error {
	return world.Register(a, world.Define(worldtest.NewArrays()))
}

func arrayCommand(t *testing.T, values ...uint64) core.Command {
	t.Helper()
	items := make([]core.Value, len(values))
	for i, v := range values {
		items[i] = core.UintValue(v)
	}
	a, err := core.NewArray(core.KindUint, items)
	must(t, err)
	return core.SetField(worldtest.ID(1), worldtest.ArraysComponentID, 1, core.ArrayValue(a))
}

func TestArrayJournal(t *testing.T) {
	a := core.NewApp(store.NewPlugin(), arraysPlugin{})
	must(t, a.Start())
	defer a.Shutdown()
	root := t.TempDir()
	id := worldtest.ID(1)
	raw := []byte(`{"schema_version":1,"entities":[{"id":"` + id.String() + `","components":{"worldtest.arrays":{"values":[1,2,3],"targets":["` + id.String() + `"]}}}]}`)
	must(t, os.WriteFile(filepath.Join(root, "room.scene"), raw, 0600))
	d := openRoom(t, a, root, false)
	base, err := d.Snapshot()
	must(t, err)
	check := func(cmd core.Command) {
		t.Helper()
		st, _ := world.StoreOf(d.World())
		e, ok := st.Lookup(id)
		if !ok {
			t.Fatal("lost entity")
		}
		v, _ := st.Get(e, worldtest.ArraysComponentID).(*worldtest.Arrays).GetField(1)
		if v != cmd.Value {
			t.Fatalf("unexpected values %v, want %v", v, cmd.Value)
		}
	}
	first := arrayCommand(t, 1, 8, 3)
	second := arrayCommand(t, 1, 8, 3, 5)
	reorder := arrayCommand(t, 5, 1, 8, 3)
	must(t, d.Edit("insert", first, second))
	r, err := d.adjacent(-1)
	must(t, err)
	if len(r.Changes) != 2 {
		t.Fatal("expected two changes in one step")
	}
	for i, index := range []core.FieldID{2, 4} {
		w := r.Changes[i]
		if w.Elements == nil || len(w.After) != 0 {
			t.Fatal("missing positional patch", i)
		}
		dec := core.NewFieldDecoder(w.Elements.Edits)
		if !dec.Next() || dec.Field() != index || dec.Next() || dec.Err() != nil {
			t.Fatalf("patch %d: %v", i, w)
		}
	}
	must(t, d.Edit("reorder", reorder))
	r, err = d.adjacent(-1)
	must(t, err)
	if len(r.Changes) != 1 || r.Changes[0].Elements != nil || len(r.Changes[0].After) == 0 {
		t.Fatal("expected one whole-array write")
	}
	must(t, d.Edit("clear", arrayCommand(t)))
	must(t, d.Undo())
	check(reorder)
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	check(reorder)
	must(t, d.Redo())
	check(arrayCommand(t))
	must(t, d.Undo())
	must(t, d.Undo())
	check(second)
	must(t, d.Undo())
	check(arrayCommand(t, 1, 2, 3))
	restored, err := d.Snapshot()
	must(t, err)
	if !bytes.Equal(restored, base) {
		t.Fatalf("undo changed scene %s", restored)
	}
	must(t, d.Redo())
	check(second)
	must(t, d.Redo())
	check(reorder)
	clipboard, err := d.Copy([]uuid.UUID{id})
	must(t, err)
	copies, err := d.Paste(clipboard)
	must(t, err)
	st, _ := world.StoreOf(d.World())
	e, ok := st.Lookup(copies[id])
	if !ok || id == copies[id] {
		t.Fatal("missing pasted entity")
	}
	ref, _ := st.Get(e, worldtest.ArraysComponentID).(*worldtest.Arrays).GetField(3)
	if ref.Array().At(0).UUID() != copies[id] {
		t.Fatal("reference points to original after paste")
	}
	must(t, d.Undo())
	must(t, d.Save())
	saved, err := d.Snapshot()
	must(t, err)
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	defer d.Close()
	check(reorder)
	got, err := d.Snapshot()
	must(t, err)
	if !bytes.Equal(got, saved) {
		t.Fatal("saved array changed")
	}
	must(t, d.Undo())
	check(second)
}

func TestArrayJournalInvalid(t *testing.T) {
	base := arrayCommand(t, 1, 2).Value
	valid := core.AppendField(nil, 2, core.UintValue(4))
	for i, patch := range []arrayPatch{
		{-1, nil}, {core.MaxArrayLen + 1, nil}, {4, valid}, {0, valid},
		{2, valid[:len(valid)-1]}, {2, core.AppendField(nil, 1, core.BoolValue(true))},
		{2, core.AppendField(valid, 2, core.UintValue(12))},
	} {
		if _, err := patch.apply(base); err == nil {
			t.Fatalf("accepted invalid patch %d", i)
		}
	}
}
