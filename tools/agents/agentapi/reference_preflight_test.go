//go:build agentapi

package agentapi

import (
	"encoding/json"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
)

// Exercise the store adapter without depending on another plugin.
type assetTarget struct {
	core.CommandTarget
	assets map[uuid.UUID]string
}

func (a *assetTarget) ReferenceKind(id uuid.UUID) string { return a.assets[id] }

type preflightStore struct {
	*storeEntities
	t *testing.T
}

func (a *preflightStore) Spawn(uuid.UUID, uuid.UUID, string, uint64) error {
	a.t.Fatal("attempted a structural edit before validating references")
	return nil
}

func TestAssetReferencePreflight(t *testing.T) {
	mesh, material, entity := uuid.UUID{1}, uuid.UUID{2}, uuid.UUID{3}
	target := &assetTarget{assets: map[uuid.UUID]string{mesh: "asset:mesh", material: "asset:material"}}
	ents := &preflightStore{storeEntities: &storeEntities{target: target}, t: t}
	var reg core.SchemaRegistry
	if err := reg.Register(core.ComponentSchema{ID: 104, Name: "test.links", Version: 1, Fields: []core.FieldSchema{
		{ID: 1, Name: "mesh", Kind: core.KindUUID, Class: core.Authored, Reference: "asset:mesh"},
		{ID: 2, Name: "target", Kind: core.KindUUID, Class: core.Authored, Reference: "entity"},
	}}); err != nil {
		t.Fatal(err)
	}
	ws := &worldState{reg: &reg, ents: ents}
	rawID := func(id uuid.UUID) json.RawMessage {
		data, err := json.Marshal(id)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	prm := agent.BatchParams{Commands: []agent.BatchCommand{
		{Op: agent.OpSpawn, Entity: entity, Parent: material, Components: map[string]map[string]json.RawMessage{"test.links": {}}},
		{Op: agent.OpSet, Entity: entity, Component: "test.links", Field: "mesh", Value: rawID(material)},
		{Op: agent.OpSet, Entity: entity, Component: "test.links", Field: "target", Value: rawID(mesh)},
		{Op: agent.OpReparent, Entity: entity, Parent: mesh},
	}}
	var p Plugin
	for _, dry := range []bool{true, false} {
		prm.DryRun = dry
		err := p.applyBatch(&core.World{}, ws, core.Author{Kind: core.AuthorAgent}, &prm, &agent.BatchResult{})
		e, ok := err.(*apiError)
		if !ok || e.code != core.CodeInvalid || len(e.details) != 4 {
			t.Fatalf("dry=%t: expected four errors, got %+v", dry, err)
		}
		for i, want := range []string{
			"parent requires entity, got asset:material",
			"requires asset:mesh, got asset:material",
			"requires entity, got asset:mesh",
			"parent requires entity, got asset:mesh",
		} {
			if !strings.Contains(e.details[i], want) {
				t.Fatal(e.details[i])
			}
		}
	}
	prm.Commands[0].Parent = uuid.UUID{}
	prm.Commands[1].Value = rawID(mesh)
	if _, err := compile(ws, core.WorldEdit, prm.Commands[:2]); err != nil {
		t.Fatal("valid mesh", err)
	}
}

func TestArrayAssetReferencePreflight(t *testing.T) {
	mesh, material, entity := uuid.UUID{1}, uuid.UUID{2}, uuid.UUID{3}
	target := &assetTarget{assets: map[uuid.UUID]string{mesh: "asset:mesh", material: "asset:material"}}
	ents := &preflightStore{storeEntities: &storeEntities{target: target}, t: t}
	var reg core.SchemaRegistry
	if err := reg.Register(core.ComponentSchema{ID: 105, Name: "test.arrays", Version: 1, Fields: []core.FieldSchema{
		{ID: 1, Name: "meshes", Kind: core.KindArray, Element: core.KindUUID, Class: core.Authored, Reference: "asset:mesh", MaxItems: 2},
		{ID: 2, Name: "targets", Kind: core.KindArray, Element: core.KindUUID, Class: core.Authored, Reference: "entity", MaxItems: 2},
	}}); err != nil {
		t.Fatal(err)
	}
	ws := &worldState{reg: &reg, ents: ents}
	ids, err := json.Marshal([]uuid.UUID{mesh, material})
	if err != nil {
		t.Fatal(err)
	}
	prm := agent.BatchParams{Commands: []agent.BatchCommand{
		{Op: agent.OpSpawn, Entity: entity, Components: map[string]map[string]json.RawMessage{"test.arrays": {"meshes": ids}}},
		{Op: agent.OpSet, Entity: entity, Component: "test.arrays", Field: "targets", Value: ids},
	}}
	var p Plugin
	for _, dry := range []bool{true, false} {
		prm.DryRun = dry
		err := p.applyBatch(&core.World{}, ws, core.Author{Kind: core.AuthorAgent}, &prm, &agent.BatchResult{})
		e, ok := err.(*apiError)
		if !ok || e.code != core.CodeInvalid || len(e.details) != 2 || !strings.Contains(e.details[0], "meshes[1] requires asset:mesh, got asset:material") || !strings.Contains(e.details[1], "targets[0] requires entity, got asset:mesh") {
			t.Fatalf("dry=%t: unexpected preflight result %+v", dry, err)
		}
	}
}
