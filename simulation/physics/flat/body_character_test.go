package flat

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// A character pushes a crate at its own speed, as long as its Push beats
// the friction, and does not move one that it does not.
func TestCharacterPushesCrate(t *testing.T) {
	bodies(t, func(t *testing.T, at func(v2) Character) {
		for _, c := range []struct {
			mass, push float32
			moves      bool
		}{{100, 600, true}, {20, 600, true}, {100, 450, false}, {150, 600, false}, {1000, 600, false}, {10, 0, false}} {
			s := yard(t, floor(), crate(1, v2{2, .5}, weighing(c.mass)))
			h := at(v2{0, .01})
			h.Push = c.push
			for range 120 {
				h.Velocity[0] = 2
				fall(&h)
				step(t, s, &h)
				if g := clearOf(s, 1); g < -2*slop {
					t.Fatalf("the crate is %v in the floor", -g)
				}
				if g := clear(s, h); g < -1e-4 {
					t.Fatalf("the character is %v in the crate", -g)
				}
			}
			x := get(t, s, 1).Position[0]
			// It gets there after 0.6 s, and then speeds the crate up to 2 m/s.
			want := float32(2)
			if a := c.push/c.mass - .5*g0; a > 0 {
				if top := 2 / a; top < 1.4 {
					want += 2 * (1.4 - top/2)
				} else {
					want += a * 1.4 * 1.4 / 2
				}
			}
			if c.moves != (want > 2) || !near(x, want, .07) {
				t.Errorf("%v kg pushed with %v N: at %v, want %v", c.mass, c.push, x, want)
			}
			if (!h.OnWall && !c.moves) || !h.OnFloor || !near(x-h.Position[0], .8+skin, .04) {
				t.Errorf("the pusher: %+v, crate at %v", h, x)
			}
		}
	})
}

// A free crate gains speed at the pushing force over its mass.
func TestPushIsLimited(t *testing.T) {
	s := space(t)
	if err := s.AddBody(crate(1, v2{.81, 0}, weighing(100), undamped)); err != nil {
		t.Fatal(err)
	}
	h := hero(v2{0, -.9})
	h.TopDown, h.Push = true, 300
	for range 30 {
		h.Velocity = v2{50, 0}
		step(t, s, &h)
	}
	if b := get(t, s, 1); !near(b.Velocity[0], 1.5, .06) {
		t.Errorf("300 N for half a second on 100 kg: %v m/s, want 1.5", b.Velocity[0])
	}
}

// A heavy crate that falls or slides onto a character stops at it.
func TestCharacterBlocksBodies(t *testing.T) {
	bodies(t, func(t *testing.T, at func(v2) Character) {
		s := yard(t, floor(), crate(1, v2{0, 6}, weighing(5000)), crate(2, v2{-6, .5}, weighing(5000), rough(0), going(v2{8, 0})))
		h := at(v2{0, .01})
		for range 120 {
			h.Velocity[0] = 0
			fall(&h)
			step(t, s, &h)
			if clear(s, h) < -1e-3 || !near(h.Position[0], 0, .01) || h.Position[1] < 0 {
				t.Fatalf("run over: %+v", h)
			}
		}
		if b := get(t, s, 1); !near(b.Position[1], 2.3, .05) {
			t.Errorf("the falling crate is at %v", b.Position)
		}
		if b := get(t, s, 2); !near(b.Position[0], -.8, .05) {
			t.Errorf("the sliding crate is at %v", b.Position)
		}
		if len(s.Crushed()) > 0 {
			t.Errorf("crushed: %v", s.Crushed())
		}
		// It steps aside, and the crate comes down.
		for range 120 {
			h.Velocity[0] = 3
			fall(&h)
			step(t, s, &h)
		}
		if b := get(t, s, 1); !near(b.Position[1], .5, 1.1) || b.Position[1] > 2 {
			t.Errorf("the crate hangs at %v", b.Position)
		}
	})
}

// A body carries the character on it: sideways, down, and up when it is
// pushed up by more than the character weighs.
func TestBodyCarriesCharacter(t *testing.T) {
	bodies(t, func(t *testing.T, at func(v2) Character) {
		raft := shaped(Box(v2{2, .25}))
		upright := func(b *Body) { b.FixedRotation = true }
		// A raft on ice.
		s := yard(t, floor(), crate(1, v2{0, .25}, raft, rough(0), undamped))
		h := at(v2{.5, .51})
		settle(t, s, &h, 10)
		if !h.OnFloor || h.Floor != id(1) {
			t.Fatalf("not on the raft: %+v", h)
		}
		if err := s.SetVelocity(id(1), v2{3, 0}, 0); err != nil {
			t.Fatal(err)
		}
		x := h.Position[0]
		for k := range 60 {
			fall(&h)
			step(t, s, &h)
			if b := get(t, s, 1); !near(h.Position[0]-x, b.Position[0], .005) || !h.OnFloor || !near(h.FloorVelocity[0], 3, .05) || h.Velocity[0] != 0 {
				t.Fatalf("tick %d: the raft is at %v, the character at %v: %+v", k, b.Position, h.Position, h)
			}
		}
		// It walks on it and jumps off it.
		h.Velocity[0] = 1
		before := h.Position[0]
		fall(&h)
		step(t, s, &h)
		if !near(h.Position[0]-before, 4*dt, .002) {
			t.Errorf("walks %v in a tick, want %v", h.Position[0]-before, 4*dt)
		}

		// A lift with a limited motor: 100 kg and the character's 600 N.
		for _, c := range []struct {
			force float32
			rises bool
		}{{1500, false}, {1700, true}} {
			s = yard(t, floor(), crate(1, v2{0, 2.25}, raft, weighing(100), upright))
			if err := s.AddJoint(Joint{ID: id(1), Kind: Slider, A: id(1), B: id(9000), AnchorB: v2{0, 2.75}, Axis: v2{0, 1}, Motor: true, MotorSpeed: 1, MotorMax: c.force}); err != nil {
				t.Fatal(err)
			}
			h = at(v2{.3, 2.51})
			for k := range 90 {
				fall(&h)
				step(t, s, &h)
				if k > 2 && (!h.OnFloor || clear(s, h) < -2*slop) {
					t.Fatalf("force %v tick %d: %+v, lift at %v", c.force, k, h, get(t, s, 1).Position)
				}
			}
			if y := get(t, s, 1).Position[1]; (y > 2.7) != c.rises || (y < 2) == c.rises {
				t.Errorf("a lift of %v N is at %v", c.force, y)
			}
		}
	})
}

// A character on one end of a seesaw takes it down.
func TestSeesaw(t *testing.T) {
	s := yard(t, floor(), crate(1, v2{0, 1}, shaped(Box(v2{2, .1})), weighing(50)))
	tie(t, s, Joint{ID: id(1), Kind: Pin, A: id(1), AnchorB: v2{0, 1}})
	h := tall(v2{1.5, 1.11})
	for range 120 {
		h.Velocity[0] = 0
		fall(&h)
		step(t, s, &h)
	}
	if b := get(t, s, 1); b.Rotation > -.3 || clear(s, h) < -2*slop {
		t.Errorf("it stands at %v, the plank is at %v", h.Position, b.Rotation)
	}
}

// Characters that stand still let what they stand on sleep.
func TestSleepUnderCharacter(t *testing.T) {
	s := yard(t, floor(), crate(1, v2{0, .5}))
	h := hero(v2{0, 1.01})
	settle(t, s, &h, 120)
	if !get(t, s, 1).Sleeping || !h.OnFloor {
		t.Fatalf("awake under %+v", h)
	}
	c := hero(v2{-3, .01})
	c.ID, c.Push = id(1000001), 1000 // the crate carries 100 kg and the first one's 600 N
	for range 120 {
		fall(&h)
		fall(&c)
		c.Velocity[0] = 2
		step(t, s, &h, &c)
	}
	if b := get(t, s, 1); b.Position[0] < .3 || !near(h.Position[0], b.Position[0], .02) {
		t.Errorf("pushed to %v, with the other at %v", b.Position, h.Position)
	}
	// Contacts name the character.
	found := false
	for _, e := range s.Contacts() {
		found = found || (e.Body == id(1) && e.Other == h.ID && e.Phase == physics.TriggerStay && e.Normal[1] < -.9)
	}
	if !found {
		t.Errorf("contacts: %+v", s.Contacts())
	}
}

// A wall pushes a character, and the character the crate in front of it.
func TestWallPushesCharacterAndCrate(t *testing.T) {
	s := yard(t, append(floor(), rect(1, -3, .1, -2, 3, kinematic)), crate(2, v2{1, .5}))
	h := hero(v2{0, .01})
	settle(t, s, &h, 5)
	for k := range 120 {
		move(t, s, 1, v2{-2.5 + .04*float32(k+1), 1.55}, 0)
		h.Velocity[0] = 0
		fall(&h)
		step(t, s, &h)
		if len(s.Crushed()) > 0 {
			t.Fatalf("tick %d: crushed: %+v", k, h)
		}
	}
	if b := get(t, s, 2); b.Position[0] < 3.3 {
		t.Errorf("the crate is at %v", b.Position)
	}
}
