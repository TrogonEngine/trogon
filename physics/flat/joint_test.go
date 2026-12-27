package flat

import (
	"math"
	"strings"
	"testing"
	"uuid"
)

func tie(t testing.TB, s *Space, js ...Joint) {
	t.Helper()
	for _, j := range js {
		if err := s.AddJoint(j); err != nil {
			t.Fatal(err)
		}
	}
}

func state(t testing.TB, s *Space, n int) JointState {
	t.Helper()
	_, st, ok := s.Joint(id(n))
	if !ok {
		t.Fatalf("no joint %d", n)
	}
	return st
}

// TestPendulum compares periods with 2π√(I/mgl), on a pin and on a rod that
// leaves the ball free to not turn.
func TestPendulum(t *testing.T) {
	const l, r, swing = 1.0, .2, .1
	for name, c := range map[string]struct {
		j Joint
		i float64
	}{
		"pin": {Joint{ID: id(1), Kind: Pin, A: id(1), AnchorA: v2{0, l}}, l*l + r*r/2},
		"rod": {Joint{ID: id(1), Kind: Distance, A: id(1), Length: l}, l * l},
	} {
		sin, cos := math.Sincos(swing)
		s := yard(t, nil, crate(1, v2{float32(l * sin), float32(-l * cos)}, shaped(Circle(r)), turnedBy(swing), undamped, weighing(3)))
		tie(t, s, c.j)
		want := 2 * math.Pi * math.Sqrt(c.i/(g0*l)) * (1 + swing*swing/16)
		// Ten periods, from the times at which it passes the middle.
		var first, last float64
		passes := 0
		x := get(t, s, 1).Position[0]
		for k := 1; passes < 21; k++ {
			if k > 3000 {
				t.Fatalf("%s: swings no more: %v", name, get(t, s, 1))
			}
			step(t, s)
			b := get(t, s, 1)
			if (x > 0) != (b.Position[0] > 0) {
				at := (float64(k) - float64(b.Position[0]/(b.Position[0]-x))) / 60
				if passes == 0 {
					first = at
				}
				last = at
				passes++
			}
			x = b.Position[0]
			if d := b.Position.Len(); !near(d, l, .003) {
				t.Fatalf("%s: %v from the pin", name, d)
			}
		}
		if got := (last - first) / 10; math.Abs(got-want) > .005*want {
			t.Errorf("%s: period %v, want %v", name, got, want)
		}
		// Hardly any of the swing is lost in ten periods.
		top := float32(0)
		for range 130 {
			step(t, s)
			top = max(top, get(t, s, 1).Position[0])
		}
		if top < .9*swing*l || top > 1.02*swing*l {
			t.Errorf("%s: swings to %v, from %v", name, top, swing*l)
		}
	}
}

// A pin's limits hold against gravity, and its state says with what torque.
func TestPinLimits(t *testing.T) {
	s := yard(t, nil, crate(1, v2{1, 0}, shaped(Box(v2{1, .1})), weighing(2)))
	tie(t, s, Joint{ID: id(1), Kind: Pin, A: id(1), AnchorA: v2{-1, 0}, Limits: true, Lower: -.5, Upper: .3})
	run(t, s, 300)
	st := state(t, s, 1)
	if b := get(t, s, 1); !near(b.Rotation, -.5, .005) || !near(st.Position, -.5, .005) || !b.Sleeping {
		t.Errorf("hangs at %v, %+v", b.Rotation, st)
	}
	if want := float32(2 * g0 * math.Cos(.5)); !near(st.Torque, want, .03*want) || !nearV(st.Force, v2{0, 2 * g0}, .4) {
		t.Errorf("held with %+v, want %v N·m and %v N", st, want, 2*g0)
	}
	if err := s.SetGravity(v2{0, g0}); err != nil {
		t.Fatal(err)
	}
	run(t, s, 300)
	if b := get(t, s, 1); !near(b.Rotation, .3, .005) {
		t.Errorf("the other way at %v", b.Rotation)
	}
}

// A motor brings a wheel to its speed at torque over inertia, and no
// faster; its angle winds up over turns.
func TestPinMotor(t *testing.T) {
	s := space(t)
	if err := s.AddBody(crate(1, v2{0, 0}, shaped(Circle(1)), weighing(2), undamped)); err != nil {
		t.Fatal(err)
	}
	j := Joint{ID: id(1), Kind: Pin, A: id(1), Motor: true, MotorSpeed: 10, MotorMax: 5} // inertia 1
	tie(t, s, j)
	run(t, s, 60)
	if st := state(t, s, 1); !near(st.Speed, 5, .01) || !near(st.Torque, 5, .01) || !near(st.Position, 2.5, .03) {
		t.Errorf("after 1 s at 5 rad/s²: %+v", st)
	}
	run(t, s, 120)
	if st := state(t, s, 1); !near(st.Speed, 10, 1e-3) || !near(st.Torque, 0, .01) || !near(st.Position, 20, .1) {
		t.Errorf("at full speed: %+v", st)
	}
	// Its speed as a brake.
	j.MotorSpeed = 0
	if err := s.SetJoint(j); err != nil {
		t.Fatal(err)
	}
	run(t, s, 150)
	if st := state(t, s, 1); !near(st.Speed, 0, 1e-3) || !near(st.Position, 30, .2) {
		t.Errorf("braked: %+v", st)
	}
}

func TestRope(t *testing.T) {
	s := yard(t, nil, crate(1, v2{0, -1}, weighing(5)))
	tie(t, s, Joint{ID: id(1), Kind: Distance, A: id(1), Limits: true, Upper: 3})
	run(t, s, 30)
	if st := state(t, s, 1); !near(st.Position, 1+g0/8, .05) || st.Force != (v2{}) {
		t.Errorf("slack: %+v", st)
	}
	run(t, s, 300)
	if st := state(t, s, 1); !near(st.Position, 3, .005) || !nearV(st.Force, v2{0, 5 * g0}, .5) {
		t.Errorf("taut: %+v", st)
	}
}

// A rod or a spring that is made a rope lets go of what it held.
func TestRodToRope(t *testing.T) {
	for _, hz := range []float32{0, 3} {
		s := yard(t, nil, crate(1, v2{0, -2}))
		j := Joint{ID: id(1), Kind: Distance, A: id(1), Length: 2, Frequency: hz, Damping: 1}
		tie(t, s, j)
		run(t, s, 60)
		j.Frequency, j.Limits, j.Upper = 0, true, 5
		if err := s.SetJoint(j); err != nil {
			t.Fatal(err)
		}
		run(t, s, 240)
		if b := get(t, s, 1); !near(b.Position[1], -5, .02) {
			t.Errorf("from %v Hz: at %v, sleeping %v", hz, b.Position, b.Sleeping)
		}
	}
}

// A spring swings at its frequency and hangs through by g/ω².
func TestSpring(t *testing.T) {
	s := yard(t, nil, crate(1, v2{0, -2}, weighing(5), undamped, func(b *Body) { b.CanSleep = false }))
	tie(t, s, Joint{ID: id(1), Kind: Distance, A: id(1), Length: 2, Frequency: 2, Damping: 0})
	sag := g0 / math.Pow(2*math.Pi*2, 2)
	low, at := float32(0), 0
	for k := range 30 { // it is lowest after half a period
		step(t, s)
		if y := get(t, s, 1).Position[1]; y < low {
			low, at = y, k+1
		}
	}
	if !near(low, float32(-2-2*sag), .012) || at < 14 || at > 16 {
		t.Errorf("lowest at %v after %d ticks, want %v after 15", low, at, -2-2*sag)
	}
	j, _, _ := s.Joint(id(1))
	j.Damping = 1
	if err := s.SetJoint(j); err != nil {
		t.Fatal(err)
	}
	run(t, s, 300)
	if y := get(t, s, 1).Position[1]; !near(y, float32(-2-sag), .001) {
		t.Errorf("hangs at %v, want %v", y, -2-sag)
	}
}

// A slider keeps to its axis without turning, stops at its limits, and is
// driven with a limited force.
func TestSlider(t *testing.T) {
	s := yard(t, nil, crate(1, v2{0, 0}, weighing(10), undamped))
	j := Joint{ID: id(1), Kind: Slider, A: id(1), AnchorA: v2{.4, .4}, AnchorB: v2{.4, .4}, Axis: v2{3, -3}, Limits: true, Lower: -1, Upper: 2}
	tie(t, s, j)
	run(t, s, 30)
	half := float32(math.Sqrt(.5))
	want := float32(g0 * math.Sqrt(.5) / 8)
	if b, st := get(t, s, 1), state(t, s, 1); !near(st.Position, want, .02) || !nearV(b.Position, v2{half, -half}.Mul(st.Position), .002) || !near(b.Rotation, 0, 1e-3) {
		t.Errorf("slid to %+v, %v turned %v, want %v", st, b.Position, b.Rotation, want)
	}
	run(t, s, 200)
	if st := state(t, s, 1); !near(st.Position, 2, .005) || !nearV(st.Force, v2{0, 10 * g0}, 1) {
		t.Errorf("at its end: %+v", st)
	}
	// 10 kg on this slope weigh 69 N along it.
	for push, end := range map[float32]float32{60: 2, 80: -1} {
		j.Motor, j.MotorSpeed, j.MotorMax = true, -1, push
		if err := s.SetJoint(j); err != nil {
			t.Fatal(err)
		}
		run(t, s, 30)
		if st := state(t, s, 1); push == 80 && !near(st.Speed, -.53, .06) { // (80-69)/10 m/s² for half a second
			t.Errorf("driven: %+v", st)
		}
		run(t, s, 270)
		if st := state(t, s, 1); !near(st.Position, end, .01) {
			t.Errorf("driven with %v N to %+v, want %v", push, st, end)
		}
		if err := s.SetBody(crate(1, v2{half, -half}.Mul(2), weighing(10), undamped)); err != nil {
			t.Fatal(err)
		}
	}
}

// A chain of bodies hangs from a lift, sleeps, and follows when the lift
// goes.
func TestChainOnLift(t *testing.T) {
	link := shaped(Capsule(v2{0, -.2}, v2{0, .2}, .1))
	var bs []Body
	for i := range 8 {
		bs = append(bs, crate(i+1, v2{0, -.25 - .5*float32(i)}, link, weighing(1), func(b *Body) { b.AngularDamping = 1 }))
	}
	s := yard(t, []Collider{rect(100, -1, 0, 1, .2, kinematic)}, bs...)
	for i := range 8 {
		j := Joint{ID: id(i + 1), Kind: Pin, A: id(i + 1), AnchorA: v2{0, .25}, B: id(i), AnchorB: v2{0, -.25}}
		if i == 0 {
			j.B, j.AnchorB = id(100), v2{0, -.1}
		}
		tie(t, s, j)
	}
	run(t, s, 60)
	if b := get(t, s, 8); !b.Sleeping || !nearV(b.Position, v2{0, -3.75}, .01) {
		t.Errorf("the last link: %+v", b)
	}
	if st := state(t, s, 1); !nearV(st.Force, v2{0, 8 * g0}, .5) {
		t.Errorf("the first joint holds %+v", st)
	}
	for k := range 60 {
		move(t, s, 100, v2{0, .1 + float32(k+1)/30}, 0)
		step(t, s)
	}
	run(t, s, 60)
	if b := get(t, s, 8); !nearV(b.Position, v2{0, -1.75}, .05) {
		t.Errorf("the lift went up by 2, the last link is at %v", b.Position)
	}
	// Without a joint, what is below falls; without the lift, all.
	if !s.RemoveJoint(id(5)) || s.RemoveJoint(id(5)) {
		t.Error("RemoveJoint")
	}
	s.Remove(id(100))
	if _, _, ok := s.Joint(id(1)); ok {
		t.Error("the joint outlived the lift")
	}
	s.Remove(id(2))
	if _, _, ok := s.Joint(id(3)); ok {
		t.Error("the joint outlived its body")
	}
	run(t, s, 60)
	if b := get(t, s, 1); b.Position[1] > -2 {
		t.Errorf("hangs on nothing: %v", b.Position)
	}
}

// A body that a joint hauls in from afar is not at rest before it is there.
func TestHaulDoesNotSleep(t *testing.T) {
	for name, j := range map[string]Joint{"pin": {Kind: Pin}, "slider": {Kind: Slider, Axis: v2{0, 1}, Limits: true}, "rod": {Kind: Distance, Length: 1}} {
		j.ID, j.A = id(1), id(1)
		s := yard(t, nil, crate(1, v2{5, 0}, func(b *Body) { b.GravityScale = 0 }))
		tie(t, s, j)
		run(t, s, 600)
		if b := get(t, s, 1); !nearV(b.Position, v2{j.Length, 0}, .01) || !b.Sleeping {
			t.Errorf("%s: at %v, sleeping %v", name, b.Position, b.Sleeping)
		}
	}
}

// Nor is what a motor moves, however slow; one that is stopped is.
func TestSlowMotors(t *testing.T) {
	s := yard(t, nil, crate(1, v2{}), crate(2, v2{9, 0}), crate(3, v2{20, 0}))
	tie(t, s, Joint{ID: id(1), Kind: Slider, A: id(1), Axis: v2{0, 1}, Motor: true, MotorSpeed: .02, MotorMax: 1e5},
		Joint{ID: id(2), Kind: Pin, A: id(2), AnchorB: v2{9, 0}, Motor: true, MotorSpeed: -.05, MotorMax: 1e5},
		Joint{ID: id(3), Kind: Slider, A: id(3), AnchorB: v2{20, 0}, Axis: v2{0, 1}, Motor: true, MotorSpeed: .1, MotorMax: 1e5, Limits: true, Upper: .1})
	run(t, s, 600)
	if y := get(t, s, 1).Position[1]; !near(y, .2, .002) {
		t.Errorf("the lift is at %v", y)
	}
	if a := get(t, s, 2).Rotation; !near(a, -.5, .005) {
		t.Errorf("the hand is at %v", a)
	}
	if b := get(t, s, 3); !near(b.Position[1], .1, .01) || !b.Sleeping {
		t.Errorf("the lift at its end is at %v, sleeping %v", b.Position, b.Sleeping)
	}
}

// Joined bodies pass through each other unless told otherwise.
func TestJointCollide(t *testing.T) {
	for _, collide := range []bool{false, true} {
		s := yard(t, floor(), crate(1, v2{0, .5}), crate(2, v2{.4, 2}))
		tie(t, s, Joint{ID: id(1), Kind: Distance, A: id(2), B: id(1), Limits: true, Upper: 9, Collide: collide})
		run(t, s, 120)
		if y := get(t, s, 2).Position[1]; near(y, .5, .02) == collide {
			t.Errorf("collide %v: it ends at %v", collide, y)
		}
	}
}

func TestJointErrors(t *testing.T) {
	nan := float32(math.NaN())
	s := yard(t, append(floor(), rect(50, 0, 0, 1, 1, trigger)), crate(1, v2{0, .5}), crate(2, v2{3, .5}))
	c := hero(v2{9, .01})
	step(t, s, &c)
	good := Joint{ID: id(7), A: id(1), B: id(2), AnchorA: v2{1.5, 0}, AnchorB: v2{-1.5, 0}}
	tie(t, s, good)
	with := func(f func(j *Joint)) Joint { j := good; f(&j); return j }
	for want, j := range map[string]Joint{
		"no ID":                         with(func(j *Joint) { j.ID = uuid.UUID{} }),
		"unknown kind 3":                with(func(j *Joint) { j.Kind = 3 }),
		"to itself":                     with(func(j *Joint) { j.B = j.A }),
		"no body " + id(9000).String():  with(func(j *Joint) { j.A = id(9000) }),
		"no body or collider":           with(func(j *Joint) { j.B = id(3) }),
		"cannot hold character":         with(func(j *Joint) { j.B = c.ID }),
		"trigger":                       with(func(j *Joint) { j.B = id(50) }),
		"anchors [NaN 0]":               with(func(j *Joint) { j.AnchorA = v2{nan, 0} }),
		"axis [0 0] is not a direction": with(func(j *Joint) { j.Kind = Slider }),
		"angle":                         with(func(j *Joint) { j.Angle = nan }),
		"motor speed":                   with(func(j *Joint) { j.MotorSpeed = nan }),
		"motor maximum -1":              with(func(j *Joint) { j.MotorMax = -1 }),
		"lower limit 2 is over":         with(func(j *Joint) { j.Limits, j.Lower, j.Upper = true, 2, 1 }),
		"no motor":                      with(func(j *Joint) { j.Kind, j.Length, j.Motor = Distance, 1, true }),
		"negative distance":             with(func(j *Joint) { j.Kind, j.Limits, j.Lower = Distance, true, -1 }),
		"length 0 is under":             with(func(j *Joint) { j.Kind = Distance }),
		"length -1":                     with(func(j *Joint) { j.Kind, j.Length = Distance, -1 }),
		"only a distance joint":         with(func(j *Joint) { j.Frequency = 1 }),
		"damping":                       with(func(j *Joint) { j.Damping = nan }),
	} {
		if err := s.AddJoint(j); err == nil || !strings.HasPrefix(err.Error(), "flat: joint ") || !strings.Contains(err.Error(), want) {
			t.Errorf("add: %v, want %q", err, want)
		}
		if j.ID == good.ID {
			if err := s.SetJoint(j); err == nil || !strings.Contains(err.Error(), want) {
				t.Errorf("set: %v, want %q", err, want)
			}
		}
	}
	if err := s.AddJoint(good); err == nil || !strings.Contains(err.Error(), "the ID is taken") {
		t.Errorf("twice: %v", err)
	}
	if err := s.SetJoint(with(func(j *Joint) { j.ID = id(8) })); err == nil || !strings.Contains(err.Error(), "no joint") {
		t.Errorf("set: %v", err)
	}
	if j, _, ok := s.Joint(id(7)); !ok || j != good {
		t.Errorf("the joint changed: %+v", j)
	}
}
