package core_test

import (
	"errors"
	"math"
	"reflect"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

func TestSchemaOwnership(t *testing.T) {
	const first = 20
	engine := core.ComponentSchema{ID: first - 1, Name: "engine.base", Version: 1}
	game := core.ComponentSchema{ID: first, Name: "game.base", Version: 1}
	last := core.ComponentSchema{ID: math.MaxUint32, Name: "game.last", Version: 1}
	var r core.SchemaRegistry
	reject := func(f func() error) {
		t.Helper()
		before, hash := r.Components(), r.Hash()
		if err := f(); !errors.Is(err, core.ErrSchema) {
			t.Fatalf("want schema refusal, got %v", err)
		}
		if r.Hash() != hash || !reflect.DeepEqual(r.Components(), before) {
			t.Fatal("refused batch changed the registry")
		}
	}
	reject(func() error { return r.RegisterGame(0, game) })
	reject(func() error { return r.RegisterGame(first, game, engine) })
	// A failed game registration must not reserve the boundary or names.
	if err := r.RegisterBatch(engine, game); err != nil {
		t.Fatal(err)
	}
	reject(func() error { return r.RegisterGame(first, last) })
	r = core.SchemaRegistry{}
	if err := r.RegisterGame(first, game); err != nil {
		t.Fatal(err)
	}
	reject(func() error { return r.RegisterGame(first+1, last) })
	reject(func() error { return r.Register(last) })
	reject(func() error { return r.RegisterBatch(engine, last) })
	sameID, sameName := game, game
	sameID.Name = "game.other"
	sameName.ID++
	for _, bad := range []core.ComponentSchema{sameID, sameName, {ID: first + 2, Name: "game.invalid"}} {
		reject(func() error { return r.RegisterGame(first, last, bad) })
	}
	if err := r.RegisterGame(first, last); err != nil {
		t.Fatal(err)
	}
	if err := r.Register(engine); err != nil {
		t.Fatal(err)
	}
	var reversed core.SchemaRegistry
	if err := reversed.Register(engine); err != nil {
		t.Fatal(err)
	}
	if err := reversed.RegisterGame(first, last, game); err != nil {
		t.Fatal(err)
	}
	if r.Hash() != reversed.Hash() || !reflect.DeepEqual(r.Components(), reversed.Components()) {
		t.Fatal("plugin registration order changed the merged schema")
	}
}
