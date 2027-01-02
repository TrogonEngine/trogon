package entity_test

import (
	"testing"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/gameplay"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestAutomaticPlayback(t *testing.T) {
	types := worldtest.NewTypes()
	if err := types.Add(world.Define[gameplay.Animation](gameplay.Animation{})); err != nil {
		t.Fatal(err)
	}
	st := store.NewStore(types)
	var objects [2]world.Entity
	for i := range objects {
		h, err := st.Spawn(worldtest.ID(i))
		if err != nil {
			t.Fatal(err)
		}
		objects[i] = h
		v, err := st.Add(h, gameplay.AnimationComponentID)
		if err != nil {
			t.Fatal(err)
		}
		*v.(*gameplay.Animation) = gameplay.Animation{Clip: core.MustText("size"), Loop: i == 1}
	}
	calls := 0
	load := func(name string) (entity.Clip, error) {
		if name != "size" {
			t.Fatal(name)
		}
		calls++
		return entity.Clip{FPS: 120, Frames: 4, Tracks: []entity.Track{{Component: "worldtest.body", Field: "mass", Keys: []entity.Key{{Value: []byte("2")}, {Frame: 3, Value: []byte("8")}}}}}, nil
	}
	if _, err := entity.Prepare(st, load); err == nil {
		t.Fatal("accepted missing body")
	}
	for _, h := range objects {
		if _, err := st.Add(h, worldtest.BodyComponentID); err != nil {
			t.Fatal(err)
		}
	}
	calls = 0
	lib, err := entity.Prepare(st, load)
	if err != nil || calls != 1 {
		t.Fatal(calls, err)
	}
	p := lib.NewPlayer()
	for tick, want := range [][2]float64{{2, 2}, {6, 6}, {8, 2}, {19, 6}} {
		if tick == 3 {
			st.Get(objects[0], worldtest.BodyComponentID).(*worldtest.Body).Mass = 19
		}
		if err = p.Step(st, 60); err != nil {
			t.Fatal(err)
		}
		for i, h := range objects {
			if got := st.Get(h, worldtest.BodyComponentID).(*worldtest.Body).Mass; float64(got) != want[i] {
				t.Fatalf("tick %d object %d: %v", tick, i, got)
			}
		}
	}
	st.Get(objects[1], gameplay.AnimationComponentID).(*gameplay.Animation).Elapsed = 1
	if err = p.Step(st, 60); err != nil {
		t.Fatal(err)
	}
	if got := st.Get(objects[1], worldtest.BodyComponentID).(*worldtest.Body).Mass; got != 6 {
		t.Fatal("restored playback clock", got)
	}
}
