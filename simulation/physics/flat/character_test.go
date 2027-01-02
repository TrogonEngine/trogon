package flat

import (
	"math"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

// tiles is a row of n 1 m tiles from x on, with their tops at y.
func tiles(first int, x, y float32, n int, opts ...func(*Collider)) []Collider {
	var out []Collider
	for i := range n {
		x := x + float32(i)
		out = append(out, rect(first+i, x, y-1, x+1, y, opts...))
	}
	return out
}

func TestRestOnFloor(t *testing.T) {
	bodies(t, func(t *testing.T, at func(v2) Character) {
		s := space(t, tiles(1, -3, 0, 6)...)
		c := at(v2{.2, 1})
		settle(t, s, &c, 60)
		if !c.OnFloor || c.FloorNormal != (v2{0, 1}) || c.OnWall || c.Velocity != (v2{}) {
			t.Fatalf("not at rest: %+v", c)
		}
		if y := c.Position[1]; y < 0 || y > 2*skin {
			t.Fatalf("rests at %v", y)
		}
		rest := c.Position
		settle(t, s, &c, 60)
		if c.Position != rest {
			t.Fatalf("drifts from %v to %v", rest, c.Position)
		}
	})
}

// A run over tile seams neither stops, hops nor loses the floor, at the
// origin and 8 km away, where a float32 is half a millimetre.
func TestSeamsDoNotSnag(t *testing.T) {
	for _, origin := range []float32{0, 1000, -8000} {
		for _, speed := range []float32{4, -4, .7, 25} {
			bodies(t, func(t *testing.T, at func(v2) Character) {
				s := space(t, tiles(1, origin-40, origin+.3, 80)...)
				c := at(v2{origin, origin + .31})
				settle(t, s, &c, 5)
				y, x := c.Position[1], float64(c.Position[0])
				for k := range 80 {
					c.Velocity[0] = speed
					fall(&c)
					step(t, s, &c)
					x += float64(speed * dt)
					if c.Velocity != (v2{speed, 0}) || !c.OnFloor || c.OnWall {
						t.Fatalf("origin %v speed %v tick %d: snagged: %+v", origin, speed, k, c)
					}
					if !near(c.Position[1], y, 1e-3) || !near(c.Position[0], float32(x), .05) {
						t.Fatalf("origin %v speed %v tick %d: at %v, want %v %v", origin, speed, k, c.Position, x, y)
					}
				}
			})
		}
	}
}

// A wall made of tiles does not stop a fall or a jump along it, nor does a
// ceiling of tiles stop a run under it.
func TestWallAndCeilingSeams(t *testing.T) {
	bodies(t, func(t *testing.T, at func(v2) Character) {
		var cs []Collider
		for i := range 20 {
			cs = append(cs, rect(1+i, 1, float32(i), 2, float32(i+1)))
		}
		s := space(t, cs...)
		c := at(v2{.5, 15})
		v := float32(0)
		for k := range 50 {
			c.Velocity[0] = 5
			fall(&c)
			v = max(v-gravity*dt, -20)
			y := c.Position[1]
			step(t, s, &c)
			if c.Velocity[1] != v || !near(c.Position[1], y+v*dt, 1e-4) {
				t.Fatalf("tick %d: the wall slowed the fall: %v after %v", k, c.Velocity, v)
			}
		}
		if !c.OnWall || c.WallNormal != (v2{-1, 0}) || c.Velocity[0] != 0 {
			t.Fatalf("no wall: %+v", c)
		}

		s = space(t, tiles(1, -5, 3, 30)...)
		c = at(v2{0, 0})
		for k := range 100 {
			c.Velocity = v2{5, 2}
			step(t, s, &c)
			if c.Velocity[0] != 5 {
				t.Fatalf("tick %d: the ceiling stopped the run: %+v", k, c)
			}
		}
		if !c.OnCeiling || c.Velocity[1] != 0 || c.OnFloor || c.OnWall {
			t.Fatalf("no ceiling: %+v", c)
		}
	})
}

// Pressing into inside corners, square and sharp, moves nothing.
func TestCornersDoNotJitter(t *testing.T) {
	ramp := poly3(t, v2{0, 0}, v2{4, 0}, v2{4, 2})       // a floor
	steep := poly3(t, v2{0, 0}, v2{2, 0}, v2{2, 4})      // a wall
	overhang := poly3(t, v2{0, 4}, v2{2, 0.5}, v2{2, 4}) // leans over the floor
	for name, cs := range map[string][]Collider{
		"wall":     append(tiles(1, -4, 0, 5), rect(90, 1, 0, 2, 3)),
		"steep":    append(tiles(1, -4, 0, 9), with(90, steep, v2{1, 0})),
		"overhang": append(tiles(1, -4, 0, 9), with(90, overhang, v2{1, 0})),
		"ramp":     append(tiles(1, -4, 0, 9), with(90, ramp, v2{0, 0}), rect(91, 2, 0, 3, 5)),
	} {
		t.Run(name, func(t *testing.T) {
			bodies(t, func(t *testing.T, at func(v2) Character) {
				s := space(t, cs...)
				c := at(v2{-1.5, .01})
				for range 120 {
					c.Velocity[0] = 5
					fall(&c)
					step(t, s, &c)
				}
				rest := c.Position
				for k := range 60 {
					c.Velocity[0] = 5
					fall(&c)
					step(t, s, &c)
					if !nearV(c.Position, rest, 1e-5) || !c.OnFloor || !c.OnWall && !c.OnCeiling {
						t.Fatalf("tick %d: moved from %v: %+v", k, rest, c)
					}
					if c.Velocity != (v2{}) {
						t.Fatalf("tick %d: keeps velocity %v", k, c.Velocity)
					}
				}
			})
		})
	}
}

// Up a ramp, over its crest, along the top and down the other side: the
// character keeps its speed and the floor.
func TestSlopesDoNotLaunch(t *testing.T) {
	up := poly3(t, v2{0, 0}, v2{3, 0}, v2{3, 3})
	down := poly3(t, v2{0, 0}, v2{3, 0}, v2{0, 3})
	cs := append(tiles(1, -5, 0, 20), with(50, up, v2{0, 0}), rect(51, 3, 2, 4, 3), rect(52, 4, 2, 5, 3), with(53, down, v2{5, 0}))
	for _, speed := range []float32{1, 4, 12} {
		bodies(t, func(t *testing.T, at func(v2) Character) {
			s := space(t, cs...)
			c := at(v2{-2, .01})
			settle(t, s, &c, 3)
			top := float32(0)
			for k := 0; c.Position[0] < 11; k++ {
				x := c.Position[0]
				c.Velocity[0] = speed
				fall(&c)
				step(t, s, &c)
				if !c.OnFloor || c.Velocity != (v2{speed, 0}) || !near(c.Position[0]-x, speed*dt, 2e-3) {
					t.Fatalf("speed %v tick %d: %+v", speed, k, c)
				}
				top = max(top, c.Position[1])
			}
			if !near(top, 3, .02) || !near(c.Position[1], 0, .02) {
				t.Fatalf("speed %v: rose to %v and ended at %v", speed, top, c.Position)
			}
		})
	}
}

func TestMaxSlope(t *testing.T) {
	for _, tc := range []struct {
		degrees, max float64
		climbs       bool
	}{{30, 45, true}, {45, 45, true}, {46, 45, false}, {60, 45, false}, {60, 65, true}, {20, 10, false}, {80, 45, false}} {
		bodies(t, func(t *testing.T, at func(v2) Character) {
			h := float32(math.Tan(tc.degrees*math.Pi/180) * 4)
			cs := append(tiles(1, -5, 0, 6), with(50, poly3(t, v2{0, 0}, v2{4, 0}, v2{4, h}), v2{0, 0}))
			s := space(t, cs...)
			c := at(v2{-1, .01})
			c.MaxSlope = float32(tc.max * math.Pi / 180)
			for range 60 {
				c.Velocity[0] = 3
				fall(&c)
				step(t, s, &c)
			}
			if climbed := c.Position[1] > .3; climbed != tc.climbs || !c.OnFloor || c.OnWall == tc.climbs {
				t.Fatalf("slope %v max %v: %+v", tc.degrees, tc.max, c)
			}
			if !tc.climbs {
				return
			}
			// Standing on it, it does not slide.
			rest := c.Position
			settle(t, s, &c, 60)
			if !nearV(c.Position, rest, 1e-3) || !near(c.FloorNormal[1], float32(math.Cos(tc.degrees*math.Pi/180)), 1e-5) {
				t.Fatalf("slope %v: slid from %v: %+v", tc.degrees, rest, c)
			}
		})
	}
}

// Dropped on a slope too steep to stand on, it slides down; between two of
// them it stands.
func TestSteepSlopes(t *testing.T) {
	right := poly3(t, v2{0, 0}, v2{2, 0}, v2{0, 4}) // falls to the right
	left := poly3(t, v2{0, 0}, v2{2, 0}, v2{2, 4})
	bodies(t, func(t *testing.T, at func(v2) Character) {
		s := space(t, append(tiles(1, 0, 0, 12), with(50, right, v2{0, 0}))...)
		c := at(v2{1, 3})
		slid := false
		for range 20 {
			fall(&c)
			step(t, s, &c)
			slid = slid || (c.OnWall && !c.OnFloor && c.Velocity[0] > 0 && c.Velocity[1] < 0)
		}
		settle(t, s, &c, 180)
		if !slid || !c.OnFloor || c.Position[0] < 1.8 || !near(c.Position[1], 0, .02) {
			t.Fatalf("did not slide to the floor: %+v", c)
		}

		s = space(t, with(50, right, v2{0, 0}), with(51, left, v2{2, 0}))
		c = at(v2{2.1, 5})
		settle(t, s, &c, 120)
		rest := c.Position
		if !c.OnFloor || c.FloorNormal != (v2{0, 1}) || c.Velocity != (v2{}) {
			t.Fatalf("not wedged: %+v", c)
		}
		settle(t, s, &c, 60)
		if !nearV(c.Position, rest, 1e-4) {
			t.Fatalf("jitters from %v to %v", rest, c.Position)
		}
	})
}

func TestStepUp(t *testing.T) {
	for _, tc := range []struct {
		height, speed float32
		climbs        bool
	}{{.1, 4, true}, {.34, 4, true}, {.34, .05, true}, {.34, 40, true}, {.4, 4, false}, {.4, 40, false}, {1, 4, false}} {
		bodies(t, func(t *testing.T, at func(v2) Character) {
			s := space(t, append(tiles(1, -4, 0, 4), tiles(10, 0, tc.height, 60)...)...)
			c := at(v2{-.32, .01})
			settle(t, s, &c, 3)
			for k := range 60 {
				c.Velocity[0] = tc.speed
				fall(&c)
				step(t, s, &c)
				if !c.OnFloor {
					t.Fatalf("step %v speed %v tick %d: off the floor: %+v", tc.height, tc.speed, k, c)
				}
			}
			if climbed := near(c.Position[1], tc.height, .02) || (tc.speed < 1 && c.Position[1] > .05); climbed != tc.climbs || c.OnWall == tc.climbs {
				t.Fatalf("step %v speed %v: %+v", tc.height, tc.speed, c)
			}
			if tc.climbs && c.Velocity[0] != tc.speed {
				t.Fatalf("step %v speed %v: lost speed: %v", tc.height, tc.speed, c.Velocity)
			}
		})
	}
}

// Stairs are walked up and down without leaving the floor. A step under a
// ceiling too low to stand there is a wall.
func TestStairs(t *testing.T) {
	bodies(t, func(t *testing.T, at func(v2) Character) {
		cs := tiles(1, -4, 0, 24)
		for i := range 6 {
			x, y := 1+.5*float32(i), .3*float32(i+1)
			cs = append(cs, rect(50+i, x, 0, x+.5, y), rect(60+i, 10-x-.5, 0, 10-x, y))
		}
		cs = append(cs, rect(70, 4, 0, 6, 1.8))
		for _, speed := range []float32{3, 20} {
			s := space(t, cs...)
			c := at(v2{0, .01})
			c.SnapLength = .3 // a whole step
			settle(t, s, &c, 3)
			top := float32(0)
			for k := 0; c.Position[0] < 11; k++ {
				c.Velocity[0] = speed
				fall(&c)
				step(t, s, &c)
				if !c.OnFloor || c.Velocity[0] != speed || k > 400 {
					t.Fatalf("speed %v tick %d: %+v", speed, k, c)
				}
				top = max(top, c.Position[1])
			}
			if !near(top, 1.8, .02) || !near(c.Position[1], 0, .02) {
				t.Fatalf("speed %v: rose to %v, ended at %v", speed, top, c.Position)
			}
		}

		s := space(t, append(tiles(1, -4, 0, 4), rect(10, 0, -1, 4, .2), rect(11, 0, 1.9, 4, 3))...)
		c := at(v2{-1, .01})
		for range 60 {
			c.Velocity[0] = 3
			fall(&c)
			step(t, s, &c)
		}
		if !c.OnWall || !c.OnFloor || c.Position[0] > 0 {
			t.Fatalf("stepped into a gap that is too low: %+v", c)
		}
	})
}

func TestFloorSnap(t *testing.T) {
	bodies(t, func(t *testing.T, at func(v2) Character) {
		for _, tc := range []struct {
			drop, snap float32
			follows    bool
		}{{.15, .2, true}, {.15, 0, false}, {.5, .2, false}} {
			s := space(t, append(tiles(1, -4, 0, 5), tiles(10, 1, -tc.drop, 6)...)...)
			c := at(v2{0, .01})
			c.SnapLength = tc.snap
			c.StepHeight = 0
			settle(t, s, &c, 3)
			air := 0
			for range 60 {
				c.Velocity[0] = 4
				fall(&c)
				step(t, s, &c)
				if !c.OnFloor {
					air++
				}
			}
			if (air == 0) != tc.follows || !c.OnFloor || !near(c.Position[1], -tc.drop, .02) {
				t.Fatalf("drop %v snap %v: %d ticks in the air: %+v", tc.drop, tc.snap, air, c)
			}
		}
		// A jump is not snapped back.
		s := space(t, tiles(1, -4, 0, 8)...)
		c := at(v2{0, .01})
		settle(t, s, &c, 3)
		c.Velocity[1] = 1
		step(t, s, &c)
		if c.OnFloor || !near(c.Velocity[1], 1, 1e-6) || c.Position[1] < .015 {
			t.Fatalf("the jump was snapped: %+v", c)
		}
	})
}

// A jump reaches the height its speed gives and lands.
func TestJump(t *testing.T) {
	bodies(t, func(t *testing.T, at func(v2) Character) {
		s := space(t, tiles(1, -4, 0, 8)...)
		c := at(v2{0, .01})
		settle(t, s, &c, 3)
		c.Velocity[1] = 8
		top, ticks := float32(0), 0
		for ; ticks == 0 || !c.OnFloor; ticks++ {
			fall(&c)
			step(t, s, &c)
			top = max(top, c.Position[1])
		}
		if !near(top, 8*8/(2.*gravity), .08) || !near(float32(ticks)*dt, 2*8/float32(gravity), .04) || c.Velocity[1] != 0 {
			t.Fatalf("rose to %v in %d ticks: %+v", top, ticks, c)
		}
	})
}

func TestOneWay(t *testing.T) {
	bodies(t, func(t *testing.T, at func(v2) Character) {
		build := func() *Space {
			return space(t, append(tiles(1, -6, 0, 12), rect(50, -1, 1.2, 0, 1.4, oneWay), rect(51, 0, 1.2, 1, 1.4, oneWay), rect(52, -1, .4, 1, .5, oneWay))...)
		}
		// Up through both platforms, down on the upper one.
		s := build()
		c := at(v2{0, .01})
		settle(t, s, &c, 3)
		c.Velocity[1] = 9
		for range 90 {
			fall(&c)
			step(t, s, &c)
			if c.OnCeiling || c.OnWall {
				t.Fatalf("blocked from below: %+v", c)
			}
		}
		if !c.OnFloor || !near(c.Position[1], 1.4, .02) || (c.Floor != id(50) && c.Floor != id(51)) {
			t.Fatalf("did not land: %+v", c)
		}
		// Down on request: to the next platform, not to the floor.
		c.DropThrough = true
		fall(&c)
		step(t, s, &c)
		if c.OnFloor || c.DropThrough {
			t.Fatalf("did not drop: %+v", c)
		}
		settle(t, s, &c, 40)
		if !c.OnFloor || c.Floor != id(52) || !near(c.Position[1], .5, .02) {
			t.Fatalf("dropped past the next platform: %+v", c)
		}
		c.DropThrough = true
		settle(t, s, &c, 40)
		if !near(c.Position[1], 0, .02) {
			t.Fatalf("did not drop again: %+v", c)
		}
		// On solid ground the request does nothing.
		c.DropThrough = true
		settle(t, s, &c, 1)
		if !c.OnFloor || !near(c.Position[1], 0, .02) {
			t.Fatalf("dropped into the ground: %+v", c)
		}
		// From the side it walks through.
		c.Position = v2{-3, .01}
		for range 60 {
			c.Velocity[0] = 6
			fall(&c)
			step(t, s, &c)
			if c.OnWall || c.Position[1] > .02 {
				t.Fatalf("blocked from the side: %+v", c)
			}
		}
		// At any speed it lands.
		c = at(v2{0, 5000})
		c.Velocity[1] = -500000
		step(t, s, &c)
		if !near(c.Position[1], 1.4, .02) {
			t.Fatalf("fell through: %+v", c)
		}
	})
}

// One-way platforms can be slopes: up through, down on, and off again.
func TestOneWaySlope(t *testing.T) {
	bodies(t, func(t *testing.T, at func(v2) Character) {
		s := space(t, append(tiles(1, -6, -3, 12), with(50, Box(v2{4, .1}), v2{0, 0}, rotated(.6), oneWay))...)
		c := at(v2{0, 3})
		settle(t, s, &c, 60)
		if !c.OnFloor || c.Floor != id(50) {
			t.Fatalf("not on the slope: %+v", c)
		}
		for range 10 {
			c.Velocity[0] = 2
			fall(&c)
			step(t, s, &c)
			if c.Floor != id(50) {
				t.Fatalf("lost the slope: %+v", c)
			}
		}
		c.DropThrough = true
		settle(t, s, &c, 60)
		if c.Floor == id(50) || !near(c.Position[1], -3, .02) {
			t.Fatalf("did not drop through the slope: %+v", c)
		}
	})
}

func TestTopDown(t *testing.T) {
	s := space(t, rect(1, 2, -5, 3, 5), rect(2, -5, 2, 5, 3), rect(3, -3, -5, -2, 5, oneWay, rotated(0)))
	c := hero(v2{0, 0})
	c.Shape, c.TopDown = Circle(.4), true
	// Diagonally into a corner: along one wall, then at rest, no jitter.
	for range 120 {
		c.Velocity = v2{3, 2}
		step(t, s, &c)
		if c.OnFloor || c.FloorNormal != (v2{}) {
			t.Fatalf("a floor in top-down: %+v", c)
		}
	}
	rest := c.Position
	if !c.OnWall || c.Velocity != (v2{}) || !nearV(rest, v2{1.6, 1.6}, .01) {
		t.Fatalf("not in the corner: %+v", c)
	}
	c.Velocity = v2{3, 2}
	step(t, s, &c)
	if c.Position != rest {
		t.Fatalf("jitters from %v to %v", rest, c.Position)
	}
	// Away from the wall it is free in both axes.
	c.Velocity = v2{-3, -6}
	step(t, s, &c)
	if !nearV(c.Position, rest.Add(v2{-.05, -.1}), 1e-4) || c.OnWall {
		t.Fatalf("held by the wall: %+v", c)
	}
}

// A one-way collider turned on its side is a one-way door.
func TestOneWayDoor(t *testing.T) {
	s := space(t, with(1, Box(v2{5, .1}), v2{2, 0}, rotated(-math.Pi/2), oneWay)) // its +Y is to the right
	c := hero(v2{0, 0})
	c.Shape, c.TopDown = Circle(.4), true
	for range 60 {
		c.Velocity = v2{4, 0}
		step(t, s, &c)
	}
	if c.Position[0] < 3.9 {
		t.Fatalf("blocked from inside: %+v", c)
	}
	for range 60 {
		c.Velocity = v2{-4, 0}
		step(t, s, &c)
	}
	if !near(c.Position[0], 2.5, .02) || !c.OnWall {
		t.Fatalf("passed back: %+v", c)
	}
}

func TestCharactersBlockEachOther(t *testing.T) {
	s := space(t, tiles(1, -5, 0, 10)...)
	a, b := hero(v2{-1, .01}), hero(v2{1, .01})
	b.ID = id(1000001)
	for range 60 {
		a.Velocity[0], b.Velocity[0] = 3, -3
		fall(&a)
		fall(&b)
		step(t, s, &a, &b)
	}
	if d := b.Position[0] - a.Position[0]; !near(d, .6, .02) || d < .6 || !a.OnWall || !b.OnWall {
		t.Fatalf("%v apart: %+v %+v", d, a, b)
	}
	// Queries see both; one that is not listed any more is gone.
	if h, ok := s.RayCast(v2{-4, 1}, v2{1, 0}, 9, physics.AllLayers); !ok || h.ID != a.ID {
		t.Fatalf("ray hit %+v", h)
	}
	step(t, s, &b)
	if h, ok := s.RayCast(v2{-4, 1}, v2{1, 0}, 9, physics.AllLayers); !ok || h.ID != b.ID {
		t.Fatalf("ray hit %+v", h)
	}
	if s.Len() != 10 {
		t.Fatalf("%d colliders", s.Len())
	}
	// A mask that leaves out the other's layer ignores it.
	a.Layer, b.Layer, a.Mask, b.Mask = 2, 2, 1, 1
	for range 120 {
		a.Velocity[0] = 3
		fall(&a)
		step(t, s, &a, &b)
	}
	if a.Position[0] < b.Position[0]+1 {
		t.Fatalf("blocked through the mask: %+v", a)
	}
}

// A character put inside a collider comes out of it, on the near side.
func TestStartInside(t *testing.T) {
	bodies(t, func(t *testing.T, at func(v2) Character) {
		s := space(t, tiles(1, -3, 0, 6)...)
		c := at(v2{.1, -.3})
		settle(t, s, &c, 1)
		if !c.OnFloor || !near(c.Position[1], 0, .02) || !near(c.Position[0], .1, 1e-4) {
			t.Fatalf("not lifted out: %+v", c)
		}
	})
}

// A capsule rests on an edge it could step onto. Without steps it slips
// off, like any round thing.
func TestCapsuleOnEdge(t *testing.T) {
	for _, steps := range []bool{true, false} {
		s := space(t, rect(1, -3, 0, 0, 1), rect(2, -3, -2, 3, -1))
		c := tall(v2{.25, 1.2})
		if !steps {
			c.StepHeight = 0
		}
		c.Position[0] = -1
		settle(t, s, &c, 10)
		for c.Position[0] < .24 {
			c.Velocity[0] = 1
			fall(&c)
			step(t, s, &c)
		}
		settle(t, s, &c, 90)
		if !c.OnFloor || (c.Floor == id(1)) != steps {
			t.Fatalf("steps %v: %+v", steps, c)
		}
		rest := c.Position
		settle(t, s, &c, 90)
		if !nearV(c.Position, rest, 1e-4) {
			t.Fatalf("steps %v: moves from %v to %v", steps, rest, c.Position)
		}
	}
}
