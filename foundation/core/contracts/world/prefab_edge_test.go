package world_test

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

// library is a PrefabSource backed by a map.
type library map[uuid.UUID]*world.Scene

func (l library) source(g uuid.UUID) (*world.Scene, bool) {
	sc, ok := l[g]
	return sc, ok
}

func parentComp(p uuid.UUID) world.SceneComponent {
	return world.SceneComponent{Name: "world.parent", Fields: []world.SceneField{{ID: 1, Value: core.UUIDValue(p)}}}
}

func bodyComp(count int64) world.SceneComponent {
	return world.SceneComponent{Name: "worldtest.body", Fields: []world.SceneField{{ID: 6, Value: core.IntValue(count)}}}
}

// ent builds a scene entity with a body and, unless parent is nil, a
// parent.
func ent(e uuid.UUID, count int64, parent uuid.UUID) world.SceneEntity {
	se := world.SceneEntity{ID: e, Components: []world.SceneComponent{bodyComp(count)}}
	if parent != (uuid.UUID{}) {
		se.Components = append(se.Components, parentComp(parent))
	}
	return se
}

// flatInfo reads each entity's parent and body count from an expanded
// scene.
func flatInfo(sc *world.Scene) (parents map[uuid.UUID]uuid.UUID, counts map[uuid.UUID]int64) {
	parents, counts = map[uuid.UUID]uuid.UUID{}, map[uuid.UUID]int64{}
	for _, e := range sc.Entities {
		parents[e.ID] = uuid.UUID{}
		for _, c := range e.Components {
			for _, f := range c.Fields {
				switch {
				case c.Name == "world.parent" && f.ID == 1:
					parents[e.ID] = f.Value.UUID()
				case c.Name == "worldtest.body" && f.ID == 6:
					counts[e.ID] = f.Value.Int()
				}
			}
		}
	}
	return parents, counts
}

func diagKinds(ds []world.Diagnostic) []string {
	var ks []string
	for _, d := range ds {
		ks = append(ks, d.Kind)
	}
	slices.Sort(ks)
	return ks
}

// TestPrefabDepthCap: a chain of MaxPrefabDepth nested prefabs expands; one
// more level fails with an error that names the cap and the chain.
func TestPrefabDepthCap(t *testing.T) {
	types := worldtest.NewTypes()
	// chainOf builds prefabs 1..n, prefab k holding one entity and an
	// instance of prefab k+1, and a scene holding an instance of prefab 1.
	chainOf := func(n int) (*world.Scene, library) {
		lib := library{}
		for k := 1; k <= n; k++ {
			p := &world.Scene{Entities: []world.SceneEntity{ent(id(1000+k), int64(k), uuid.UUID{})}}
			if k < n {
				p.Instances = []world.Instance{{ID: id(2000 + k), Prefab: id(3000 + k + 1), Parent: id(1000 + k)}}
			}
			lib[id(3000+k)] = p
		}
		return &world.Scene{Instances: []world.Instance{{ID: id(2000), Prefab: id(3001)}}}, lib
	}

	sc, lib := chainOf(world.MaxPrefabDepth)
	flat, diags, err := world.Expand(sc, lib.source, types)
	if err != nil {
		t.Fatalf("%d nested prefabs: %v", world.MaxPrefabDepth, err)
	}
	if len(flat.Entities) != world.MaxPrefabDepth || len(diags) != 0 {
		t.Fatalf("%d entities, %d diagnostics; want %d, 0", len(flat.Entities), len(diags), world.MaxPrefabDepth)
	}

	sc, lib = chainOf(world.MaxPrefabDepth + 1)
	_, _, err = world.Expand(sc, lib.source, types)
	if !errors.Is(err, world.ErrScene) {
		t.Fatalf("%d nested prefabs: got %v, want ErrScene", world.MaxPrefabDepth+1, err)
	}
	for _, want := range []string{"MaxPrefabDepth (16)", id(3000 + world.MaxPrefabDepth + 1).String(), id(3001).String() + " -> "} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("depth error %q does not mention %q", err, want)
		}
	}
}

// TestPrefabIndirectCycle: A contains B contains A is refused, whether the
// cycle starts at the scene's instance or deeper, and the error names the
// cycle; a diamond (two prefabs sharing a third) is not a cycle.
func TestPrefabIndirectCycle(t *testing.T) {
	types := worldtest.NewTypes()
	a, b, c, x := id(300), id(301), id(302), id(303)
	inst := func(n int, g uuid.UUID) world.Instance { return world.Instance{ID: id(n), Prefab: g} }
	lib := library{
		a: {Entities: []world.SceneEntity{ent(id(1), 1, uuid.UUID{})}, Instances: []world.Instance{inst(10, b)}},
		b: {Entities: []world.SceneEntity{ent(id(2), 2, uuid.UUID{})}, Instances: []world.Instance{inst(11, a)}},
		x: {Instances: []world.Instance{inst(12, a)}},
	}
	for name, top := range map[string]uuid.UUID{"at the top": a, "below another prefab": x} {
		t.Run(name, func(t *testing.T) {
			_, _, err := world.Expand(&world.Scene{Instances: []world.Instance{inst(20, top)}}, lib.source, types)
			if !errors.Is(err, world.ErrScene) {
				t.Fatalf("got %v, want ErrScene", err)
			}
			cycle := a.String() + " -> " + b.String() + " -> " + a.String()
			if !strings.Contains(err.Error(), "prefab cycle "+cycle) {
				t.Fatalf("error %q does not name the cycle %s", err, cycle)
			}
		})
	}

	// A diamond: d holds instances of e and f, both of which hold c.
	d, e, f := id(310), id(311), id(312)
	diamond := library{
		c: {Entities: []world.SceneEntity{ent(id(3), 3, uuid.UUID{})}},
		e: {Instances: []world.Instance{inst(13, c)}},
		f: {Instances: []world.Instance{inst(14, c), inst(15, c)}},
		d: {Instances: []world.Instance{inst(16, e), inst(17, f)}},
	}
	flat, _, err := world.Expand(&world.Scene{Instances: []world.Instance{inst(21, d), inst(22, c)}}, diamond.source, types)
	if err != nil {
		t.Fatalf("a diamond was refused: %v", err)
	}
	if len(flat.Entities) != 4 {
		t.Fatalf("diamond expands to %d entities, want 4", len(flat.Entities))
	}
}

// TestPrefabBaseReparentsOverridden: the base prefab moves an entity that an
// instance overrides (blueprint §15.7). The overrides name the entity, so
// they keep applying; where the new parent is gone from the instance the
// entity is re-homed to the instance root with a diagnostic; an override of
// the entity's own parent link that the base no longer has is kept as an
// orphan and written back unchanged.
func TestPrefabBaseReparentsOverridden(t *testing.T) {
	types := worldtest.NewTypes()
	guid := id(100)
	r, a, b, c := id(1), id(2), id(3), id(4) // prefab entities
	added, owner := id(20), id(50)           // instance-added child; the instance's parent in the scene

	// Version 1 of the base: r holds a, b and c.
	v1 := &world.Scene{Entities: []world.SceneEntity{ent(r, 0, uuid.UUID{}), ent(a, 0, r), ent(b, 0, r), ent(c, 0, r)}}
	in := world.Instance{
		ID: id(10), Prefab: guid, Parent: owner,
		Overrides: []world.Override{{Entity: a, Component: "worldtest.body", Field: "count", Value: core.IntValue(7)}},
		Removed:   []uuid.UUID{b},
		Added:     []world.SceneEntity{ent(added, 9, a)},
	}
	sc := &world.Scene{Entities: []world.SceneEntity{ent(owner, 0, uuid.UUID{})}, Instances: []world.Instance{in}}
	sub := func(e uuid.UUID) uuid.UUID { return world.SubID(in.ID, e) }

	flat, diags, err := world.Expand(sc, library{guid: v1}.source, types)
	if err != nil || len(diags) != 0 {
		t.Fatalf("version 1: %v, diagnostics %+v", err, diags)
	}
	parents, counts := flatInfo(flat)
	if parents[sub(a)] != sub(r) || counts[sub(a)] != 7 || parents[added] != sub(a) {
		t.Fatalf("version 1: a under %s with count %d, added under %s", parents[sub(a)], counts[sub(a)], parents[added])
	}

	// Version 2: the base moves a under b, which this instance removed.
	v2 := &world.Scene{Entities: []world.SceneEntity{ent(r, 0, uuid.UUID{}), ent(a, 0, b), ent(b, 0, r), ent(c, 0, r)}}
	flat, diags, err = world.Expand(sc, library{guid: v2}.source, types)
	if err != nil {
		t.Fatal(err)
	}
	if k := diagKinds(diags); !slices.Equal(k, []string{"rehomed"}) || diags[0].Entity != a || diags[0].Instance != in.ID {
		t.Fatalf("version 2 diagnostics %+v", diags)
	}
	parents, counts = flatInfo(flat)
	if parents[sub(a)] != sub(r) {
		t.Errorf("a was not re-homed to the instance root: parent %s", parents[sub(a)])
	}
	if counts[sub(a)] != 7 {
		t.Errorf("a's override was lost: count %d", counts[sub(a)])
	}
	if parents[added] != sub(a) {
		t.Errorf("the added child did not follow a: parent %s", parents[added])
	}

	// Version 3: the instance also moved a under c (an override of its
	// parent link), and the base now makes a a root of its own.
	in3 := in
	in3.Overrides = append(slices.Clone(in.Overrides), world.Override{Entity: a, Component: "world.parent", Field: "entity", Value: core.UUIDValue(c)})
	sc3 := &world.Scene{Entities: sc.Entities, Instances: []world.Instance{in3}}
	if flat, diags, err = world.Expand(sc3, library{guid: v1}.source, types); err != nil || len(diags) != 0 {
		t.Fatalf("version 1 with the parent override: %v, %+v", err, diags)
	}
	if parents, _ = flatInfo(flat); parents[sub(a)] != sub(c) {
		t.Fatalf("the parent override did not apply on version 1: parent %s", parents[sub(a)])
	}
	v3 := &world.Scene{Entities: []world.SceneEntity{ent(r, 0, uuid.UUID{}), ent(a, 0, uuid.UUID{}), ent(b, 0, r), ent(c, 0, r)}}
	flat, diags, err = world.Expand(sc3, library{guid: v3}.source, types)
	if err != nil {
		t.Fatal(err)
	}
	if k := diagKinds(diags); !slices.Equal(k, []string{"orphan_override"}) || diags[0].Entity != a || !strings.Contains(diags[0].Detail, "world.parent.entity") {
		t.Fatalf("version 3 diagnostics %+v", diags)
	}
	parents, counts = flatInfo(flat)
	if parents[sub(a)] != owner || counts[sub(a)] != 7 {
		t.Errorf("version 3: a under %s with count %d; want the instance's parent and 7", parents[sub(a)], counts[sub(a)])
	}
	// The orphan stays in the instance and is written back unchanged.
	out := mustMarshal(t, sc3)
	back := mustParse(t, out, nil)
	if len(back.Instances[0].Overrides) != 2 || !bytes.Equal(mustMarshal(t, back), out) {
		t.Fatalf("the orphaned parent override was lost on write:\n%s", out)
	}
}

// TestPrefabRehomeWithoutRoot: when the instance removes the prefab's root,
// a child it added under the root hangs from the instance's parent, as the
// prefab's own orphaned entities do, instead of becoming a scene root.
func TestPrefabRehomeWithoutRoot(t *testing.T) {
	types := worldtest.NewTypes()
	guid := id(100)
	r, a := id(1), id(2)
	base := &world.Scene{Entities: []world.SceneEntity{ent(r, 0, uuid.UUID{}), ent(a, 0, r)}}
	owner := id(50)
	in := world.Instance{ID: id(10), Prefab: guid, Parent: owner, Removed: []uuid.UUID{r}, Added: []world.SceneEntity{ent(id(20), 0, r)}}
	flat, diags, err := world.Expand(&world.Scene{Entities: []world.SceneEntity{ent(owner, 0, uuid.UUID{})}, Instances: []world.Instance{in}}, library{guid: base}.source, types)
	if err != nil {
		t.Fatal(err)
	}
	if k := diagKinds(diags); !slices.Equal(k, []string{"rehomed", "rehomed"}) {
		t.Fatalf("diagnostics %+v", diags)
	}
	parents, _ := flatInfo(flat)
	if parents[world.SubID(in.ID, a)] != owner || parents[id(20)] != owner {
		t.Fatalf("parents after removing the root: a %s, added %s; want %s", parents[world.SubID(in.ID, a)], parents[id(20)], owner)
	}
}

func TestSceneParentSharingPrefabID(t *testing.T) {
	root, instance, prefab := id(1), id(2), id(3)
	lib := library{prefab: {Entities: []world.SceneEntity{ent(root, 1, uuid.UUID{})}}}
	sc := &world.Scene{Entities: []world.SceneEntity{ent(root, 2, uuid.UUID{})}, Instances: []world.Instance{{ID: instance, Prefab: prefab, Parent: root}}}
	flat, _, err := world.Expand(sc, lib.source, worldtest.NewTypes())
	if err != nil {
		t.Fatal(err)
	}
	parents, _ := flatInfo(flat)
	if got := parents[world.SubID(instance, root)]; got != root {
		t.Fatalf("parent %s, want %s", got, root)
	}
}

// TestPrefabParentOverrideLoop: a parent override that makes a loop, or a
// re-homing that would, leaves every entity under the instance's parent.
func TestPrefabParentOverrideLoop(t *testing.T) {
	prefab, r, a, b, c, added, owner := id(100), id(1), id(2), id(3), id(4), id(20), id(50)
	none := uuid.UUID{}
	root := ent(r, 0, none)
	root.Components = append(root.Components, parentComp(none)) // so that an override can set it
	second := ent(b, 0, none)
	second.Components = append(second.Components, parentComp(none))
	type links map[uuid.UUID]uuid.UUID
	for _, tc := range []struct {
		name    string
		prefab  []world.SceneEntity
		parents links // the overrides
		added   []world.SceneEntity
		removed []uuid.UUID
		want    links // in prefab space; owner is the instance's parent
		diags   []string
	}{
		{"the prefab moved c under a", []world.SceneEntity{root, ent(a, 0, r), ent(c, 0, a)}, links{a: c}, nil, nil,
			links{r: owner, a: r, c: a}, []string{"orphan_override"}},
		{"under itself", []world.SceneEntity{root, ent(a, 0, r)}, links{a: a}, nil, nil,
			links{r: owner, a: r}, []string{"orphan_override"}},
		{"root under its child", []world.SceneEntity{root, ent(a, 0, r)}, links{r: a}, nil, nil,
			links{r: owner, a: r}, []string{"orphan_override"}},
		{"root outside", []world.SceneEntity{root, ent(a, 0, r)}, links{r: owner}, nil, nil,
			links{r: owner, a: r}, []string{"rehomed"}},
		{"above the root, outside", []world.SceneEntity{root, ent(a, 0, r), second}, links{r: b, b: owner}, nil, nil,
			links{r: b, a: r, b: owner}, []string{"rehomed"}},
		{"taking one back closes another", []world.SceneEntity{root, ent(a, 0, c), ent(b, 0, c), ent(c, 0, a)}, links{a: r, c: b}, nil, nil,
			links{r: owner, a: r, b: c, c: a}, []string{"orphan_override"}},
		{"under an added child", []world.SceneEntity{root, ent(a, 0, r)}, links{a: added}, []world.SceneEntity{ent(added, 0, a)}, nil,
			links{r: owner, a: r, added: a}, []string{"orphan_override"}},
		{"its own parent is removed", []world.SceneEntity{root, ent(a, 0, b), ent(b, 0, r), ent(c, 0, a)}, links{a: c}, nil, []uuid.UUID{b},
			links{r: owner, a: r, c: a}, []string{"orphan_override", "rehomed"}},
	} {
		in := world.Instance{ID: id(10), Prefab: prefab, Parent: owner, Added: tc.added, Removed: tc.removed}
		for _, e := range []uuid.UUID{r, a, b, c} {
			if to, ok := tc.parents[e]; ok {
				in.Overrides = append(in.Overrides, world.Override{Entity: e, Component: "world.parent", Field: "entity", Value: core.UUIDValue(to)})
			}
		}
		sc := &world.Scene{Entities: []world.SceneEntity{ent(owner, 0, none)}, Instances: []world.Instance{in}}
		flat, diags, err := world.Expand(sc, library{prefab: {Entities: tc.prefab}}.source, worldtest.NewTypes())
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if k := diagKinds(diags); !slices.Equal(k, tc.diags) {
			t.Errorf("%s: diagnostics %+v, want %v", tc.name, diags, tc.diags)
		}
		parents, _ := flatInfo(flat)
		scene := func(e uuid.UUID) uuid.UUID {
			if e == owner || e == added {
				return e
			}
			return world.SubID(in.ID, e)
		}
		for e, want := range tc.want {
			if got := parents[scene(e)]; got != scene(want) {
				t.Errorf("%s: entity %s hangs from %s, want %s", tc.name, e, got, scene(want))
			}
		}
	}
}
