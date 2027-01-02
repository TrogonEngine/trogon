package store_test

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func arrayTypes(t *testing.T) *cw.Types {
	t.Helper()
	types := worldtest.NewTypes()
	if err := types.Add(cw.Define(worldtest.NewArrays())); err != nil {
		t.Fatal(err)
	}
	return types
}

func arrayScene() string {
	id := worldtest.ID
	return fmt.Sprintf(`{"schema_version":1,"entities":[
	{"id":%q,"components":{"worldtest.arrays":{
	"values":[0,18446744073709551615],"points":[[1.5,2,-0],[3,4,5]],
	"targets":[%q,%q,%q,%q,%q],"meshes":[%q,%q],"labels":["α","Olá",""]}}},
	{"id":%q,"components":{}},{"id":%q,"components":{}}]}`, id(1), id(2), id(3), id(2), id(9), uuid.UUID{}, id(11), id(12), id(2), id(3))
}

func storedArrays(t *testing.T, s cw.Store, id uuid.UUID) *worldtest.Arrays {
	t.Helper()
	e, ok := s.Lookup(id)
	if !ok {
		t.Fatal("missing array owner")
	}
	return s.Get(e, worldtest.ArraysComponentID).(*worldtest.Arrays)
}

func TestArraySceneAsset(t *testing.T) {
	id := worldtest.ID
	types := arrayTypes(t)
	types.SetAssetKinds(map[uuid.UUID]string{id(12): "asset:mesh"})
	src := arrayScene()
	direct := loadJSON(t, types, src, nil)
	fields := storedArrays(t, direct, id(1))
	if fields[0].At(1).Uint() != ^uint64(0) || fields[1].At(0).Vec3() != [3]float32{1.5, 2, 0} || fields[4].At(1).Text().String() != "Olá" {
		t.Fatal("wrong arrays")
	}
	text, err := cw.MarshalScene(cw.Capture(direct, core.ScenePersist), types)
	if err != nil {
		t.Fatal(err)
	}
	reparsed := loadJSON(t, types, string(text), nil)
	again, err := cw.MarshalScene(cw.Capture(reparsed, core.ScenePersist), types)
	if err != nil || !bytes.Equal(again, text) || !bytes.Contains(text, []byte("[[1.5, 2, 0], [3, 4, 5]]")) {
		t.Fatalf("unstable JSON: %s (%v)", again, err)
	}
	in := newInput(t, src, nil)
	if err := store.NewSceneImporter(types).Import(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	baked := in.scene()
	dst := store.NewStore(types)
	if err := store.LoadScene(dst, baked); err != nil {
		t.Fatal(err)
	}
	// Baking and canonical JSON both normalize negative zero. Compare
	// intern handles only after the same normalization on both paths.
	if hashOf(dst) != hashOf(direct) || *storedArrays(t, dst, id(1)) != *storedArrays(t, reparsed, id(1)) || !bytes.Equal(cw.AppendWorld(nil, dst, core.BakedPersist), cw.AppendWorld(nil, direct, core.BakedPersist)) {
		t.Fatal("array contents changed during bake")
	}
	for bad, kind := range map[uuid.UUID]string{id(12): "asset:material", id(3): "asset:mesh"} {
		types.SetAssetKinds(map[uuid.UUID]string{bad: kind})
		if _, err := cw.ParseScene([]byte(src), types, nil); !errors.Is(err, cw.ErrScene) {
			t.Fatalf("bad JSON reference %s: %v", bad, err)
		}
		empty := store.NewStore(types)
		if _, err := cw.Instantiate(empty, cw.Capture(direct, core.ScenePersist), core.ScenePersist); !errors.Is(err, cw.ErrScene) || empty.Len() != 0 {
			t.Fatalf("bad direct reference %s: %v", bad, err)
		}
		if err := store.LoadScene(empty, baked); !errors.Is(err, cw.ErrSnapshot) || empty.Len() != 0 {
			t.Fatalf("bad baked reference %s: %v", bad, err)
		}
	}
}

func TestArrayRejectsMalformed(t *testing.T) {
	s := worldtest.NewArrays().Schema()
	before, texts := core.ArrayTableLen(), core.TextTableLen()
	for i, bad := range map[int][]string{
		0: {"null", "[1,null]", "[[]]", "[2,-1]", "[0,1,2,3,4,5,6,7,8]", "[12] true", "[1,]"},
		1: {"[[1,2]]", "[[1,2,1e100]]"}, 2: {`["bad uuid"]`}, 4: {`["not interned",null]`, `["` + strings.Repeat("x", core.MaxTextLen+1) + `"]`},
	} {
		for _, raw := range bad {
			if _, err := cw.ParseJSONValue(&s.Fields[i], []byte(raw)); err == nil {
				t.Fatalf("accepted %s", raw)
			}
		}
	}
	s.Fields[0].Enum = "zero|one"
	if _, err := cw.ParseJSONValue(&s.Fields[0], []byte("[1,2]")); err == nil {
		t.Fatal("invalid enum")
	}
	if core.ArrayTableLen() != before || core.TextTableLen() != texts {
		t.Fatal("rejected input retained")
	}
	empty, err := cw.ParseJSONValue(&s.Fields[2], []byte("[]"))
	if err != nil || empty.Array().Element() != core.KindUUID || empty.Array().Len() != 0 {
		t.Fatal("lost empty array type")
	}
}

func TestArraySnapshotLimits(t *testing.T) {
	types := arrayTypes(t)
	src := loadJSON(t, types, arrayScene(), nil)
	a := storedArrays(t, src, worldtest.ID(1))
	labels := make([]core.Value, 8200)
	for i := range labels {
		labels[i] = core.TextValue(core.MustText(strings.Repeat("x", core.MaxTextLen)))
	}
	large, err := core.NewArray(core.KindText, labels)
	if err != nil {
		t.Fatal(err)
	}
	a[4] = large
	wire := cw.AppendWorld(nil, src, core.SnapshotPersist)
	dst := store.NewStore(types)
	if len(wire) < 1<<21 {
		t.Fatalf("did not exercise four-byte length: %d", len(wire))
	}
	if err := cw.LoadWorld(dst, wire, core.SnapshotPersist); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(wire, cw.AppendWorld(nil, dst, core.SnapshotPersist)) {
		t.Fatal("large array changed")
	}
	// Simulate snapshots from an incompatible producer.
	invalid, err := core.NewArray(core.KindUint, slices.Repeat([]core.Value{core.UintValue(1)}, 9))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []core.Array{invalid, a[2]} {
		a[0] = bad
		empty := store.NewStore(types)
		if err := cw.LoadWorld(empty, cw.AppendWorld(nil, src, core.SnapshotPersist), core.SnapshotPersist); !errors.Is(err, cw.ErrSnapshot) || empty.Len() != 0 {
			t.Fatalf("invalid array loaded: %v", err)
		}
	}
	def := worldtest.NewArrays()
	def[0] = def[4]
	oversize := cw.Define(def)
	oversize.Schema().Fields[0].Element = core.KindText
	oversize.Schema().Fields[0].MaxItems = core.MaxArrayLen
	if err := cw.NewTypes().Add(oversize); !errors.Is(err, cw.ErrComponent) || !strings.Contains(err.Error(), "limit") {
		t.Fatalf("oversize schema accepted: %v", err)
	}
	if err := cw.NewTypes().Add(cw.Define(worldtest.Arrays{})); !errors.Is(err, cw.ErrComponent) {
		t.Fatalf("untyped defaults accepted: %v", err)
	}
}

func arrayTargets(t *testing.T, sc *cw.Scene, owner uuid.UUID) core.Value {
	t.Helper()
	for _, e := range sc.Entities {
		if e.ID != owner {
			continue
		}
		for _, c := range e.Components {
			if c.Name != "worldtest.arrays" {
				continue
			}
			for _, f := range c.Fields {
				if f.ID == 3 {
					return f.Value
				}
			}
		}
	}
	t.Fatal("targets not found")
	return core.Value{}
}

func TestArrayRemint(t *testing.T) {
	types := arrayTypes(t)
	id := worldtest.ID
	raw := strings.Replace(arrayScene(), `"worldtest.arrays":`, fmt.Sprintf(`"unknown.plugin":{"links":[%q]},"worldtest.arrays":`, id(2)), 1)
	sc, err := cw.ParseScene([]byte(raw), types, nil)
	if err != nil {
		t.Fatal(err)
	}
	original := arrayTargets(t, sc, id(1))
	sc.Instances = []cw.Instance{{ID: id(20), Prefab: id(21), Overrides: []cw.Override{
		{Entity: id(22), Component: "worldtest.arrays", Field: "targets", Value: original},
		{Entity: id(22), Component: "unknown.plugin", Field: "links", Raw: []byte(fmt.Sprintf(`[%q]`, id(2)))},
	}}}
	n := 100
	ids, err := sc.RemintChecked(func() uuid.UUID { n++; return id(n) }, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []uuid.UUID{ids[id(2)], ids[id(3)], ids[id(2)], id(9), {}}
	got := arrayTargets(t, sc, ids[id(1)])
	if !slices.Equal(cw.AppendUUIDs(nil, got), want) || sc.Instances[0].Overrides[1].Value != got || original.Array().At(0).UUID() != id(2) {
		t.Fatal("wrong UUID rewrite")
	}
	text, err := cw.MarshalScene(sc, types)
	if err != nil || bytes.Count(text, []byte(idOf(2))) != 2 {
		t.Fatalf("opaque IDs not preserved: %s (%v)", text, err)
	}
}

func TestArrayDelete(t *testing.T) {
	types := arrayTypes(t)
	id := worldtest.ID
	sc, err := cw.ParseScene([]byte(arrayScene()), types, nil)
	if err != nil {
		t.Fatal(err)
	}
	s := loadJSON(t, types, arrayScene(), nil)
	idx := cw.NewRefIndex()
	idx.SetScene(id(30), sc, types)
	targets := []uuid.UUID{id(2), id(3)}
	if plan, err := idx.PlanDelete(targets, cw.RefsFail); err == nil || len(plan.Refs) != 2 {
		t.Fatalf("want one dependency per target: %v (%v)", plan, err)
	}
	plan, err := idx.PlanDelete(targets, cw.RefsNull)
	if err != nil {
		t.Fatal(err)
	}
	if err := cw.ApplyDelete(s, id(30), plan); err != nil {
		t.Fatal(err)
	}
	if changed, err := cw.ApplyDeleteToScene(sc, id(30), plan, nil, types); err != nil || !changed {
		t.Fatalf("delete failed: %v", err)
	}
	got := arrayTargets(t, sc, id(1))
	if !slices.Equal(cw.AppendUUIDs(nil, got), []uuid.UUID{{}, {}, {}, id(9), {}}) || storedArrays(t, s, id(1))[2] != got.Array() {
		t.Fatal("delete lost elements or left stale UUIDs")
	}
}

func TestArrayPrefab(t *testing.T) {
	types := arrayTypes(t)
	id := worldtest.ID
	base, err := cw.ParseScene([]byte(arrayScene()), types, nil)
	if err != nil {
		t.Fatal(err)
	}
	source := func(g uuid.UUID) (*cw.Scene, bool) { return base, g == id(20) }
	sc := &cw.Scene{Instances: []cw.Instance{{ID: id(21), Prefab: id(20)}}}
	sub := func(n int) uuid.UUID { return cw.SubID(id(21), id(n)) }
	n := core.ArrayTableLen()
	preview, _, err := cw.ExpandForPreview(sc, source, types)
	if err != nil || core.ArrayTableLen() != n || arrayTargets(t, preview, sub(1)) != arrayTargets(t, base, id(1)) {
		t.Fatalf("preview retained remapped arrays: %v", err)
	}
	flat, _, err := cw.Expand(sc, source, types)
	if err != nil || !slices.Equal(cw.AppendUUIDs(nil, arrayTargets(t, flat, sub(1))), []uuid.UUID{sub(2), sub(3), sub(2), id(9), {}}) {
		t.Fatalf("bad prefab references: %v", err)
	}
	idx := cw.NewRefIndex()
	idx.SetScene(id(30), flat, types)
	plan, err := idx.PlanDelete([]uuid.UUID{sub(2)}, cw.RefsNull)
	if err != nil {
		t.Fatal(err)
	}
	if changed, err := cw.ApplyDeleteToScene(sc, id(30), plan, source, types); err != nil || !changed {
		t.Fatalf("delete failed: %v", err)
	}
	after, _, err := cw.Expand(sc, source, types)
	if err != nil || !slices.Equal(cw.AppendUUIDs(nil, arrayTargets(t, after, sub(1))), []uuid.UUID{{}, sub(3), {}, id(9), {}}) || arrayTargets(t, base, id(1)).Array().At(0).UUID() != id(2) {
		t.Fatalf("bad prefab override: %v", err)
	}
}

func TestArrayAddedReferences(t *testing.T) {
	types := arrayTypes(t)
	raw := fmt.Sprintf(`{"schema_version":1,"entities":[{"id":%q,"components":{}}],
	"instances":[{"id":%q,"prefab":%q,"added":[{"id":%q,"components":{
	"worldtest.arrays":{"meshes":[%q,%q]}}}]}]}`, idOf(1), idOf(2), idOf(3), idOf(4), idOf(5), idOf(1))
	if _, err := cw.ParseScene([]byte(raw), types, nil); !errors.Is(err, cw.ErrScene) || !strings.Contains(err.Error(), "asset:mesh") {
		t.Fatalf("added entity points to a scene entity as an asset: %v", err)
	}
}

func TestArraySnapshotPreflight(t *testing.T) {
	types := arrayTypes(t)
	s := loadJSON(t, types, arrayScene(), nil)
	// Change the serialized uint array in place. Never construct or
	// intern the forbidden contents on the writing side.
	wire := cw.AppendWorld(nil, s, core.SnapshotPersist)
	values, _ := storedArrays(t, s, worldtest.ID(1)).GetField(1)
	needle := core.AppendField(nil, 1, values)
	start := bytes.Index(wire, needle)
	if start < 0 {
		t.Fatal("missing array payload")
	}
	wire[start+len(needle)-1] = 0x7d
	reader := worldtest.NewTypes()
	ct := cw.Define(worldtest.NewArrays())
	ct.Schema().Fields[0].Flags = "a|b"
	if err := reader.Add(ct); err != nil {
		t.Fatal(err)
	}
	before := core.ArrayTableLen()
	empty := store.NewStore(reader)
	if err := cw.LoadWorld(empty, wire, core.SnapshotPersist); !errors.Is(err, cw.ErrSnapshot) || empty.Len() != 0 || core.ArrayTableLen() != before {
		t.Fatalf("bad flags retained or loaded: %v", err)
	}
}

func TestAppendUUIDsAllocs(t *testing.T) {
	v := core.UUIDValue(worldtest.ID(1))
	a, err := core.NewArray(core.KindUUID, []core.Value{v, v})
	if err != nil {
		t.Fatal(err)
	}
	for _, field := range []core.Value{v, core.ArrayValue(a)} {
		if n := testing.AllocsPerRun(100, func() {
			var buf [2]uuid.UUID
			if cw.AppendUUIDs(buf[:0], field)[0] != v.UUID() {
				t.Fatal("reference not extracted")
			}
		}); n != 0 {
			t.Fatalf("allocated %v times", n)
		}
	}
}
