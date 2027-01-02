package main

import (
	"bytes"
	"math"
	"os"
	"path/filepath"
	"slices"
	"testing"

	packs "github.com/trogonengine/trogon/content/assets"
	"github.com/trogonengine/trogon/content/mods/gameplay/rigs"
	"github.com/trogonengine/trogon/content/mods/manager"
	"github.com/trogonengine/trogon/content/mods/records"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func TestRiverkin(t *testing.T) {
	pack, err := bake()
	if err != nil {
		t.Fatal(err)
	}
	if again, err := bake(); err != nil || !bytes.Equal(pack, again) {
		t.Fatal("nondeterministic Riverkin pack", err)
	}
	dir := t.TempDir()
	mod := filepath.Join(dir, "riverkin")
	if err := os.Mkdir(mod, 0755); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{"mod.json", "records.json"} {
		b, err := os.ReadFile(filepath.Join("..", "..", "examples", "riverkin", file))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(mod, file), b, 0644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(mod, "assets.pak"), pack, 0644); err != nil {
		t.Fatal(err)
	}
	schema := rigs.Schema()
	schema["player"] = records.Kind{"speed": {Type: records.Number, Max: 10}, "appearance": {Type: records.Ref, Target: "appearance", Optional: true}}
	for _, k := range []string{"motion", "walk_motion", "cast_motion"} {
		schema["player"][k] = records.Field{Type: records.Ref, Target: "motion", Optional: true}
	}
	o := manager.Options{Dir: dir, OpenPack: packs.OpenModPack, ValidateContent: rigs.Validate,
		Content: &records.Definition{Schema: schema, Base: []records.Record{
			{Kind: "player", ID: "@game:player", Fields: map[string]any{"speed": 4}},
		}}}
	m, err := manager.Open(o)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.Verify(); err != nil {
		t.Fatal(err)
	}
	lib, err := rigs.New(m)
	if err != nil {
		t.Fatal(err)
	}
	skin, err := lib.LoadSkin("riverkin:mage", m.Read)
	if err != nil || skin == nil {
		t.Fatal("missing skin", err)
	}
	raw, found, err := m.Read(guid(1))
	if err != nil || !found {
		t.Fatal(err)
	}
	_, mesh, err := assets.DecodeMesh(raw, assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	if len(mesh.Submeshes) != len(palette) || math.Abs(float64(mesh.Bounds.Min[1])+1) > 1e-5 || mesh.Bounds.Max[1] < 2.2 || mesh.Bounds.Max[1] > 2.6 {
		t.Fatal("unexpected material groups or character bounds", mesh.Bounds)
	}
	for i, dye := range palette {
		if color, ok := skin.BaseColor(uint32(i)); !ok || color != dye.color.Vec4(1) {
			t.Fatalf("submesh %d lost its %s material", i, dye.name)
		}
	}
	mixed := 0
	var used [len(joints)]bool
	for _, v := range skin.MeshData().Skin {
		if v.Weights[1] > 0 {
			mixed++
		}
		for i, w := range v.Weights {
			if w > 0 {
				used[v.Joints[i]] = true
			}
		}
	}
	if slices.Contains(used[:], false) || mixed < 100 {
		t.Fatal("unused joints or missing blends", used, mixed)
	}
	player, _ := m.Records().Get("@game:player")
	for _, key := range []string{"motion", "walk_motion", "cast_motion"} {
		name, ok := player.Fields[key].(string)
		duration, exists := lib.Duration(name)
		if !ok || !exists || duration <= 0 {
			t.Fatal("missing motion", key)
		}
		pose := func(at float64) []rigs.Matrix {
			p, err := lib.Sample("riverkin:mage", name, at)
			if err != nil {
				t.Fatal(err)
			}
			return p.Skin
		}
		if slices.Equal(pose(0), pose(duration/2)) {
			t.Fatal("stationary motion", name)
		}
		if key == "cast_motion" {
			if !slices.Equal(pose(duration), pose(duration*1.5)) {
				t.Fatal("cast should stop")
			}
		} else if !slices.Equal(pose(duration), pose(0)) {
			t.Fatal("motion does not loop", name)
		}
	}
	t.Logf("Riverkin: %d bytes, %d triangles, %d blended vertices", len(pack), mesh.IndexCount()/3, mixed)
}
