//go:build agentapi

package agentapi_test

import (
	"testing"

	"github.com/trogonengine/trogon/authoring/agents/agentapi"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/graphics/render/scene/shapes"
	"github.com/trogonengine/trogon/graphics/render/testscene"
)

// MeshBounds answers with the baked bounds of the mesh an entity draws (the
// unit sphere spans −1 to 1, twice the default unit cube),
// and leaves an entity without a known mesh to the unit cube.
func TestMeshBounds(t *testing.T) {
	types := world.NewTypes()
	for _, ct := range append(world.EngineTypes(), world.Define[gfx.MeshInstance](gfx.DefaultMeshInstance())) {
		if err := types.Add(ct); err != nil {
			t.Fatal(err)
		}
	}
	s := store.NewStore(types)
	local, err := agentapi.MeshBounds(shapes.Assets())
	if err != nil {
		t.Fatal(err)
	}
	for i, withMesh := range []bool{true, false} {
		e, err := s.Spawn(testscene.EntityID(900 + i))
		if err != nil {
			t.Fatal(err)
		}
		raw, err := s.Add(e, gfx.MeshInstanceComponentID)
		if err != nil {
			t.Fatal(err)
		}
		if withMesh {
			raw.(*gfx.MeshInstance).Mesh = shapes.MeshGUID(shapes.Sphere).UUID()
		}
		lo, hi, ok := local(s, e)
		switch {
		case !withMesh && ok:
			t.Errorf("no mesh, box %v %v", lo, hi)
		case withMesh && (!ok || lo != [3]float32{-1, -1, -1} || hi != [3]float32{1, 1, 1}):
			t.Errorf("sphere box %v %v, ok %t", lo, hi, ok)
		}
	}
	e, err := s.Spawn(testscene.EntityID(999))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, ok := local(s, e); ok {
		t.Error("an entity without a mesh instance has a mesh box")
	}
}
