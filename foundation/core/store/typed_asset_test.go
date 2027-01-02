package store_test

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// Two named bits in an eight-bit field let the test distinguish schema
// validation from integer overflow in the generated decoder.
type flagMarker struct{ worldtest.Marker }

func (flagMarker) DescribeField(f *core.FieldSchema) { f.Flags = "first|second" }

func typedAssetTypes(t *testing.T) *cw.Types {
	t.Helper()
	types := cw.NewTypes()
	for _, ct := range append(cw.EngineTypes(), cw.Define(gfx.DefaultMeshInstance()), cw.Define(gfx.DefaultSceneLight()), cw.Define(flagMarker{})) {
		if err := types.Add(ct); err != nil {
			t.Fatal(err)
		}
	}
	return types
}

func typedAssetJSON(mesh, material uuid.UUID, light, flags int) string {
	return fmt.Sprintf(`{"schema_version":1,"entities":[
	{"id":"00000000-0000-4000-8000-000000000001","components":{
	"gfx.mesh_instance":{"mesh":%q,"material":%q},
	"gfx.light":{"type":%d},"worldtest.marker":{"kind":%d},
	"world.parent":{"entity":"00000000-0000-4000-8000-000000000002"}}},
	{"id":"00000000-0000-4000-8000-000000000002","components":{}}]}`, mesh, material, light, flags)
}

func TestTypedSceneAsset(t *testing.T) {
	types := typedAssetTypes(t)
	mesh := assets.DeriveGUID(guid(21), assets.KindMesh, "mesh/0").UUID()
	mat := guid(22).UUID()
	src := typedAssetJSON(mesh, mat, 1, 3)
	types.SetAssetKinds(map[uuid.UUID]string{mesh: "asset:mesh", mat: "asset:material"})
	in := newInput(t, src, nil)
	if err := store.NewSceneImporter(types).Import(t.Context(), in); err != nil {
		t.Fatal(err)
	}
	baked := in.scene()
	data, err := store.SceneData(baked)
	if err != nil {
		t.Fatal(err)
	}
	direct := loadJSON(t, types, src, nil)
	for _, catalog := range []map[uuid.UUID]string{{mesh: "asset:mesh", mat: "asset:material"}, nil} {
		types.SetAssetKinds(catalog)
		dst := store.NewStore(types)
		if err := store.LoadScene(dst, baked); err != nil {
			t.Fatal(err)
		}
		mi := dst.Get(dst.At(0), gfx.MeshInstanceComponentID).(*gfx.MeshInstance)
		if mi.Mesh != mesh || mi.Material != mat || hashOf(dst) != hashOf(direct) || !bytes.Equal(data, cw.AppendWorld(nil, dst, core.BakedPersist)) {
			t.Fatal("round trip changed scene")
		}
	}
	// A catalog can change after a successful bake. Reject the cached
	// bytes and the source consistently under the new catalog.
	for _, tc := range []struct {
		name string
		id   uuid.UUID
		kind string
	}{
		{"mesh", mesh, "asset:material"}, {"material", mat, "asset:mesh"},
		{"parent", direct.ID(direct.At(1)), "asset:mesh"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			types.SetAssetKinds(map[uuid.UUID]string{tc.id: tc.kind})
			bad := newInput(t, src, nil)
			if err := store.NewSceneImporter(types).Import(t.Context(), bad); !errors.Is(err, cw.ErrScene) || len(bad.emitted) != 0 {
				t.Fatalf("baked wrong target: %v", err)
			}
			dst := store.NewStore(types)
			if err := store.LoadScene(dst, baked); !errors.Is(err, cw.ErrSnapshot) || dst.Len() != 0 || !strings.Contains(err.Error(), tc.kind) {
				t.Fatalf("invalid scene accepted or partially loaded: %v (%d entities)", err, dst.Len())
			}
		})
	}
}

func TestTypedSceneBakeFields(t *testing.T) {
	types := typedAssetTypes(t)
	imp := store.NewSceneImporter(types)
	for _, tc := range []struct {
		light, flags int
		problem      string
	}{{200, 3, "enum"}, {1, 4, "flag"}} {
		in := newInput(t, typedAssetJSON(guid(31).UUID(), guid(32).UUID(), tc.light, tc.flags), nil)
		if err := imp.Import(t.Context(), in); !errors.Is(err, cw.ErrScene) || len(in.emitted) != 0 || !strings.Contains(err.Error(), tc.problem) {
			t.Fatalf("baked invalid %s: %v", tc.problem, err)
		}
	}
}

func TestTypedBinaryFields(t *testing.T) {
	types := typedAssetTypes(t)
	mesh, mat := guid(31).UUID(), guid(32).UUID()
	src := typedAssetJSON(mesh, mat, 1, 3)
	for _, tc := range []struct {
		name, problem string
		change        func(cw.Store)
	}{
		{"forward", "entity", func(s cw.Store) { s.Get(s.At(0), gfx.MeshInstanceComponentID).(*gfx.MeshInstance).Mesh = s.ID(s.At(1)) }},
		{"backward", "entity", func(s cw.Store) {
			p, err := s.Add(s.At(1), gfx.MeshInstanceComponentID)
			if err != nil {
				t.Fatal(err)
			}
			p.(*gfx.MeshInstance).Mesh = s.ID(s.At(0))
		}},
		{"nonfinite", "NaN", func(s cw.Store) {
			s.Get(s.At(0), gfx.SceneLightComponentID).(*gfx.SceneLight).Range = float32(math.NaN())
		}},
		{"enum", "enum", func(s cw.Store) { s.Get(s.At(0), gfx.SceneLightComponentID).(*gfx.SceneLight).Type = 200 }},
		{"flags", "flag", func(s cw.Store) { s.Get(s.At(0), worldtest.MarkerComponentID).(*flagMarker).Kind = 4 }},
	} {
		s := loadJSON(t, types, src, nil)
		tc.change(s)
		t.Run(tc.name, func(t *testing.T) {
			for _, mask := range []core.ClassMask{core.BakedPersist, core.SavePersist, core.SnapshotPersist, core.ScenePersist} {
				data := cw.AppendWorld(nil, s, mask)
				dst := store.NewStore(types)
				err := cw.LoadWorld(dst, data, mask)
				if !errors.Is(err, cw.ErrSnapshot) || dst.Len() != 0 || !strings.Contains(err.Error(), tc.problem) {
					t.Fatalf("mask %d: %v (%d entities)", mask, err, dst.Len())
				}
			}
		})
	}
}
