//go:build agentapi

package agentapi_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

type prefabArrays struct {
	core.BasePlugin
	types *world.Types
}

func (prefabArrays) ID() string { return "test.prefab_arrays" }
func (p prefabArrays) Build(app *core.App) error {
	app.SetResource[*world.Types](p.types)
	return app.Schemas().Register(worldtest.Arrays{}.Schema())
}

func TestArrayInstance(t *testing.T) {
	dir := t.TempDir()
	types := world.NewTypes()
	for _, ct := range []world.ComponentType{world.Define(worldtest.NewArrays()), world.Define(world.Parent{})} {
		if err := types.Add(ct); err != nil {
			t.Fatal(err)
		}
	}
	a, err := core.NewArray(core.KindUUID, []core.Value{core.UUIDValue(id(10)), core.UUIDValue(id(11))})
	if err != nil {
		t.Fatal(err)
	}
	component := world.SceneComponent{Name: "worldtest.arrays", Fields: []world.SceneField{{ID: 3, Value: core.ArrayValue(a)}}}
	source := world.Scene{Entities: []world.SceneEntity{
		{ID: id(10), Components: []world.SceneComponent{component}},
		{ID: id(11), Components: []world.SceneComponent{component, {Name: "world.parent", Fields: []world.SceneField{{ID: 1, Value: core.UUIDValue(id(10))}}}}},
	}}
	source.Sort()
	b, err := world.MarshalScene(&source, types)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "route.prefab")
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path+".meta", raw(map[string]any{"schema_version": 1, "guid": id(12)}), 0600); err != nil {
		t.Fatal(err)
	}
	tokens := testTokens()
	tokens[0].Scopes = append(tokens[0].Scopes, agent.ScopeFiles)
	h := newHarness(t, agentapi.Config{AssetRoot: dir, Tokens: tokens}, prefabArrays{types: types})
	c := h.session("a", tokenA)
	const w = "edit:prefab"
	c.ok(agent.MethodWorldCreate, agent.CreateWorldParams{World: w}, nil)
	prm := agent.BatchParams{World: w, DryRun: true, Commands: []agent.BatchCommand{{
		Op: agent.OpInstance, Entity: id(20), Prefab: id(12), Overrides: []agent.FieldOverride{
			{Entity: id(10), Component: "worldtest.arrays", Field: "targets", Value: raw([]uuid.UUID{id(11), id(10), id(42)})},
			{Entity: id(11), Component: "worldtest.arrays", Field: "labels", Value: raw([]string{"instance label"})},
		},
	}}}
	na, nt := core.ArrayTableLen(), core.TextTableLen()
	var preview agent.BatchResult
	c.ok(agent.MethodCmdBatch, prm, &preview)
	if core.ArrayTableLen() != na || core.TextTableLen() != nt {
		t.Fatalf("preview retained arrays (%d -> %d) or labels (%d -> %d)", na, core.ArrayTableLen(), nt, core.TextTableLen())
	}
	child := world.SubID(id(20), id(11))
	want := map[uuid.UUID]json.RawMessage{id(20): raw([]uuid.UUID{child, id(20), id(42)}), child: raw([]uuid.UUID{id(20), child})}
	n := 0
	for _, ch := range preview.Diff {
		if ch.Field == "targets" {
			n++
			if string(ch.After) != string(want[ch.Entity]) {
				t.Errorf("preview: %s", ch.After)
			}
		}
	}
	if n != 2 {
		t.Fatal(preview)
	}
	prm.DryRun = false
	c.ok(agent.MethodCmdBatch, prm, nil)
	// Capture boxes name the instance's public root for every member.
	for _, e := range []uuid.UUID{id(20), child} {
		if root, ok := h.p.PrefabRootForTest(nil, e); !ok || root != id(20) {
			t.Errorf("prefab root of %s: %s %v", e, root, ok)
		}
	}
	if _, ok := h.p.PrefabRootForTest(nil, id(99)); ok {
		t.Error("an entity outside any instance has a prefab root")
	}
	var tree agent.TreeResult
	c.ok(agent.MethodWorldTree, agent.TreeParams{World: w, Components: []string{"worldtest.arrays"}}, &tree)
	if len(tree.Entities) != 2 {
		t.Fatal(tree)
	}
	for _, e := range tree.Entities {
		fields := e.Values["worldtest.arrays"]
		if string(fields["targets"]) != string(want[e.ID]) || (e.ID == child && string(fields["labels"]) != "[\"instance label\"]") {
			t.Fatal(fields)
		}
	}

	c.ok(agent.MethodAssetsDuplicate, agent.DuplicateParams{Asset: id(12), To: "copy.prefab"}, nil)
	copyBytes, err := os.ReadFile(filepath.Join(dir, "copy.prefab"))
	if err != nil {
		t.Fatal(err)
	}
	dup, err := world.ParseScene(copyBytes, types, world.SceneMigrations())
	if err != nil {
		t.Fatal(err)
	}
	ids := map[uuid.UUID]bool{}
	for _, e := range dup.Entities {
		ids[e.ID] = true
	}
	if len(ids) != 2 || ids[id(10)] || ids[id(11)] {
		t.Fatal(ids)
	}
	count := 0
	for _, e := range dup.Entities {
		for _, comp := range e.Components {
			if comp.Name != "worldtest.arrays" {
				continue
			}
			for _, f := range comp.Fields {
				for _, target := range world.AppendUUIDs(nil, f.Value) {
					count++
					if !ids[target] {
						t.Fatal(target)
					}
				}
			}
		}
	}
	if count != 4 {
		t.Fatal(count)
	}
}
