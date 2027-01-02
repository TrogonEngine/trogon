package flat

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
)

func events(s *Space) string {
	var b bytes.Buffer
	for _, e := range s.Events() {
		fmt.Fprintf(&b, "%d-%d %s;", e.Trigger[15], e.Other[15], e.Phase)
	}
	return b.String()
}

func TestTriggers(t *testing.T) {
	s := space(t, rect(9, 1, 0, 2, 1, trigger), rect(8, 1.5, 0, 2, 1, trigger), rect(7, 1, 0, 2, 1, trigger, func(c *Collider) { c.Mask = 2 }),
		rect(2, -3, 0, -2, .5, kinematic), rect(3, 1, 0, 2, 1))
	c := hero(v2{0, 0})
	c.ID, c.TopDown, c.Mask = id(5), true, 0
	at := func(x float32, want string) {
		t.Helper()
		c.Position[0] = x
		step(t, s, &c)
		if got := events(s); got != want {
			t.Errorf("at %v: %q, want %q", x, got, want)
		}
	}
	at(0, "")
	at(.7, "") // touching
	at(.8, "9-5 enter;")
	at(1.5, "8-5 enter;9-5 stay;")
	at(1.5, "8-5 stay;9-5 stay;")
	move(t, s, 2, v2{1.1, .25}, 0) // a platform counts too
	at(1.5, "8-2 enter;8-5 stay;9-2 enter;9-5 stay;")
	at(2.1, "8-2 stay;8-5 stay;9-2 stay;9-5 stay;")
	at(4, "8-2 stay;8-5 exit;9-2 stay;9-5 exit;")
	s.Remove(id(9))
	at(4, "8-2 stay;9-2 exit;")
	s.Remove(id(2))
	at(4, "8-2 exit;")
	at(1.8, "8-5 enter;")
	step(t, s) // the character left the space
	if got := events(s); got != "8-5 exit;" {
		t.Errorf("after the character left: %q", got)
	}
	step(t, s)
	if got := events(s); got != "" {
		t.Errorf("then: %q", got)
	}
}

// What crosses a trigger within one step is reported.
func TestFastTriggers(t *testing.T) {
	s := space(t, rect(9, 10, -1, 10.1, 3, trigger, kinematic), rect(8, 10, 50, 10.1, 60, trigger))
	c := hero(v2{0, 0})
	c.ID, c.TopDown = id(5), true
	run := func(want string) {
		t.Helper()
		step(t, s, &c)
		if got := events(s); got != want {
			t.Errorf("at %v: %q, want %q", c.Position, got, want)
		}
	}
	run("")
	c.Velocity[0] = 1200
	run("9-5 enter;")
	c.Velocity[0] = 0
	run("9-5 exit;")
	move(t, s, 9, v2{30, 1}, 0) // it passes over the character, at rest at 20
	run("9-5 enter;")
	run("9-5 exit;")
	move(t, s, 9, v2{60, 1}, 0)
	c.Velocity[0] = 1800 // the two go together
	run("")
	c.Position, c.Velocity = v2{10, 0}, v2{} // put there, not moved there
	run("")
}

// Two that are both on their way meet as well, though neither is where the
// other went.
func TestCrossingTriggers(t *testing.T) {
	for _, kind := range []string{"body", "character", "collider"} {
		for k := range 50 {
			const v = 100
			from := float32(k)/50*v/60 - 2
			s := space(t, with(1, Circle(.1), v2{0, from}, trigger, kinematic))
			var chars []*Character
			switch kind {
			case "body":
				if err := s.AddBody(crate(2, v2{from, 0}, shaped(Circle(.1)), going(v2{v, 0}), undamped)); err != nil {
					t.Fatal(err)
				}
			case "character":
				c := hero(v2{from, 0})
				c.ID, c.TopDown, c.Shape, c.Velocity = id(2), true, Circle(.1), v2{v, 0}
				chars = append(chars, &c)
			case "collider":
				if err := s.Add(with(2, Circle(.1), v2{from, 0}, kinematic)); err != nil {
					t.Fatal(err)
				}
			}
			got := ""
			for i := range 4 {
				at := from + float32(i+1)*v/60
				move(t, s, 1, v2{0, at}, 0)
				if kind == "collider" {
					move(t, s, 2, v2{at, 0}, 0)
				}
				step(t, s, chars...)
				got += events(s)
			}
			if got != "1-2 enter;1-2 exit;" {
				t.Errorf("%s from %v: %q", kind, from, got)
			}
		}
	}
}

// route is map2d's route with this package: run right and jump on landing
// until the goal.
func route(t testing.TB, s *Space, c *Character) (ticks int, reached bool) {
	for k := range 300 {
		c.Velocity[0] = 4
		if c.OnFloor {
			c.Velocity[1] = 8
		}
		fall(c)
		step(t, s, c)
		for _, e := range s.Events() {
			if e.Trigger == id(99) && e.Phase == physics.TriggerEnter {
				return k + 1, true
			}
		}
	}
	return 300, false
}

func TestRoute(t *testing.T) {
	for wall, want := range map[float32]bool{1.2: true, 3: false} {
		s := space(t, append(tiles(1, -2, 0, 14), rect(50, 4, 0, 5, wall), rect(99, 9, 0, 10, 2, trigger))...)
		c := hero(v2{-1, .01})
		if _, reached := route(t, s, &c); reached != want {
			t.Errorf("wall of %v: reached %v: %+v", wall, reached, c)
		}
	}
}

// scene is a level that uses everything, with its colliders added in the
// order of perm and its characters listed in that of who.
type scene struct {
	s     *Space
	chars []Character
	lifts []int // in the order they are moved
	trace []byte
}

func newScene(t testing.TB, r *rand.Rand) *scene {
	cs := tiles(1, -20, 0, 40)
	gen := rand.New(rand.NewPCG(3, 4)) // the same level every time
	for i := range 60 {
		c := with(100+i, randomShape(gen, 1.6), v2{gen.Float32()*40 - 20, gen.Float32()*8 + .5}, rotated(gen.Float32()*6))
		switch i % 6 {
		case 0:
			c.Motion = Kinematic
		case 1:
			c.Trigger = true
		case 2:
			c.OneWay = true
		}
		cs = append(cs, c)
	}
	chars := make([]Character, 8)
	for i := range chars {
		chars[i] = hero(v2{float32(i)*4 - 14, 10})
		if i%2 == 0 {
			chars[i] = tall(chars[i].Position)
		}
		chars[i].ID = id(1000 + i)
	}
	var lifts []int
	for i := 0; i < 60; i += 6 {
		lifts = append(lifts, i)
	}
	if r != nil {
		r.Shuffle(len(lifts), func(i, j int) { lifts[i], lifts[j] = lifts[j], lifts[i] })
		r.Shuffle(len(cs), func(i, j int) { cs[i], cs[j] = cs[j], cs[i] })
		r.Shuffle(len(chars), func(i, j int) { chars[i], chars[j] = chars[j], chars[i] })
	}
	return &scene{s: space(t, cs...), chars: chars, lifts: lifts}
}

func (sc *scene) run(t testing.TB, from, to int) {
	for k := from; k < to; k++ {
		for _, i := range sc.lifts {
			a := float64(k)*.03 + float64(i)
			c, _ := sc.s.Collider(id(100 + i))
			d := v2{float32(math.Cos(a)) * .05, float32(math.Sin(a)) * .05}
			move(t, sc.s, 100+i, c.Position.Add(d), c.Rotation+.01)
		}
		for i := range sc.chars {
			c := &sc.chars[i]
			n := int(c.ID[15])
			c.Velocity[0] = float32((k/40+n)%3-1) * 5
			if c.OnFloor && (k+n)%50 == 0 {
				c.Velocity[1] = 8
			}
			c.DropThrough = (k+n)%70 == 0
			fall(c)
		}
		if err := sc.s.Step(dt, sc.chars); err != nil {
			t.Fatal(err)
		}
		sorted := slices.Clone(sc.chars)
		slices.SortFunc(sorted, func(a, b Character) int { return a.ID.Compare(b.ID) })
		for _, c := range sorted {
			for _, v := range []v2{c.Position, c.Velocity, c.FloorNormal, c.WallNormal, c.FloorVelocity} {
				sc.trace = binary.LittleEndian.AppendUint32(sc.trace, math.Float32bits(v[0]))
				sc.trace = binary.LittleEndian.AppendUint32(sc.trace, math.Float32bits(v[1]))
			}
			sc.trace = append(sc.trace, c.Floor[:]...)
		}
		sc.trace = fmt.Append(sc.trace, sc.s.Events(), sc.s.Crushed())
		if h, ok := sc.s.Cast(Circle(.2), sorted[0].Position, 0, v2{1, .1}, 30, 1); ok {
			sc.trace = fmt.Append(sc.trace, h)
		}
	}
}

func TestReplayAndInsertionOrder(t *testing.T) {
	want := newScene(t, nil)
	want.run(t, 0, 400)
	again := newScene(t, nil)
	again.run(t, 0, 400)
	if !bytes.Equal(want.trace, again.trace) {
		t.Fatal("a replay differs")
	}
	for seed := range uint64(6) {
		sc := newScene(t, rand.New(rand.NewPCG(seed, 9)))
		sc.run(t, 0, 400)
		if !bytes.Equal(want.trace, sc.trace) {
			t.Fatalf("seed %d: the order of insertion changes the result", seed)
		}
	}
}

// Nor does the order in which colliders are moved, in a crowd of them.
func TestMoveOrder(t *testing.T) {
	run := func(reverse bool) []v2 {
		r := rand.New(rand.NewPCG(7, 8))
		s := &Space{}
		around := func(d float32) v2 { return v2{(r.Float32()*2 - 1) * d, (r.Float32()*2 - 1) * d} }
		order := make([]int, 12)
		to := make([]v2, 12)
		for i := range order {
			order[i], to[i] = i, around(4)
			if err := s.Add(with(i+1, randomShape(r, 2), to[i], kinematic)); err != nil {
				t.Fatal(err)
			}
		}
		if reverse {
			slices.Reverse(order)
		}
		c := hero(v2{0, 0})
		c.TopDown = true
		var out []v2
		for range 600 {
			for i := range to {
				if to[i] = to[i].Add(around(.3)); to[i].Len() > 5 {
					to[i] = to[i].Mul(.9)
				}
			}
			for _, i := range order {
				move(t, s, i+1, to[i], 0)
			}
			c.Velocity = c.Position.Mul(-3)
			step(t, s, &c)
			out = append(out, c.Position)
		}
		return out
	}
	if !slices.Equal(run(false), run(true)) {
		t.Fatal("the order of the moves changes the result")
	}
}

func TestClone(t *testing.T) {
	a := newScene(t, nil)
	a.run(t, 0, 100)
	b := &scene{s: a.s.Clone(), chars: slices.Clone(a.chars), lifts: a.lifts}
	a.trace = nil
	a.run(t, 100, 300) // must not disturb the clone
	b.run(t, 100, 300)
	if !bytes.Equal(a.trace, b.trace) {
		t.Fatal("the clone went another way")
	}
}

func TestStepAllocatesNothing(t *testing.T) {
	sc := newScene(t, nil)
	sc.run(t, 0, 300)
	k := 0
	if n := testing.AllocsPerRun(300, func() {
		k++
		for i := 0; i < 60; i += 6 {
			c, _ := sc.s.Collider(id(100 + i))
			d := float32(k%20-10) * .01
			if err := sc.s.Move(c.ID, c.Position.Add(v2{d, -d}), c.Rotation+.01); err != nil {
				t.Fatal(err)
			}
		}
		for i := range sc.chars {
			c := &sc.chars[i]
			c.Velocity[0] = float32(i%3-1) * 5
			fall(c)
		}
		if err := sc.s.Step(dt, sc.chars); err != nil {
			t.Fatal(err)
		}
	}); n != 0 {
		t.Fatalf("%v allocations per step", n)
	}
}
