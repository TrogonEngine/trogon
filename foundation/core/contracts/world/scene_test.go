package world_test

import (
	"bytes"
	"encoding/json/jsontext"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func id(n int) uuid.UUID { return worldtest.ID(n) }

func mustParse(t *testing.T, data []byte, migs *world.Migrations) *world.Scene {
	t.Helper()
	sc, err := world.ParseScene(data, worldtest.NewTypes(), migs)
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

func mustMarshal(t *testing.T, sc *world.Scene) []byte {
	t.Helper()
	b, err := world.MarshalScene(sc, worldtest.NewTypes())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestSceneFixtures: every archived scene file of every past version
// parses (through the migrations to this version) and writes back as the
// archived canonical form of the current version. A fixture of the current
// version must be byte-identical after parse and write.
func TestSceneFixtures(t *testing.T) {
	files, err := filepath.Glob("testdata/scenes/v*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no fixtures: %v", err)
	}
	want, err := os.ReadFile("testdata/scenes/current.golden")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		t.Run(filepath.Base(f), func(t *testing.T) {
			data, err := os.ReadFile(f)
			if err != nil {
				t.Fatal(err)
			}
			got := mustMarshal(t, mustParse(t, data, world.SceneMigrations()))
			if !bytes.Equal(got, want) {
				t.Fatalf("%s migrates to:\n%s\nwant (current.golden):\n%s", f, got, want)
			}
		})
	}
	// The golden is canonical: parse, write gives the same bytes.
	if got := mustMarshal(t, mustParse(t, want, nil)); !bytes.Equal(got, want) {
		t.Fatalf("current.golden is not canonical; it writes as:\n%s", got)
	}
}

func TestCanonicalOrderAndFloats(t *testing.T) {
	// Out of order, oddly spaced, -0, a non-shortest float, uppercase UUID.
	in := `{"entities":[
	 {"components":{"worldtest.body":{"mass":0.30000000000000004,"position":[-0, 1e2, 0.1000000000]},"world.parent":{"entity":"` + strings.ToUpper(id(1).String()) + `"}},"id":"` + id(2).String() + `"},
	 {"id":"` + id(1).String() + `","components":{}}],
	 "schema_version":1}`
	got := string(mustMarshal(t, mustParse(t, []byte(in), nil)))
	want := `{
  "schema_version": 1,
  "entities": [`
	if !strings.HasPrefix(got, want) {
		t.Fatalf("header:\n%s", got)
	}
	for _, frag := range []string{
		`"position": [0, 100, 0.1]`,
		`"mass": 0.30000000000000004`,
		`"entity": "` + id(1).String() + `"`,
	} {
		if !strings.Contains(got, frag) {
			t.Errorf("missing %s in:\n%s", frag, got)
		}
	}
	// Entities sorted by ID, components by name.
	i1, i2 := strings.Index(got, id(1).String()), strings.Index(got, `"id": "`+id(2).String())
	if (id(1).Compare(id(2)) < 0) != (i1 < i2) {
		t.Error("entities are not in stable-ID order")
	}
	if strings.Index(got, "world.parent") > strings.Index(got, "worldtest.body") {
		t.Error("components are not in name order")
	}
}

func TestParseSceneRejects(t *testing.T) {
	ent := `{"id":"` + id(1).String() + `","components":{}}`
	cases := map[string]string{
		"duplicate key":       `{"schema_version":1,"schema_version":1,"entities":[]}`,
		"duplicate component": `{"schema_version":1,"entities":[{"id":"` + id(1).String() + `","components":{"world.parent":{},"world.parent":{}}}]}`,
		"duplicate entity":    `{"schema_version":1,"entities":[` + ent + `,` + ent + `]}`,
		"newer version":       `{"schema_version":99,"entities":[]}`,
		"no version":          `{"entities":[]}`,
		"unknown member":      `{"schema_version":1,"entities":[],"extra":1}`,
		"unknown field":       `{"schema_version":1,"entities":[{"id":"` + id(1).String() + `","components":{"world.parent":{"nope":1}}}]}`,
		"wrong kind":          `{"schema_version":1,"entities":[{"id":"` + id(1).String() + `","components":{"worldtest.body":{"position":1}}}]}`,
		"out of range":        `{"schema_version":1,"entities":[{"id":"` + id(1).String() + `","components":{"worldtest.body":{"health":101}}}]}`,
		"float overflow":      `{"schema_version":1,"entities":[{"id":"` + id(1).String() + `","components":{"worldtest.body":{"position":[1e39,0,0]}}}]}`,
		"int that is a float": `{"schema_version":1,"entities":[{"id":"` + id(1).String() + `","components":{"worldtest.body":{"count":1.5}}}]}`,
		"nil entity id":       `{"schema_version":1,"entities":[{"id":"00000000-0000-0000-0000-000000000000","components":{}}]}`,
		"short vector":        `{"schema_version":1,"entities":[{"id":"` + id(1).String() + `","components":{"worldtest.body":{"position":[1,2]}}}]}`,
	}
	for name, in := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := world.ParseScene([]byte(in), worldtest.NewTypes(), nil)
			if !errors.Is(err, world.ErrScene) {
				t.Fatalf("got %v, want ErrScene", err)
			}
		})
	}
}

// TestUnknownComponentKept: a component of a type this build does not
// know is kept as opaque, canonicalized JSON and written back.
func TestUnknownComponentKept(t *testing.T) {
	in := `{"schema_version":1,"entities":[{"id":"` + id(1).String() + `","components":{"gone.plugin":{"z":1,"a":[true, null]}}}]}`
	sc := mustParse(t, []byte(in), nil)
	c := sc.Entities[0].Components[0]
	if c.Known() || c.Name != "gone.plugin" {
		t.Fatalf("component %+v", c)
	}
	out := mustMarshal(t, sc)
	if !strings.Contains(string(out), `"a": [`) || strings.Index(string(out), `"a"`) > strings.Index(string(out), `"z"`) {
		t.Fatalf("opaque component not kept canonically:\n%s", out)
	}
	if again := mustMarshal(t, mustParse(t, out, nil)); !bytes.Equal(out, again) {
		t.Fatal("opaque component not stable")
	}
}

// TestMigrations: migrations run in order from the file's version, are
// pure functions of the document, and a missing step fails.
func TestMigrations(t *testing.T) {
	var migs world.Migrations
	// A hypothetical history: v1 called the body component "old.body" with
	// a field "pos"; v2 renamed it.
	if err := migs.Add(world.Migration{From: 1, Name: "rename body", Apply: func(d *world.Document) error {
		world.RenameComponent(d, "old.body", "worldtest.body")
		return world.EditComponent(d, "worldtest.body", func(f map[string]jsontext.Value) error {
			if v, ok := f["pos"]; ok {
				delete(f, "pos")
				f["position"] = v
			}
			return nil
		})
	}}); err != nil {
		t.Fatal(err)
	}
	if err := migs.Add(world.Migration{From: 1, Name: "dup", Apply: func(*world.Document) error { return nil }}); err == nil {
		t.Fatal("two migrations from one version accepted")
	}
	doc := &world.Document{SchemaVersion: 1, Entities: []world.DocEntity{{
		ID:         id(1).String(),
		Components: map[string]jsontext.Value{"old.body": jsontext.Value(`{"pos":[1,2,3]}`)},
	}}}
	if err := migs.Migrate(doc, 2); err != nil {
		t.Fatal(err)
	}
	if doc.SchemaVersion != 2 || string(doc.Entities[0].Components["worldtest.body"]) != `{"position":[1,2,3]}` {
		t.Fatalf("migrated to %+v", doc)
	}
	if err := migs.Migrate(doc, 3); err == nil {
		t.Fatal("a missing step did not fail")
	}
}

// TestPrefabNesting: three levels (room contains table contains cup), two
// instances of one prefab, a variant (base, variant, instance order), and
// IDs that are unique, derived from the instance path, and stable.
func TestPrefabNesting(t *testing.T) {
	types := worldtest.NewTypes()
	cupGUID, tableGUID, bigTableGUID := id(100), id(101), id(102)
	body := func(e uuid.UUID, count int64, parent uuid.UUID) world.SceneEntity {
		se := world.SceneEntity{ID: e, Components: []world.SceneComponent{
			{Name: "worldtest.body", Fields: []world.SceneField{{ID: 6, Value: core.IntValue(count)}, {ID: 5, Value: core.UUIDValue(parent)}}},
		}}
		if parent != (uuid.UUID{}) {
			se.Components = append(se.Components, world.SceneComponent{Name: "world.parent", Fields: []world.SceneField{{ID: 1, Value: core.UUIDValue(parent)}}})
		}
		return se
	}
	cup := &world.Scene{Entities: []world.SceneEntity{body(id(1), 1, uuid.UUID{})}}
	table := &world.Scene{
		Entities: []world.SceneEntity{body(id(2), 2, uuid.UUID{})},
		Instances: []world.Instance{
			{ID: id(3), Prefab: cupGUID, Parent: id(2)},
			{ID: id(4), Prefab: cupGUID, Parent: id(2), Overrides: []world.Override{
				{Entity: id(1), Component: "worldtest.body", Field: "count", Value: core.IntValue(10)},
			}},
		},
	}
	// The variant: a table whose second cup counts 20.
	bigTable := &world.Scene{Instances: []world.Instance{{ID: id(5), Prefab: tableGUID, Overrides: []world.Override{
		{Entity: world.SubID(id(4), id(1)), Component: "worldtest.body", Field: "count", Value: core.IntValue(20)},
	}}}}
	lib := func(g uuid.UUID) (*world.Scene, bool) {
		switch g {
		case cupGUID:
			return cup, true
		case tableGUID:
			return table, true
		case bigTableGUID:
			return bigTable, true
		}
		return nil, false
	}
	room := &world.Scene{Instances: []world.Instance{
		{ID: id(6), Prefab: bigTableGUID, Overrides: []world.Override{
			// The instance overrides what the variant overrode: last wins.
			{Entity: world.SubID(id(5), world.SubID(id(4), id(1))), Component: "worldtest.body", Field: "count", Value: core.IntValue(30)},
		}},
		{ID: id(7), Prefab: tableGUID},
	}}
	flat, diags, err := world.Expand(room, lib, types)
	if err != nil {
		t.Fatal(err)
	}
	if len(diags) != 0 {
		t.Fatalf("diagnostics: %+v", diags)
	}
	// Two tables of three entities each.
	if len(flat.Entities) != 6 {
		t.Fatalf("%d entities, want 6", len(flat.Entities))
	}
	counts := map[uuid.UUID]int64{}
	parents := map[uuid.UUID]uuid.UUID{}
	for _, e := range flat.Entities {
		for _, c := range e.Components {
			for _, f := range c.Fields {
				if c.Name == "worldtest.body" && f.ID == 6 {
					counts[e.ID] = f.Value.Int()
				}
				if c.Name == "world.parent" {
					parents[e.ID] = f.Value.UUID()
				}
			}
		}
	}
	// The cup of the room's big table's second cup: room/bigTable(6) ->
	// variant's table(5) -> cup instance(4) -> cup entity(1).
	deep := world.SubID(id(6), world.SubID(id(5), world.SubID(id(4), id(1))))
	if counts[deep] != 30 {
		t.Fatalf("deep cup count %d, want 30 (instance over variant over base)", counts[deep])
	}
	tableRoot := world.SubID(id(6), world.SubID(id(5), id(2)))
	if parents[deep] != tableRoot {
		t.Fatal("the deep cup's parent was not remapped to its table")
	}
	plain := world.SubID(id(7), world.SubID(id(4), id(1)))
	if counts[plain] != 10 {
		t.Fatalf("plain table's second cup count %d, want 10", counts[plain])
	}
	// Re-expansion gives the same scene, byte for byte.
	again, _, err := world.Expand(room, lib, types)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := world.MarshalScene(flat, types)
	b, _ := world.MarshalScene(again, types)
	if !bytes.Equal(a, b) {
		t.Fatal("expansion is not deterministic")
	}
	// Cycles are refused.
	cyc := &world.Scene{Instances: []world.Instance{{ID: id(8), Prefab: id(200)}}}
	self := func(uuid.UUID) (*world.Scene, bool) { return cyc, true }
	if _, _, err := world.Expand(cyc, self, types); err == nil {
		t.Fatal("a prefab containing itself expanded")
	}
}

// TestPrefabOrphans: overrides on entities or fields the base no longer
// has are kept and reported, not applied; children an instance added
// under an entity the base removed are re-homed to the instance root.
func TestPrefabOrphans(t *testing.T) {
	types := worldtest.NewTypes()
	guid := id(100)
	base := &world.Scene{Entities: []world.SceneEntity{
		{ID: id(1), Components: []world.SceneComponent{{Name: "worldtest.body", Fields: []world.SceneField{}}}},
		{ID: id(2), Components: []world.SceneComponent{{Name: "world.parent", Fields: []world.SceneField{{ID: 1, Value: core.UUIDValue(id(1))}}}}},
	}}
	sc := &world.Scene{Instances: []world.Instance{{
		ID: id(10), Prefab: guid,
		Overrides: []world.Override{
			{Entity: id(99), Component: "worldtest.body", Field: "count", Value: core.IntValue(1)}, // entity gone
			{Entity: id(1), Component: "gone.plugin", Field: "x", Raw: jsontext.Value(`1`)},        // type gone
			{Entity: id(1), Component: "worldtest.body", Field: "count", Value: core.IntValue(4)},  // applies
		},
		Removed: []uuid.UUID{id(2), id(98)},
		Added: []world.SceneEntity{{ID: id(20), Components: []world.SceneComponent{
			{Name: "world.parent", Fields: []world.SceneField{{ID: 1, Value: core.UUIDValue(id(2))}}}, // parent removed
		}}},
	}}}
	flat, diags, err := world.Expand(sc, func(uuid.UUID) (*world.Scene, bool) { return base, true }, types)
	if err != nil {
		t.Fatal(err)
	}
	kinds := []string{}
	for _, d := range diags {
		kinds = append(kinds, d.Kind)
	}
	slices.Sort(kinds)
	if !slices.Equal(kinds, []string{"orphan_override", "orphan_override", "orphan_removal", "rehomed"}) {
		t.Fatalf("diagnostics %v", kinds)
	}
	var added *world.SceneEntity
	for i := range flat.Entities {
		if flat.Entities[i].ID == id(20) {
			added = &flat.Entities[i]
		}
	}
	if added == nil || added.Components[0].Fields[0].Value.UUID() != world.SubID(id(10), id(1)) {
		t.Fatal("the added child was not re-homed to the instance root")
	}
	// The instance itself still holds its orphans, so writing it back
	// loses nothing.
	out := mustMarshal(t, sc)
	back := mustParse(t, out, nil)
	if len(back.Instances[0].Overrides) != 3 || !bytes.Equal(mustMarshal(t, back), out) {
		t.Fatalf("orphans lost on write:\n%s", out)
	}
}

// FuzzParseScene: no input makes the parser panic, and whatever it accepts
// writes back canonically.
func FuzzParseScene(f *testing.F) {
	if data, err := os.ReadFile("testdata/scenes/current.golden"); err == nil {
		f.Add(data)
	}
	f.Add([]byte(`{"schema_version":1,"entities":[]}`))
	types := worldtest.NewTypes()
	f.Fuzz(func(t *testing.T, data []byte) {
		sc, err := world.ParseScene(data, types, nil)
		if err != nil {
			return
		}
		a, err := world.MarshalScene(sc, types)
		if err != nil {
			return
		}
		sc2, err := world.ParseScene(a, types, nil)
		if err != nil {
			t.Fatalf("canonical output does not parse: %v\n%s", err, a)
		}
		b, _ := world.MarshalScene(sc2, types)
		if !bytes.Equal(a, b) {
			t.Fatalf("canonical output not stable:\n%s\n%s", a, b)
		}
	})
}

func TestOpaqueComponentKeepsExactIntegers(t *testing.T) {
	data := []byte(`{"schema_version":1,"entities":[{"id":"605d5733-5305-8f06-ac0d-941349190ef3","components":{"procedural.graph":{"seed":18446744073709551615}}}]}`)
	out := mustMarshal(t, mustParse(t, data, nil))
	if !bytes.Contains(out, []byte("18446744073709551615")) {
		t.Fatalf("lost seed precision: %s", out)
	}
}
