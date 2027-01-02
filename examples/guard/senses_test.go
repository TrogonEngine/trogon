package main

import (
	"testing"
	"time"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
	"github.com/trogonengine/trogon/simulation/ai/sense"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

// In a real level nothing hides a thing from those in the same room: not the
// floor it lies on, and not its own collider. Walls do.
func TestThingsOnSurfaces(t *testing.T) {
	app := core.NewApp(store.NewPlugin(), physicsplugin.NewPlugin())
	if err := app.Start(); err != nil {
		t.Fatal(err)
	}
	defer app.Shutdown()
	app.Clock().SetPaused(true)
	w, err := app.CreateWorld(core.WorldConfig{Name: "play", Mode: core.WorldPlay})
	if err != nil {
		t.Fatal(err)
	}
	store, _ := world.StoreOf(w)
	space, _ := physics.SpaceOf(w)
	box := func(id uuid.UUID, at, half mgl32.Vec3) {
		e, err := store.Spawn(id)
		if err != nil {
			t.Fatal(err)
		}
		x, err := store.Add(e, world.TransformComponentID)
		if err != nil {
			t.Fatal(err)
		}
		*x.(*world.Transform) = world.Transform{Position: at, Rotation: mgl32.QuatIdent(), Scale: mgl32.Vec3{1, 1, 1}}
		c, err := store.Add(e, physics.ColliderComponentID)
		if err != nil {
			t.Fatal(err)
		}
		c.(*physics.Collider).HalfExtents = half
	}
	me, foe, bell := uuid.UUID{1}, uuid.UUID{2}, uuid.UUID{3}
	box(uuid.UUID{5}, mgl32.Vec3{0, -.5, 0}, mgl32.Vec3{50, .5, 50})
	box(uuid.UUID{4}, mgl32.Vec3{0, 1.5, 12}, mgl32.Vec3{20, 1.5, .1})
	box(bell, mgl32.Vec3{0, 1.5, -10}, mgl32.Vec3{.3, .3, .3})
	app.Clock().RequestTicks(1)
	if err := app.Frame(time.Millisecond); err != nil {
		t.Fatal(err)
	}

	eyes := sense.Eyes{Range: 60, Near: 60, Walls: 1}
	for _, tt := range []struct {
		name string
		id   uuid.UUID
		at   mgl32.Vec3
		open bool
	}{
		{"on the floor", foe, mgl32.Vec3{3, 0, 0}, true},
		{"on the floor, far off", foe, mgl32.Vec3{-17.3, 0, -14.1}, true},
		{"a little in the floor", foe, mgl32.Vec3{1.3, -.005, -2.7}, true},
		{"over the floor", foe, mgl32.Vec3{3, 1, 0}, true},
		{"on the wall", foe, mgl32.Vec3{3, 1, 11.9}, true},
		{"inside its own collider", bell, mgl32.Vec3{0, 1.5, -10}, true},
		{"inside another collider", foe, mgl32.Vec3{0, 1.5, -10}, false},
		{"behind the wall", foe, mgl32.Vec3{3, 1, 13}, false},
		{"on the floor behind the wall", foe, mgl32.Vec3{3, 0, 12.15}, false},
		{"under the floor", foe, mgl32.Vec3{3, -.5, 0}, false},
	} {
		h, err := sense.NewHearing(sense.Ears{Walls: 1})
		if err != nil {
			t.Fatal(err)
		}
		s, err := sense.NewSight(eyes)
		if err != nil {
			t.Fatal(err)
		}
		heard, seen := 0, 0
		const n = 200
		for i := range n {
			from := mgl32.Vec3{-10 + float32(i)*.037, 1.6, float32(i) * .021}
			h.Emit(sense.Sound{Source: tt.id, At: tt.at, Carry: 60, Tick: 1})
			l := []sense.Listener{{ID: me, At: from}}
			if err := h.Step(space, l); err != nil {
				t.Fatal(err)
			}
			if l[0].Heard.Strength > 0 {
				heard++
			}
			w := []sense.Watcher{{ID: me, Eye: from, Forward: mgl32.Vec3{1}}}
			if err := s.Step(1, space, w, []sense.Target{{ID: tt.id, At: tt.at}}); err != nil {
				t.Fatal(err)
			}
			seen += len(w[0].Seen)
		}
		want := 0
		if tt.open {
			want = n
		}
		if heard != want || seen != want {
			t.Errorf("%s: %d heard it and %d saw it, want %d", tt.name, heard, seen, want)
		}
	}
}
