package world_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func TestParseOnRefs(t *testing.T) {
	for s, want := range map[string]world.OnRefs{"": world.RefsFail, "fail": world.RefsFail, "null": world.RefsNull, "cascade": world.RefsCascade} {
		if got, err := world.ParseOnRefs(s); err != nil || got != want {
			t.Errorf("ParseOnRefs(%q) = %v, %v; want %v", s, got, err, want)
		}
		if s != "" && want.String() != s {
			t.Errorf("%v.String() = %q", want, want.String())
		}
	}
	if _, err := world.ParseOnRefs("ignore"); core.CodeOf(err) != core.CodeInvalid {
		t.Fatalf("ParseOnRefs(ignore): %v, want invalid", err)
	}
}

func target(e uuid.UUID, to uuid.UUID, parent uuid.UUID) world.SceneEntity {
	se := world.SceneEntity{ID: e, Components: []world.SceneComponent{{Name: "worldtest.body", Fields: []world.SceneField{{ID: 5, Value: core.UUIDValue(to)}}}}}
	if parent != (uuid.UUID{}) {
		se.Components = append(se.Components, parentComp(parent))
	}
	return se
}

// targets returns each entity's worldtest.body target in an expanded scene.
func targets(sc *world.Scene) map[uuid.UUID]uuid.UUID {
	out := map[uuid.UUID]uuid.UUID{}
	for _, e := range sc.Entities {
		for _, c := range e.Components {
			for _, f := range c.Fields {
				if c.Name == "worldtest.body" && f.ID == 5 {
					out[e.ID] = f.Value.UUID()
				}
			}
		}
	}
	return out
}

// TestDeleteRefsInUnloadedScene: an unloaded sub-scene is indexed from its
// file; its references to an entity of a loaded scene are found wherever
// they are held (a plain entity, an entity a prefab instance added, an
// override on a prefab's entity), and a delete changes the file without
// changing the prefab: a reference held by a prefab entity is cleared by
// an override, a prefab entity is deleted through the instance's removed
// list. The file is rewritten atomically.
func TestDeleteRefsInUnloadedScene(t *testing.T) {
	types := worldtest.NewTypes()
	loaded, unloaded, guid := id(500), id(501), id(700)
	x, x2 := id(1), id(2) // in the loaded scene; x2 is x's child
	prefab := &world.Scene{Entities: []world.SceneEntity{target(id(30), uuid.UUID{}, uuid.UUID{}), target(id(31), uuid.UUID{}, id(30)), target(id(32), uuid.UUID{}, id(31))}}
	lib := library{guid: prefab}
	in := world.Instance{
		ID: id(40), Prefab: guid,
		Overrides: []world.Override{{Entity: id(31), Component: "worldtest.body", Field: "target", Value: core.UUIDValue(x2)}},
		Added:     []world.SceneEntity{target(id(41), x, id(30))},
	}
	sub := &world.Scene{Entities: []world.SceneEntity{target(id(20), x, uuid.UUID{}), target(id(21), id(20), uuid.UUID{})}, Instances: []world.Instance{in}}
	file := mustMarshal(t, sub)

	index := func(t *testing.T) *world.RefIndex {
		idx := world.NewRefIndex()
		idx.SetScene(loaded, &world.Scene{Entities: []world.SceneEntity{ent(x, 0, uuid.UUID{}), ent(x2, 0, x)}}, types)
		if err := idx.IndexFile(unloaded, file, types, nil, lib.source); err != nil {
			t.Fatal(err)
		}
		return idx
	}
	viaPrefab := world.SubID(in.ID, id(31))
	expand := func(t *testing.T, sc *world.Scene) *world.Scene {
		flat, _, err := world.Expand(sc, lib.source, types)
		if err != nil {
			t.Fatal(err)
		}
		return flat
	}

	idx := index(t)
	if s, ok := idx.Scene(viaPrefab); !ok || s != unloaded {
		t.Fatalf("the prefab instance's entity is not indexed in the sub-scene: %v %t", s, ok)
	}
	p, err := idx.PlanDelete([]uuid.UUID{x}, world.RefsFail)
	if core.CodeOf(err) != core.CodeInvalid || len(p.Refs) != 3 {
		t.Fatalf("fail: %v, references %v; want 3 from the unloaded sub-scene", err, p.Refs)
	}

	t.Run("null", func(t *testing.T) {
		idx := index(t)
		p, err := idx.PlanDelete([]uuid.UUID{x}, world.RefsNull)
		if err != nil {
			t.Fatal(err)
		}
		sc := mustParse(t, file, nil)
		if changed, err := world.ApplyDeleteToScene(sc, unloaded, p, lib.source, types); err != nil || !changed {
			t.Fatalf("changed %t, %v", changed, err)
		}
		got := targets(expand(t, sc))
		for _, e := range []uuid.UUID{id(20), id(41), viaPrefab} {
			if got[e] != (uuid.UUID{}) {
				t.Errorf("%s still refers to %s", e, got[e])
			}
		}
		if got[id(21)] != id(20) {
			t.Error("a reference outside the delete was cleared")
		}
		if len(sc.Instances[0].Overrides) != 1 || !slices.Equal(prefab.Entities[1].Components[0].Fields, []world.SceneField{{ID: 5, Value: core.UUIDValue(uuid.UUID{})}}) {
			t.Fatal("the override was not replaced, or the prefab changed")
		}
	})

	t.Run("cascade, written to disk", func(t *testing.T) {
		idx := index(t)
		p, err := idx.PlanDelete([]uuid.UUID{x}, world.RefsCascade)
		if err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "sub.scene"), file, 0o644); err != nil {
			t.Fatal(err)
		}
		root, err := os.OpenRoot(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer root.Close()
		written, err := world.RewriteFiles(root, []string{"sub.scene"}, func(_ string, data []byte) ([]byte, error) {
			sc, err := world.ParseScene(data, types, nil)
			if err != nil {
				return nil, err
			}
			if _, err := world.ApplyDeleteToScene(sc, unloaded, p, lib.source, types); err != nil {
				return nil, err
			}
			return world.MarshalScene(sc, types)
		})
		if err != nil || len(written) != 1 {
			t.Fatalf("wrote %v, %v", written, err)
		}
		data, _ := os.ReadFile(filepath.Join(dir, "sub.scene"))
		sc := mustParse(t, data, nil)
		wantRemoved := []uuid.UUID{id(31), id(32)}
		slices.SortFunc(wantRemoved, uuid.UUID.Compare)
		if !slices.Equal(sc.Instances[0].Removed, wantRemoved) {
			t.Fatalf("removed %v, want the prefab entity that referred and its child", sc.Instances[0].Removed)
		}
		got := targets(expand(t, sc))
		// 20 refers to x, 21 to 20, 41 to x; the prefab's 31 (through its
		// override) to x2, and 32 is its child. Only the instance root
		// stays.
		if _, ok := got[world.SubID(in.ID, id(30))]; len(got) != 1 || !ok {
			t.Fatalf("left %v, want only the instance root", got)
		}
		idx.Apply(p)
		if s, ok := idx.Scene(viaPrefab); ok {
			t.Fatalf("the index still holds the deleted entity in %s", s)
		}
	})

	t.Run("stale", func(t *testing.T) {
		idx := index(t)
		p, _ := idx.PlanDelete([]uuid.UUID{x}, world.RefsCascade)
		other := &world.Scene{Entities: []world.SceneEntity{target(id(20), x, uuid.UUID{})}}
		if _, err := world.ApplyDeleteToScene(other, unloaded, p, lib.source, types); core.CodeOf(err) != core.CodeConflict {
			t.Fatalf("got %v, want a conflict for a scene the index does not describe", err)
		}
	})
}

// TestDeleteWholeInstanceInFile: a prefab instance whose entities are all
// deleted leaves the file, so a part the prefab gains later does not appear
// there. One that keeps an entity stays.
func TestDeleteWholeInstanceInFile(t *testing.T) {
	types := worldtest.NewTypes()
	room, prefab, house, r, part, added := id(900), id(100), id(50), id(1), id(2), id(20)
	in := id(10)
	base := world.Scene{Entities: []world.SceneEntity{ent(r, 0, uuid.UUID{}), ent(part, 0, r)}}
	src := library{prefab: &base}.source
	for _, tc := range []struct {
		name    string
		parent  uuid.UUID
		added   []world.SceneEntity
		removed []uuid.UUID
		target  uuid.UUID
		left    int // instances in the file
	}{
		{"with its parent", house, nil, nil, house, 0},
		{"with its parent and an added entity", house, []world.SceneEntity{ent(added, 0, r)}, nil, house, 0},
		{"its root", uuid.UUID{}, nil, nil, world.SubID(in, r), 0},
		{"one part", uuid.UUID{}, nil, nil, world.SubID(in, part), 1},
		{"its last entity, an added one", uuid.UUID{}, []world.SceneEntity{ent(added, 0, uuid.UUID{})}, []uuid.UUID{r, part}, added, 0},
		{"an added entity", uuid.UUID{}, []world.SceneEntity{ent(added, 0, r)}, nil, added, 1},
	} {
		sc := &world.Scene{
			Entities:  []world.SceneEntity{ent(house, 0, uuid.UUID{})},
			Instances: []world.Instance{{ID: in, Prefab: prefab, Parent: tc.parent, Added: tc.added, Removed: tc.removed}},
		}
		flat, _, err := world.Expand(sc, src, types)
		if err != nil {
			t.Fatal(err)
		}
		idx := world.NewRefIndex()
		idx.SetScene(room, flat, types)
		p, err := idx.PlanDelete([]uuid.UUID{tc.target}, world.RefsFail)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := world.ApplyDeleteToScene(sc, room, p, src, types); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if len(sc.Instances) != tc.left {
			t.Errorf("%s: %d instances in the file, want %d", tc.name, len(sc.Instances), tc.left)
		}
	}
}
