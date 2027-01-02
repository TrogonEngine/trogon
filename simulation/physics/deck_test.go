package physics_test

import (
	"math"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

func TestGroundDecks(t *testing.T) {
	sc := newScene(t)
	// Existing static colliders must survive both kinds of rebuild.
	sc.solid(3, vec3{12, 2, 0}, ident(), cube(1))
	sc.tick(1)
	g := ground(-3, -3, 1, 7, 7, flat)
	g.Layer = 4
	deck := physics.GroundDeck{ID: id(6), Center: vec3{0, 3, 0}, HalfExtents: vec3{2, .25, 2}}
	g.Decks = []physics.GroundDeck{deck}
	sc.ground(1, g)
	check := func(want uuid.UUID, y float32) {
		t.Helper()
		h, ok := sc.sp.RayCast(vec3{0, 6, 0}, vec3{0, -1, 0}, 8, 4)
		if !ok || h.Entity != want || h.Point[1] != y {
			t.Fatal(h, want, y)
		}
		if h, ok := sc.sp.RayCast(vec3{12, 5, 0}, vec3{0, -1, 0}, 6, 1); !ok || h.Entity != id(3) {
			t.Fatal("lost static", h)
		}
		if _, ok := sc.sp.RayCast(vec3{0, 6, 0}, vec3{0, -1, 0}, 9, 1); ok {
			t.Fatal("wrong layer")
		}
	}
	check(deck.ID, 3.25)
	if h, ok := sc.sp.SphereCast(vec3{0, 1, 0}, .25, vec3{0, 1, 0}, 4, 4); !ok || h.Entity != deck.ID || h.Normal[1] > -.99 {
		t.Fatal(h)
	}
	if hits := sc.sp.OverlapBox(vec3{0, 3, 0}, ident(), vec3{.5, .5, .5}, physics.Filter{Mask: 4}, nil); len(hits) != 1 || hits[0] != deck.ID {
		t.Fatal(hits)
	}
	sc.solid(4, vec3{15, 1, 0}, ident(), cube(1))
	sc.tick(1)
	check(deck.ID, 3.25)
	before := sc.w.StateHash()
	for _, bad := range []physics.GroundDeck{
		{ID: groundID(1), Center: deck.Center, HalfExtents: deck.HalfExtents},
		{Center: deck.Center, HalfExtents: deck.HalfExtents},
		{ID: id(7), Center: deck.Center, HalfExtents: vec3{1, 0, 1}},
		{ID: id(7), Center: vec3{0, float32(math.NaN()), 0}, HalfExtents: deck.HalfExtents},
		deck,
	} {
		invalid := g
		invalid.Decks = []physics.GroundDeck{deck, bad}
		if err := sc.sp.SetGround(groundID(1), invalid); core.CodeOf(err) != core.CodeInvalid {
			t.Fatalf("accepted %+v", bad)
		}
		check(deck.ID, 3.25)
	}
	if err := sc.sp.SetGround(groundID(2), g); core.CodeOf(err) != core.CodeInvalid {
		t.Fatal("duplicate deck ID")
	}
	if sc.w.StateHash() != before {
		t.Fatal("rejected deck changed state")
	}
	save, err := sc.w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	g.Decks = nil
	sc.ground(1, g)
	check(groundID(1), 0)
	if err := sc.w.RestoreResources(save); err != nil {
		t.Fatal(err)
	}
	if sc.w.StateHash() != before {
		t.Fatal("deck lost on restore")
	}
	check(deck.ID, 3.25)
	sc.sp.RemoveGround(groundID(1))
	if _, ok := sc.sp.RayCast(vec3{0, 6, 0}, vec3{0, -1, 0}, 8, 4); ok {
		t.Fatal("ghost after eviction")
	}
}

func TestGroundDeckBody(t *testing.T) {
	sc := newScene(t)
	g := ground(-5, -5, 1, 11, 11, flat)
	g.Decks = []physics.GroundDeck{{ID: id(6), Center: vec3{0, 3, 0}, HalfExtents: vec3{2, .25, 2}}}
	sc.ground(1, g)
	b := sc.body(1, vec3{0, 4, 0}, ident(), cube(.25), nil)
	sc.tick(180)
	if p := sc.pos(b); !near(p[1], 3.5, .02) || !sc.rigid(b).Sleeping {
		t.Fatal("failed to settle on deck", p)
	}
	g.Decks = nil
	sc.ground(1, g)
	sc.tick(180)
	if p := sc.pos(b); !near(p[1], .25, .02) {
		t.Fatal("sleeping body left in air", p)
	}
}

func TestGroundDeckHash(t *testing.T) {
	hash := func(d physics.GroundDeck) uint64 {
		sc := newScene(t)
		g := ground(-3, -3, 1, 7, 7, flat)
		g.Decks = []physics.GroundDeck{d}
		sc.ground(1, g)
		return sc.w.StateHash()
	}
	d := physics.GroundDeck{ID: id(6), Center: vec3{0, 3, 0}, HalfExtents: vec3{2, .25, 2}}
	want := hash(d)
	for i := range 3 {
		moved, scaled := d, d
		moved.Center[i] += .01
		scaled.HalfExtents[i] += .01
		if want == hash(moved) || want == hash(scaled) {
			t.Fatal("unhashed axis", i)
		}
	}
	d.ID = id(7)
	if want == hash(d) {
		t.Fatal("unhashed ID")
	}
}
