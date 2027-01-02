package physics_test

import (
	"fmt"
	"slices"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

// A kinematic collider and a character may share an ID. Moving the
// character must update only its own capsule, even in an indexed crowd.
func TestCrowdCharacterWithCollider(t *testing.T) {
	sc := newScene(t)
	for i := 1; i <= 200; i++ {
		sc.character(i, vec3{0, 0, float32(2 * i)})
	}
	c := kinematic(cube(.5))
	c.Layer = 2
	e := sc.solid(201, vec3{}, ident(), c)
	hero := physics.DefaultCharacterBody()
	hero.Velocity[0] = 120
	*add[physics.CharacterBody](sc, e, physics.CharacterBodyComponentID) = hero
	sc.tick(1)
	for _, tc := range []struct {
		pos   vec3
		layer uint32
		want  []uuid.UUID
	}{
		{vec3{}, 2, []uuid.UUID{id(201)}},
		{vec3{0, 1, 0}, 1, nil},
		{vec3{2, 1, 0}, 1, []uuid.UUID{id(201)}},
	} {
		got := sc.sp.OverlapSphere(tc.pos, .1, physics.Filter{Mask: tc.layer}, nil)
		if !slices.Equal(got, tc.want) {
			t.Errorf("at %v on layer %d got %v, want %v", tc.pos, tc.layer, got, tc.want)
		}
	}
}

func TestCrowdTriggerQueries(t *testing.T) {
	sc := newScene(t)
	sensor := kinematic(cube(.5))
	sensor.Trigger = true
	for i := 1; i <= 200; i++ {
		sc.solid(i, vec3{float32(2 * i), 0, 0}, ident(), sensor)
	}
	moving := sc.solid(201, vec3{}, ident(), sensor)
	sensor.Layer = 2
	sc.solid(202, vec3{}, ident(), sensor)
	sc.solid(203, vec3{}, ident(), cube(.5))
	sc.solid(204, vec3{}, ident(), kinematic(cube(.5)))
	check := func(p vec3, mask uint32, want ...uuid.UUID) {
		t.Helper()
		slices.SortFunc(want, uuid.UUID.Compare)
		f := physics.Filter{Mask: mask, Triggers: true}
		got := sc.sp.OverlapSphere(p, .25, f, nil)
		if !slices.Equal(got, want) {
			t.Fatalf("at %v on mask %d got %v, want %v", p, mask, got, want)
		}
	}
	sc.tick(1)
	// Compare cold scans and indexed results with both static and
	// kinematic hits ahead of the trigger list.
	for range 10 {
		check(vec3{}, 1, id(201), id(203), id(204))
		check(vec3{}, 2, id(202))
	}
	saved, err := sc.w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	dest := vec3{-30, 0, 0}
	sc.xf(moving).Position = dest
	sc.tick(1)
	for range 10 {
		check(vec3{}, 3, id(202), id(203), id(204))
		check(dest, 1, id(201))
	}
	// Queries before the next tick must already see the restored shapes.
	if err := sc.w.RestoreResources(saved); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		check(vec3{}, 1, id(201), id(203), id(204))
		check(dest, 1)
	}
}

// Include the whole tick so rebuilding the spatial index, moving each
// capsule and updating its bounds are all charged to the benchmark.
func BenchmarkCharacterCrowd(b *testing.B) {
	for _, n := range []int{200, 512, 2048} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			sc := newScene(b)
			for i := range n {
				e := sc.character(i+1, vec3{float32(i%32) * 2, 0, float32(i/32) * 2})
				sc.char(e).Velocity[0] = 1
			}
			sc.tick(2)
			b.ReportAllocs()
			for b.Loop() {
				sc.tick(1)
			}
		})
	}
}

// A grid of sensor volumes queried by nearby agents once per tick. This
// includes both the physics tick and the public query, including filtering.
func BenchmarkCrowdTriggerQueries(b *testing.B) {
	for _, n := range []int{200, 512, 2048} {
		b.Run(fmt.Sprint(n), func(b *testing.B) {
			sc := newScene(b)
			positions := make([]vec3, n)
			sensor := cube(.75)
			sensor.Trigger = true
			for i := range positions {
				positions[i] = vec3{float32(i%32) * 3, 0, float32(i/32) * 3}
				sc.solid(i+1, positions[i], ident(), sensor)
			}
			f := physics.Filter{Mask: 1, Triggers: true}
			dst := make([]uuid.UUID, 0, 8)
			sc.tick(2)
			for _, p := range positions {
				dst = sc.sp.OverlapSphere(p, 1.5, f, dst[:0])
			}
			b.ReportAllocs()
			for b.Loop() {
				sc.tick(1)
				for _, p := range positions {
					dst = sc.sp.OverlapSphere(p, 1.5, f, dst[:0])
				}
			}
		})
	}
}

// The platforms move back and forth without changing IDs or storage order.
// Include a separate test of kinematic sorting without any trigger queries.
func BenchmarkKinematicCrowd(b *testing.B) {
	for _, tc := range []struct {
		n         int
		character bool
	}{{32, false}, {512, false}, {2048, false}, {2048, true}} {
		n := tc.n
		name := fmt.Sprint(n)
		if tc.character {
			name += "-character"
		}
		b.Run(name, func(b *testing.B) {
			sc := newScene(b)
			platform := kinematic(cube(.5))
			moving := make([]world.Entity, n)
			for i := range moving {
				moving[i] = sc.solid(i+1, vec3{float32(i%32) * 3, 0, float32(i/32) * 3}, ident(), platform)
			}
			if tc.character {
				sc.character(n+1, vec3{0, .5, 0})
			}
			step := func() {
				for _, e := range moving {
					x := sc.xf(e)
					x.Position[1] = .1 - x.Position[1]
				}
				sc.tick(1)
			}
			step()
			step()
			b.ReportAllocs()
			for b.Loop() {
				step()
			}
		})
	}
}
