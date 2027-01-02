package world_test

import (
	"fmt"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

// TestSceneRemint: duplicating a scene mints new IDs for its entities,
// instances and added entities, and remaps every reference inside the
// copy (parents, entity fields, override values, instance parents, and
// derived IDs of entities inside an instance), leaving prefab-space IDs
// alone. The copy shares no ID with the original and round-trips through
// the canonical form.
func TestSceneRemint(t *testing.T) {
	types := worldtest.NewTypes()
	id := func(n int) string { return worldtest.ID(n).String() }
	prefab := worldtest.ID(500)
	inPrefab := worldtest.ID(20)
	src := fmt.Sprintf(`{
  "schema_version": 1,
  "entities": [
    {"id": %[1]q, "components": {"worldtest.body": {"mass": 1, "target": %[2]q}}},
    {"id": %[2]q, "components": {"world.parent": {"entity": %[1]q}, "worldtest.body": {"mass": 2, "target": %[6]q}}}
  ],
  "instances": [
    {"id": %[3]q, "prefab": %[4]q, "parent": %[2]q,
     "overrides": [{"entity": %[5]q, "component": "worldtest.body", "field": "target", "value": %[1]q}],
     "removed": [%[7]q],
     "added": [{"id": %[8]q, "components": {"world.parent": {"entity": %[5]q}, "worldtest.body": {"mass": 3, "target": %[2]q}}}]}
  ]
}
`, id(1), id(2), id(3), prefab, inPrefab, world.SubID(worldtest.ID(3), inPrefab), id(21), id(4))
	sc, err := world.ParseScene([]byte(src), types, world.SceneMigrations())
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	mint := func() uuid.UUID { n++; return worldtest.ID(900 + n) }
	ids := sc.Remint(mint, func(p uuid.UUID) ([]uuid.UUID, bool) {
		if p != prefab {
			return nil, false
		}
		return []uuid.UUID{inPrefab, worldtest.ID(21)}, true
	})
	if len(ids) != 4 {
		t.Fatalf("minted %d IDs, want 4 (two entities, one instance, one added entity): %v", len(ids), ids)
	}
	e1, e2, inst, added := ids[worldtest.ID(1)], ids[worldtest.ID(2)], ids[worldtest.ID(3)], ids[worldtest.ID(4)]
	body := func(e world.SceneEntity) (float64, uuid.UUID, uuid.UUID) {
		var mass float64
		var target, parent uuid.UUID
		for _, c := range e.Components {
			for _, f := range c.Fields {
				switch {
				case c.Name == "worldtest.body" && f.Value.Kind() == core.KindUUID:
					target = f.Value.UUID()
				case c.Name == "worldtest.body" && f.Value.Kind() == core.KindFloat64:
					mass = f.Value.Float64()
				case c.Name == "world.parent":
					parent = f.Value.UUID()
				}
			}
		}
		return mass, target, parent
	}
	for _, e := range sc.Entities {
		mass, target, parent := body(e)
		switch mass {
		case 1:
			if e.ID != e1 || target != e2 || parent != (uuid.UUID{}) {
				t.Errorf("entity 1: %s, target %s, parent %s", e.ID, target, parent)
			}
		case 2:
			if e.ID != e2 || parent != e1 || target != world.SubID(inst, inPrefab) {
				t.Errorf("entity 2: %s, parent %s, target %s (want the derived ID in the new instance)", e.ID, parent, target)
			}
		default:
			t.Errorf("unexpected entity %+v", e)
		}
	}
	in := sc.Instances[0]
	if in.ID != inst || in.Parent != e2 || in.Prefab != prefab {
		t.Errorf("instance: %+v", in)
	}
	if o := in.Overrides[0]; o.Entity != inPrefab || o.Value.UUID() != e1 {
		t.Errorf("override: entity %s (prefab space, kept), value %s (remapped)", o.Entity, o.Value.UUID())
	}
	if len(in.Removed) != 1 || in.Removed[0] != worldtest.ID(21) {
		t.Errorf("removed: %v", in.Removed)
	}
	if mass, target, parent := body(in.Added[0]); in.Added[0].ID != added || parent != inPrefab || target != e2 || mass != 3 {
		t.Errorf("added: %s, parent %s, target %s", in.Added[0].ID, parent, target)
	}
	// The copy is canonical and parses back.
	b, err := world.MarshalScene(sc, types)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := world.ParseScene(b, types, world.SceneMigrations()); err != nil {
		t.Fatalf("the reminted scene does not parse: %v\n%s", err, b)
	}
}
