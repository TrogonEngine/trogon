package flat

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
)

// mess is a scene with all kinds of bodies, joints, colliders and
// characters, put together in the order that r shuffles.
type mess struct {
	s     *Space
	chars []Character
	trace []byte
}

func newMess(t testing.TB, r *rand.Rand) *mess {
	gen := rand.New(rand.NewPCG(5, 6)) // the same scene every time
	around := func(x, y float32) v2 { return v2{(gen.Float32()*2 - 1) * x, gen.Float32()*y + .7} }
	cs := append(tiles(1, -20, 0, 40), rect(50, -21, 0, -20, 40), rect(51, 20, 0, 21, 40),
		rect(60, -8, 1.5, -4, 1.7, oneWay), rect(61, 3, 0, 5, 4, trigger), rect(62, -2, 3, 2, 3.2, kinematic), rect(63, 8, 1, 9, 2, kinematic, trigger))
	var bs []Body
	for i := range 60 {
		b := crate(100+i, around(18, 12), shaped(randomShape(gen, 1)), turnedBy(gen.Float32()*6), going(around(6, 4)), bouncy(float32(i%3)*.3), rough(float32(i%4)*.3))
		b.Density = 20 + gen.Float32()*200
		b.FixedRotation = i%11 == 0
		b.Layer = 1 << (i % 2)
		bs = append(bs, b)
	}
	var js []Joint
	for i := range 12 {
		j := Joint{ID: id(i + 1), Kind: JointKind(i % 3), A: bs[2*i].ID, B: bs[2*i+1].ID, AnchorA: v2{.6, 0}, AnchorB: v2{-.6, .1}, Axis: v2{1, .3},
			Length: 1.2, Frequency: float32(i%2) * 3 * float32(i%3%2), Damping: .3, Limits: i%4 == 0, Lower: 0, Upper: 1, Motor: i%3 != 1 && i%5 == 0, MotorSpeed: 2, MotorMax: 300}
		if i == 7 {
			j.B = id(62)
		}
		js = append(js, j)
	}
	chars := make([]Character, 4)
	for i := range chars {
		chars[i] = hero(v2{float32(i)*9 - 13, .1})
		if i%2 == 0 {
			chars[i] = tall(chars[i].Position)
		}
		chars[i].ID = id(1000 + i)
	}
	if r != nil {
		r.Shuffle(len(cs), func(i, j int) { cs[i], cs[j] = cs[j], cs[i] })
		r.Shuffle(len(bs), func(i, j int) { bs[i], bs[j] = bs[j], bs[i] })
		r.Shuffle(len(js), func(i, j int) { js[i], js[j] = js[j], js[i] })
		r.Shuffle(len(chars), func(i, j int) { chars[i], chars[j] = chars[j], chars[i] })
	}
	m := &mess{s: yard(t, cs, bs...), chars: chars}
	tie(t, m.s, js...)
	return m
}

func (m *mess) input(t testing.TB, k int) {
	if k < 400 {
		a := float64(k) * .02
		move(t, m.s, 62, v2{float32(math.Sin(a)) * 3, 3.1 + float32(math.Cos(a))}, float32(math.Sin(a))*.2)
		move(t, m.s, 63, v2{8.5 - float32(k%100)*.1, 1.5}, 0)
	}
	for i := range m.chars {
		c := &m.chars[i]
		n := int(c.ID[15])
		if c.Velocity[0] = 0; k < 400 {
			c.Velocity[0] = float32((k/40+n)%3-1) * 5
			if c.OnFloor && (k+n)%50 == 0 {
				c.Velocity[1] = 8
			}
		}
		fall(c)
	}
	if n := 111 + k%40; k%37 == 0 && k < 400 {
		if err := m.s.ApplyImpulseAt(id(n), v2{50, 300}, get(t, m.s, n).Position.Add(v2{.1, 0})); err != nil {
			t.Fatal(err)
		}
	}
}

func (m *mess) run(t testing.TB, from, to int) {
	for k := from; k < to; k++ {
		m.input(t, k)
		if k == 150 {
			m.s.Remove(id(110))
			m.s.Remove(id(60))
		}
		if err := m.s.Step(dt, m.chars); err != nil {
			t.Fatal(err)
		}
		for _, b := range m.s.Bodies(nil) {
			for _, v := range []float32{b.Position[0], b.Position[1], b.Rotation, b.Velocity[0], b.Velocity[1], b.AngularVelocity} {
				m.trace = binary.LittleEndian.AppendUint32(m.trace, math.Float32bits(v))
			}
			m.trace = fmt.Append(m.trace, b.Sleeping)
		}
		sorted := slices.Clone(m.chars)
		slices.SortFunc(sorted, func(a, b Character) int { return a.ID.Compare(b.ID) })
		m.trace = fmt.Append(m.trace, sorted, m.s.Events(), m.s.Contacts(), m.s.Crushed())
		for i := range 12 {
			if _, st, ok := m.s.Joint(id(i + 1)); ok {
				m.trace = fmt.Append(m.trace, st)
			}
		}
	}
}

func TestBodiesReplay(t *testing.T) {
	want := newMess(t, nil)
	want.run(t, 0, 500)
	for seed := range uint64(4) {
		var r *rand.Rand
		if seed > 0 {
			r = rand.New(rand.NewPCG(seed, 9))
		}
		m := newMess(t, r)
		m.run(t, 0, 500)
		if !bytes.Equal(want.trace, m.trace) {
			t.Fatalf("seed %d: the replay differs", seed)
		}
	}
	asleep := 0
	for _, b := range want.s.Bodies(nil) {
		if b.Sleeping {
			asleep++
		}
	}
	if asleep == 0 {
		t.Error("nothing sleeps at the end")
	}
}

// A clone, taken at any time, goes the same way, without disturbing the
// space it was taken from.
func TestCloneWithBodies(t *testing.T) {
	for _, at := range []int{0, 1, 90, 150, 470} {
		a := newMess(t, nil)
		a.run(t, 0, at)
		if at > 0 {
			if err := a.s.ApplyForce(id(120), v2{900, 0}); err != nil { // not yet used
				t.Fatal(err)
			}
		}
		b := &mess{s: a.s.Clone(), chars: slices.Clone(a.chars)}
		a.trace = nil
		a.run(t, at, at+120)
		b.run(t, at, at+120)
		if !bytes.Equal(a.trace, b.trace) {
			t.Fatalf("the clone taken at %d went another way", at)
		}
	}
}

func TestBodiesAllocateNothing(t *testing.T) {
	m := newMess(t, nil)
	m.run(t, 0, 300)
	k := 0
	if n := testing.AllocsPerRun(300, func() {
		m.input(t, k%400)
		if err := m.s.Step(dt, m.chars); err != nil {
			t.Fatal(err)
		}
		k++
	}); n != 0 {
		t.Fatalf("%v allocations per step", n)
	}
}

// fuzzBodies throws bodies of all kinds into a closed room with moving
// colliders and characters, at up to 3 km/s, with random orders in between,
// and checks that all stay in it and nothing comes out that is not a
// number.
func fuzzBodies(t *testing.T, seed uint64, steps int) {
	r := rand.New(rand.NewPCG(seed, 2))
	around := func(d float32) v2 { return v2{(r.Float32()*2 - 1) * d, (r.Float32()*2 - 1) * d} }
	s := yard(t, []Collider{rect(1, -11, -11, 11, -10), rect(2, -11, 10, 11, 11), rect(3, -11, -11, -10, 11), rect(4, 10, -11, 11, 11)})
	for i := range 12 {
		c := with(10+i, randomShape(r, 2), around(8), rotated(r.Float32()*6))
		c.Motion, c.OneWay, c.Trigger = Motion(i/2%2), i%5 == 1, i%5 == 2
		if err := s.Add(c); err != nil {
			t.Fatal(err)
		}
	}
	fast := []float32{5, 60, 3000}[r.IntN(3)]
	for i := range 25 {
		b := crate(100+i, around(9), shaped(randomShape(r, 1)), turnedBy(r.Float32()*6), going(around(fast)), bouncy(r.Float32()), rough(r.Float32()*2))
		b.Density = float32(math.Pow(10, float64(r.Float32()*4)))
		b.AngularVelocity = around(50)[0]
		b.FixedRotation = r.IntN(6) == 0
		if err := s.AddBody(b); err != nil {
			t.Fatal(err)
		}
	}
	for i := range 8 {
		j := Joint{ID: id(i + 1), Kind: JointKind(r.IntN(3)), A: id(100 + i), B: id(101 + r.IntN(20) + i%4), AnchorA: around(.5), AnchorB: around(.5), Axis: v2{1, r.Float32()},
			Length: r.Float32() + .1, Limits: r.IntN(2) == 0, Upper: r.Float32() * 2, Collide: r.IntN(2) == 0}
		if j.Kind != Distance {
			j.Motor, j.MotorSpeed, j.MotorMax = r.IntN(2) == 0, around(20)[0], r.Float32()*1e4
		}
		if j.A != j.B {
			tie(t, s, j)
		}
	}
	chars := make([]Character, 0, 2)
	for i := range 2 {
		c := tall(v2{})
		c.ID = id(201 + i)
		for try := 0; try < 200 && !free(s, chars, c); try++ {
			c.Position = around(8)
		}
		if free(s, chars, c) {
			chars = append(chars, c)
		}
	}
	for k := range steps {
		for i := range chars {
			if k%20 == 0 {
				chars[i].Velocity = around(8)
			}
			fall(&chars[i])
		}
		for i := range 12 {
			if c, _ := s.Collider(id(10 + i)); c.Motion == Kinematic && r.IntN(3) == 0 {
				if to := c.Position.Add(around(.2)); to.Len() < 8 {
					move(t, s, 10+i, to, c.Rotation+around(.1)[0])
				}
			}
		}
		n := 100 + r.IntN(25)
		if b, ok := s.Body(id(n)); ok {
			var err error
			switch r.IntN(30) {
			case 0:
				err = s.ApplyImpulseAt(b.ID, around(1e4), b.Position.Add(around(.3)))
			case 1:
				err = s.ApplyForce(b.ID, around(1e6))
			case 2:
				b.Shape = randomShape(r, 1)
				err = s.SetBody(b)
			case 3:
				s.Remove(b.ID)
			case 4:
				s.RemoveJoint(id(1 + r.IntN(8)))
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := s.Step(dt, chars); err != nil {
			t.Fatal(err)
		}
		for _, b := range s.Bodies(nil) {
			bad := b.Position != b.Position || b.Velocity != b.Velocity || b.Rotation != b.Rotation || b.AngularVelocity != b.AngularVelocity
			if far := max(abs(b.Position[0]), abs(b.Position[1])); bad || far > 10.7 {
				t.Fatalf("seed %d step %d: left the room: %+v", seed, k, b)
			}
		}
		for _, c := range chars {
			if c.Position != c.Position || max(abs(c.Position[0]), abs(c.Position[1])) > 10 {
				t.Fatalf("seed %d step %d: left the room: %+v", seed, k, c)
			}
		}
		for _, e := range s.Contacts() {
			if !(e.Impulse >= 0) || e.Normal != e.Normal || e.Point != e.Point {
				t.Fatalf("seed %d step %d: %+v", seed, k, e)
			}
		}
	}
}

func FuzzBodies(f *testing.F) {
	for seed := range uint64(40) {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, seed uint64) { fuzzBodies(t, seed, 150) })
}

// A body at the end of the world, or thrown out of it, stays a number and
// hurts nothing.
func TestEndOfTheWorld(t *testing.T) {
	s := yard(t, floor(), crate(1, v2{maxCoord, 0}, going(v2{maxCoord, 0})), crate(2, v2{0, .5}))
	for range 10 {
		if err := s.ApplyForce(id(1), v2{1e12, -1e12}); err != nil {
			t.Fatal(err)
		}
		step(t, s)
	}
	if b := get(t, s, 1); !inRange(b.Position) || !inRange(b.Velocity) {
		t.Errorf("at %v with %v", b.Position, b.Velocity)
	}
	if b := get(t, s, 2); !near(b.Position[1], .5, .01) {
		t.Errorf("the other one: %v", b.Position)
	}
	for _, d := range []float32{1e-6, 1, 3600} { // any step, if not a good one
		if err := s.Step(d, nil); err != nil {
			t.Fatal(err)
		}
		if b := get(t, s, 2); !inRange(b.Position) || !inRange(b.Velocity) {
			t.Errorf("a step of %v s: %+v", d, b)
		}
	}
}

// Numbers that run away inside the solver end with the step: what they
// reached stands still for it, and goes on from there.
func TestSolverRecovers(t *testing.T) {
	s := yard(t, floor(), crate(1, v2{0, .5}), crate(2, v2{0, 1.5}), crate(3, v2{5, .5}, shaped(Circle(.5))))
	tie(t, s, Joint{ID: id(1), Kind: Pin, A: id(3), B: id(9000), AnchorB: v2{5, 1}, Motor: true, MotorSpeed: 1, MotorMax: 1e6})
	run(t, s, 5)
	s.dyn.cache[0].pts[0].normal = math.Inf(1)
	s.dyn.joints[0].point[0] = math.NaN()
	for range 90 {
		step(t, s)
		for _, b := range s.Bodies(nil) {
			if !inRange(b.Position) || !inRange(b.Velocity) || b.AngularVelocity != b.AngularVelocity {
				t.Fatalf("lost: %+v", b)
			}
		}
		if _, st, _ := s.Joint(id(1)); st.Speed != st.Speed || !inRange(st.Force) {
			t.Fatalf("lost: %+v", st)
		}
	}
	if b := get(t, s, 2); !nearV(b.Position, v2{0, 1.5}, .03) {
		t.Errorf("the stack fell: %v", b.Position)
	}
	if _, st, _ := s.Joint(id(1)); !near(st.Speed, 1, .01) {
		t.Errorf("the wheel stopped: %+v", st)
	}
}
