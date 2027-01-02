package store_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	cw "github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestGlobalRowsMatchViews(t *testing.T) {
	s := store.NewStore(worldtest.NewTypes())
	for i := range 10 {
		e, err := s.Spawn(worldtest.ID(i + 1))
		if err != nil {
			t.Fatal(err)
		}
		if i == 9 {
			continue
		}
		if _, err := s.Add(e, cw.TransformComponentID); err != nil {
			t.Fatal(err)
		}
		if i%2 == 1 {
			if _, err := s.Add(e, cw.ParentComponentID); err != nil {
				t.Fatal(err)
			}
		}
	}
	var want, got []cw.Entity
	s.Each([]core.ComponentID{cw.TransformComponentID, cw.GlobalTransformComponentID}, func(e cw.Entity) bool { want = append(want, e); return true })
	visit := func(e cw.Entity, id uuid.UUID, pose *cw.GlobalTransform, c, p any) bool {
		if id != s.ID(e) || pose != s.Get(e, cw.GlobalTransformComponentID) || c != s.Get(e, cw.TransformComponentID) || p != s.Get(e, cw.ParentComponentID) {
			t.Fatal("incorrect row", e)
		}
		got = append(got, e)
		return true
	}
	s.EachGlobal(cw.TransformComponentID, cw.ParentComponentID, visit)
	if len(got) != 9 || !slices.Equal(want, got) {
		t.Fatal(got, want)
	}
	for _, fail := range []bool{false, true} {
		calls := 0
		func() {
			defer func() {
				if (recover() != nil) != fail {
					t.Fatal("callback panic lost")
				}
			}()
			s.EachGlobal(cw.TransformComponentID, cw.ParentComponentID, func(cw.Entity, uuid.UUID, *cw.GlobalTransform, any, any) bool {
				calls++
				if fail {
					panic("stop")
				}
				return false
			})
		}()
		if calls != 1 {
			t.Fatal(calls)
		}
		if err := s.Destroy(want[0]); err != nil {
			t.Fatal(err)
		}
		want = want[1:]
	}
}

func TestColliderRowsMatchViews(t *testing.T) {
	s := newGameWorld(t, 64).s
	const col, body = physics.ColliderComponentID, physics.RigidBodyComponentID
	var want, got []cw.Entity
	s.Each([]core.ComponentID{col, cw.GlobalTransformComponentID}, func(e cw.Entity) bool {
		want = append(want, e)
		return true
	})
	present := 0
	s.EachGlobal(col, body, func(e cw.Entity, id uuid.UUID, g *cw.GlobalTransform, c, b any) bool {
		if s.ID(e) != id || s.Get(e, cw.GlobalTransformComponentID) != g || s.Get(e, col) != c || s.Get(e, body) != b {
			t.Fatalf("wrong components for %v", e)
		}
		if b != nil {
			present++
		}
		got = append(got, e)
		return true
	})
	if len(got) != 32 || present != 8 || !slices.Equal(want, got) {
		t.Fatal("wrong archetypes or order", got, want, present)
	}
	for _, fail := range []bool{true, false} {
		calls := 0
		func() {
			defer func() {
				if (recover() != nil) != fail {
					t.Fatal("unexpected callback recovery")
				}
			}()
			s.EachGlobal(col, 0, func(_ cw.Entity, _ uuid.UUID, _ *cw.GlobalTransform, _, extra any) bool {
				calls++
				if extra != nil {
					t.Error("unexpected optional component")
				}
				if fail {
					panic("stop")
				}
				return false
			})
		}()
		if calls != 1 {
			t.Fatal("visited after stop")
		}
		if err := s.Destroy(want[0]); err != nil {
			t.Fatal(err)
		}
		want = want[1:]
	}
}
