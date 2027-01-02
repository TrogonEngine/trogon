package store_test

import (
	"bytes"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func TestEditorComponentMatchesGame(t *testing.T) {
	app := core.NewApp()
	types := world.NewTypes()
	app.SetResource(types)
	native := worldtest.Body{Health: 20, Folder: 5, Position: [3]float32{1, -2, 3}, Speed: 1.5, Target: worldtest.ID(4), Count: -1, Mass: 2, Awake: true}
	def := world.EditorComponent{Schema: native.Schema()}
	for _, f := range def.Schema.Fields {
		v, _ := native.GetField(f.ID)
		def.Defaults = append(def.Defaults, v)
	}
	first := def.Schema.ID
	if err := world.RegisterEditorComponents(app, first, []world.EditorComponent{def}); err != nil {
		t.Fatal(err)
	}
	ct, _ := types.ByID(first)
	value := ct.New()
	other := ct.New()
	ct.Copy(other, value)
	if err := ct.SetField(other, 7, core.Float64Value(3)); err != nil {
		t.Fatal(err)
	}
	if err := ct.SetField(other, 7, core.Float64Value(-2)); err == nil {
		t.Fatal("ignored the minimum")
	}
	for _, classes := range []core.ClassMask{core.ScenePersist, core.SavePersist, core.SnapshotPersist, core.BakedPersist} {
		data := ct.AppendState(value, nil, classes)
		if !bytes.Equal(data, native.AppendState(nil, classes)) {
			t.Fatalf("wrong wire data for mask %d", classes)
		}
		if err := ct.DecodeState(other, data, classes); err != nil {
			t.Fatal(err)
		}
		if v, _ := ct.GetField(other, 7); v.Float64() != 2 {
			t.Fatal("decode", v)
		}
	}
	a, b := core.NewStateHasher(0), core.NewStateHasher(0)
	native.HashState(&a)
	ct.HashState(value, &b)
	if a != b {
		t.Fatal("Studio and game disagree on state")
	}
	hash := app.Schemas().Hash()
	next := def
	next.Schema.Fields = slices.Clone(def.Schema.Fields)
	next.Schema.Fields[0].Class = core.Runtime
	marker := world.EditorComponent{Schema: worldtest.Marker{}.Schema(), Defaults: []core.Value{core.UintValue(4)}}
	if err := world.RegisterEditorComponents(app, first, []world.EditorComponent{marker, next}); err == nil {
		t.Fatal("accepted destructive change")
	}
	if app.Schemas().Hash() != hash || types.Len() != 1 {
		t.Fatal("partial change")
	}
	if err := world.RegisterEditorComponents(app, first, []world.EditorComponent{marker, def}); err != nil {
		t.Fatal(err)
	}
	if types.At(0) != ct || types.At(1).GoType() == ct.GoType() {
		t.Fatal("column identity changed")
	}
}
