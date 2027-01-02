package store_test

import (
	"bytes"
	"errors"
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/foundation/core/tools/schemagen/schemalock"
)

func TestComponentRegistrationAtomic(t *testing.T) {
	app := core.NewApp()
	types := cw.NewTypes()
	app.SetResource(types)
	if err := cw.Register(app, cw.EngineTypes()...); err != nil {
		t.Fatal(err)
	}
	body, marker := worldtest.BodyType(), worldtest.MarkerType()
	before, hash := types.Len(), app.Schemas().Hash()
	first := types.At(0)
	for _, attempt := range []func() error{
		func() error { return cw.Register(app, body, *first) },
		func() error { return cw.RegisterGame(app, body.ID(), body, marker, body) },
		func() error { return cw.RegisterGame(app, marker.ID(), marker, body) },
	} {
		if err := attempt(); err == nil {
			t.Fatal("accepted conflicting batch")
		}
		if types.Len() != before || types.At(0) != first || app.Schemas().Hash() != hash {
			t.Fatal("partial registration")
		}
	}
	if err := cw.RegisterGame(app, body.ID(), body, marker); err != nil {
		t.Fatal("retry after refusal", err)
	}
	if err := cw.Register(app, body); !errors.Is(err, cw.ErrComponent) || !errors.Is(err, core.ErrSchema) {
		t.Fatal("engine reused a game type", err)
	}
}

// Use two independently generated sets with separate checked-in locks.
// The suite's first ID is a test boundary, not a project-wide allocation.
type ownedGame struct{ core.BasePlugin }

func (ownedGame) ID() string                  { return "owned.game" }
func (ownedGame) Requires() []core.Capability { return []core.Capability{cw.Capability} }
func (ownedGame) Build(a *core.App) error {
	return cw.RegisterGame(a, worldtest.BodyComponentID, worldtest.MarkerType(), worldtest.BodyType())
}

func TestComponentOwnershipLocks(t *testing.T) {
	app := core.NewApp(store.NewPlugin(), ownedGame{})
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := app.Shutdown(); err != nil {
			t.Error(err)
		}
	}()
	var generated core.SchemaRegistry
	if err := cw.RegisterSchemas(&generated); err != nil {
		t.Fatal(err)
	}
	if err := worldtest.RegisterSchemas(&generated); err != nil {
		t.Fatal(err)
	}
	if generated.Hash() != app.Schemas().Hash() {
		t.Fatal("ownership changed the replay schema hash")
	}
	all := app.Schemas().Components()
	n := len(cw.EngineTypes())
	if len(all) != n+2 {
		t.Fatalf("got %d components", len(all))
	}
	for path, schemas := range map[string][]core.ComponentSchema{
		"../schema.lock": all[:n],
		"../contracts/world/worldtest/schema.lock": all[n:],
	} {
		lock, err := schemalock.Load(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := lock.Check(schemas); err != nil {
			t.Fatal(err)
		}
	}
	w, s := createWorld(t, app, "edit:game", core.WorldEdit)
	id := worldtest.ID(1)
	e, err := s.Spawn(id)
	if err != nil {
		t.Fatal(err)
	}
	for _, component := range []core.ComponentID{cw.TransformComponentID, worldtest.BodyComponentID} {
		if _, err := s.Add(e, component); err != nil {
			t.Fatal(err)
		}
	}
	batch := core.Batch{Author: agent, Commands: []core.Command{
		core.SetField(id, cw.TransformComponentID, 1, core.Vec3Value([3]float32{1, 2, 3})),
		core.SetField(id, worldtest.BodyComponentID, 7, core.Float64Value(3.5)),
	}}
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		batch.Commands[1].Value = core.Float64Value(v)
		if bid, err := w.Commands().Apply(&batch); core.CodeOf(err) != core.CodeInvalid || bid != 0 || s.Revision(e) != 0 {
			t.Fatal("non-finite game field reached apply", bid, err)
		}
	}
	batch.Commands[1].Value = core.Float64Value(3.5)
	if _, err := w.Commands().Apply(&batch); err != nil {
		t.Fatal(err)
	}
	data, err := cw.MarshalScene(cw.Capture(s, core.ScenePersist), s.Types())
	if err != nil {
		t.Fatal(err)
	}
	scene, err := cw.ParseScene(data, s.Types(), nil)
	if err != nil {
		t.Fatal(err)
	}
	_, restored := createWorld(t, app, "edit:restored", core.WorldEdit)
	if skipped, err := cw.Instantiate(restored, scene, core.ScenePersist); skipped != 0 || err != nil {
		t.Fatal(skipped, err)
	}
	again, err := cw.MarshalScene(cw.Capture(restored, core.ScenePersist), restored.Types())
	if err != nil || !bytes.Equal(data, again) || !bytes.Contains(data, []byte(`"mass": 3.5`)) {
		t.Fatal("two-namespace scene did not round-trip", err)
	}
}
