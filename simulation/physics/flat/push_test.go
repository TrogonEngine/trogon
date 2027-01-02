package flat

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

func move(t testing.TB, s *Space, n int, pos v2, rot float32) {
	t.Helper()
	if err := s.Move(id(n), pos, rot); err != nil {
		t.Fatal(err)
	}
}

// A platform carries a standing character by exactly its own movement, up,
// down and sideways, also when it falls faster than the character would.
func TestPlatformCarries(t *testing.T) {
	for _, v := range []v2{{3, 0}, {0, 3}, {0, -3}, {-2, 4}, {0, -40}, {60, 35}} {
		bodies(t, func(t *testing.T, at func(v2) Character) {
			s := space(t, rect(1, -2, -1, 0, 0, kinematic), rect(2, 0, -1, 2, 0, kinematic))
			c := at(v2{.1, .01})
			settle(t, s, &c, 3)
			from, p1, p2 := c.Position, v2{-1, -.5}, v2{1, -.5}
			for k := range 60 {
				d := v.Mul(dt * float32(k+1))
				move(t, s, 1, p1.Add(d), 0)
				move(t, s, 2, p2.Add(d), 0)
				fall(&c)
				step(t, s, &c)
				if !c.OnFloor || !nearV(c.Position, from.Add(d), 2e-3) || c.Velocity != (v2{}) {
					t.Fatalf("platform at %v: left behind at tick %d: %+v", v, k, c)
				}
				if !nearV(c.FloorVelocity, v, .05) {
					t.Fatalf("floor velocity %v, want %v", c.FloorVelocity, v)
				}
			}
			if len(s.Crushed()) > 0 {
				t.Fatalf("crushed: %v", s.Crushed())
			}
			// It walks on it, and at rest has no floor velocity.
			c.Velocity[0] = 1
			x := c.Position[0]
			step(t, s, &c)
			if !near(c.Position[0], x+dt, 1e-4) || c.FloorVelocity != (v2{}) {
				t.Fatalf("after the platform stopped: %+v", c)
			}
		})
	}
}

// A turning platform carries the point under the feet around its centre.
func TestTurningPlatform(t *testing.T) {
	bodies(t, func(t *testing.T, at func(v2) Character) {
		s := space(t, with(1, Box(v2{4, .2}), v2{0, -.2}, kinematic))
		c := at(v2{2, .01})
		settle(t, s, &c, 3)
		for k := range 60 {
			a := .5 * float32(k+1) / 60
			move(t, s, 1, v2{0, -.2}, a)
			fall(&c)
			step(t, s, &c)
			if !c.OnFloor {
				t.Fatalf("tick %d: off the platform: %+v", k, c)
			}
		}
		// The foot turned about (0, -.2) by half a radian, give or take the
		// width of the body against the tilted floor.
		sin, cos := math.Sincos(.5)
		want := v2{float32(2*cos - .2*sin), float32(2*sin+.2*cos) - .2}
		if !near(c.Position[0], want[0], .25) || !near(c.Position[1], want[1], .3) || clear(s, c) < 0 {
			t.Fatalf("at %v, want about %v", c.Position, want)
		}
	})
}

// A wall pushes the character ahead of it at any speed, and a door that
// swings does too.
func TestPush(t *testing.T) {
	bodies(t, func(t *testing.T, at func(v2) Character) {
		for _, d := range []float32{.05, 1, 400} {
			s := space(t, rect(1, -1000, -1, 1000, 0), rect(2, -2, .1, -1.9, 3, kinematic))
			c := at(v2{0, .01})
			settle(t, s, &c, 2)
			for k := range 60 {
				x := -1.95 + d*float32(k+1)
				if x > 900 {
					break
				}
				move(t, s, 2, v2{x, 1.55}, 0)
				fall(&c)
				step(t, s, &c)
				if want := max(0, x+.05+.3); !near(c.Position[0], want, .01) || !c.OnFloor {
					t.Fatalf("speed %v tick %d: at %v, want x %v", d, k, c.Position, want)
				}
				if x > -.3 && (!c.OnWall || c.WallNormal != (v2{1, 0})) {
					t.Fatalf("no wall: %+v", c)
				}
			}
		}
	})
	// A wall of tiles pushes like one piece, though each tile is the
	// obstacle of the others' pushes.
	bodies(t, func(t *testing.T, at func(v2) Character) {
		s := space(t, rect(100, -1000, -1, 1000, 0))
		var wall []Collider
		for i := range 12 {
			x, y := float32(i%4)-5, float32(i/4)+.01
			wall = append(wall, rect(i+1, x, y, x+1, y+1, kinematic))
			if err := s.Add(wall[i]); err != nil {
				t.Fatal(err)
			}
		}
		c := at(v2{0, .01})
		settle(t, s, &c, 2)
		for k := range 20 {
			d := 1.7 * float32(k+1)
			for i, w := range wall {
				move(t, s, i+1, w.Position.Add(v2{d, 0}), 0)
			}
			fall(&c)
			step(t, s, &c)
			if !near(c.Position[0], d-1+.3, .01) || !c.OnFloor || len(s.Crushed()) > 0 {
				t.Fatalf("tick %d: %+v, crushed %v", k, c, s.Crushed())
			}
		}
	})
	// A 3 m door turns a quarter in one step, across the character.
	s := space(t, with(1, Box(v2{1.5, .05}).Offset(v2{1.5, 0}), v2{}, kinematic))
	c := hero(v2{1.2, 1.2})
	c.Shape, c.TopDown = Circle(.3), true
	step(t, s, &c)
	move(t, s, 1, v2{}, math.Pi/2)
	step(t, s, &c)
	if c.Position[0] > -.34 || clear(s, c) < 0 || !c.OnWall {
		t.Fatalf("the door passed through: %+v", c)
	}
}

// Two that cross within one step do not pass each other.
func TestMovingAgainstMoving(t *testing.T) {
	for _, speed := range []float32{6, 600, 60000} {
		s := space(t, rect(1, 5, -2, 5.1, 2, kinematic))
		c := hero(v2{0, 0})
		c.TopDown = true
		step(t, s, &c)
		c.Velocity = v2{speed, 0}
		x := 5.05 - speed*dt
		move(t, s, 1, v2{x, 0}, 0)
		step(t, s, &c)
		if c.Position[0]+.3 > x-.05 {
			t.Fatalf("speed %v: character at %v passed the wall at %v", speed, c.Position, x)
		}
	}
	// A lift rises past a falling character: it ends on the lift.
	bodies(t, func(t *testing.T, at func(v2) Character) {
		for _, opt := range []func(*Collider){kinematic, func(c *Collider) { kinematic(c); oneWay(c) }} {
			s := space(t, rect(1, -1, -10, 1, -9.9, opt))
			c := at(v2{0, 0})
			step(t, s, &c)
			c.Velocity[1] = -300
			move(t, s, 1, v2{0, 20}, 0)
			step(t, s, &c)
			if !c.OnFloor || !near(c.Position[1], 20.05, .02) {
				t.Fatalf("the lift passed: %+v", c)
			}
		}
	})
}

func TestCrush(t *testing.T) {
	bodies(t, func(t *testing.T, at func(v2) Character) {
		s := space(t, rect(1, -2, -1, 2, 0, kinematic), rect(2, -2, 2.5, 2, 3))
		c := at(v2{0, .01})
		settle(t, s, &c, 3)
		first := float32(-1)
		for k := range 12 {
			y := .1 * float32(k+1)
			move(t, s, 1, v2{0, y - .5}, 0)
			fall(&c)
			step(t, s, &c)
			if clear(s, c) < -1e-4 && len(s.Crushed()) == 0 {
				t.Fatalf("lift at %v: inside, and not reported: %+v", y, c)
			}
			if len(s.Crushed()) > 0 && first < 0 {
				first = y
				want := physics.Crushed{Character: c.ID, Pusher: id(1), Obstacle: id(2)}
				if len(s.Crushed()) != 1 || s.Crushed()[0] != want {
					t.Fatalf("crushed %v, want %v", s.Crushed(), want)
				}
			}
			if g := gap(c.Shape, c.Position, 0, Box(v2{2, .25}), v2{0, 2.75}, 0); g < 0 {
				t.Fatalf("pushed %v into the ceiling", -g)
			}
		}
		if !near(first, .7, .001) { // 2.5 m of room for 1.8 m of character
			t.Fatalf("first crushed with the lift at %v", first)
		}
		move(t, s, 1, v2{0, -.5}, 0)
		step(t, s, &c)
		settle(t, s, &c, 60)
		if len(s.Crushed()) != 0 || !c.OnFloor || clear(s, c) < 0 {
			t.Fatalf("after the lift went back: %+v %v", c, s.Crushed())
		}
	})
}

// A lift under a sloped ceiling squeezes the character out sideways.
func TestSqueezeAlongCeiling(t *testing.T) {
	slope := poly3(t, v2{-3, 0}, v2{3, 3}, v2{-3, 3})
	s := space(t, rect(1, -5, -1, 5, 0, kinematic), with(2, slope, v2{0, 1.6}))
	c := tall(v2{0, .01})
	settle(t, s, &c, 3)
	for k := range 100 {
		move(t, s, 1, v2{0, .02*float32(k+1) - .5}, 0)
		fall(&c)
		step(t, s, &c)
		if len(s.Crushed()) > 0 || clear(s, c) < 0 {
			t.Fatalf("tick %d: crushed with room on the right: %+v", k, c)
		}
	}
	if c.Position[0] < .2 {
		t.Fatalf("did not slide: %+v", c)
	}
}

// A cabin of four colliders that move as one keeps the character inside,
// at any speed and in any direction.
func TestCabin(t *testing.T) {
	bodies(t, func(t *testing.T, at func(v2) Character) {
		for _, d := range []v2{{.1, 0}, {-.2, .3}, {70, -90}, {-3, -2}} {
			cabin := []Collider{rect(1, -1, -1, 1, 0, kinematic), rect(2, -1, 2, 1, 3, kinematic), rect(3, -2, -1, -1, 3, kinematic), rect(4, 1, -1, 2, 3, kinematic)}
			s := space(t, cabin...)
			c := at(v2{.2, .01})
			settle(t, s, &c, 3)
			from := c.Position
			for k := range 40 {
				by := d.Mul(float32(k + 1))
				for i, w := range cabin {
					move(t, s, i+1, w.Position.Add(by), 0)
				}
				fall(&c)
				step(t, s, &c)
				if !nearV(c.Position, from.Add(by), 5e-3) || !c.OnFloor || len(s.Crushed()) > 0 {
					t.Fatalf("moving by %v, tick %d: %+v, crushed %v", d, k, c, s.Crushed())
				}
			}
		}
	})
}
