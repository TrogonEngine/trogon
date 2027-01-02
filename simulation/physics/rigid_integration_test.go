package physics_test

import (
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/simulation/physics/rigid"
)

func TestRigidPontoons(t *testing.T) {
	sc := newScene(t)
	e := sc.body(1, vec3{0, .4, 0}, ident(), box(vec3{.5, .2, .5}), func(b *physics.RigidBody) { b.Mass = 200 })
	var floats []rigid.Pontoon
	for _, x := range []float32{-.4, .4} {
		for _, z := range []float32{-.4, .4} {
			floats = append(floats, rigid.Pontoon{Center: vec3{x, 0, z}, Height: .4, Volume: .1})
		}
	}
	for range 360 {
		body, err := rigid.Read(sc.s, e)
		if err != nil {
			t.Fatal(err)
		}
		if err := body.Float(sc.sp, floats, func(x, z float32) (float32, bool) { return 0, true }, vec3{.25, 0, 0}, 1000, 290); err != nil {
			t.Fatal(err)
		}
		sc.tick(1)
	}
	if p := sc.pos(e); !near(p[1], 0, .02) || p[0] < 1 {
		t.Fatal("did not settle at half immersion and drift", p)
	}
}

func TestVehicleSuspensionAndBrake(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	chassis := box(vec3{.85, .2, 1.5})
	chassis.Layer = 2
	e := sc.body(1, vec3{0, .8, 0}, ident(), chassis, func(b *physics.RigidBody) { b.Mass = 920 })
	var wheels []rigid.Wheel
	for _, x := range []float32{-.75, .75} {
		for _, z := range []float32{-1.1, 1.1} {
			wheels = append(wheels, rigid.Wheel{Mount: vec3{x, 0, z}, Radius: .31, Travel: .44, Spring: 26000, Damper: 3500, Grip: .93, Powered: true, Steer: z < 0})
		}
	}
	contacts := make([]rigid.WheelContact, 4)
	var speed float32
	for n := range 360 {
		b, err := rigid.Read(sc.s, e)
		if err != nil {
			t.Fatal(err)
		}
		controls := rigid.Controls{Drive: 870}
		if n >= 180 {
			controls = rigid.Controls{Brake: 1400}
		}
		if err := b.Drive(sc.sp, wheels, controls, 1, dt, contacts); err != nil {
			t.Fatal(err)
		}
		if n == 0 && contacts[0].Grounded {
			t.Fatal("airborne wheel applied force")
		}
		if n == 179 {
			speed = b.Motion.LinearVelocity.Len()
		}
		sc.tick(1)
	}
	if p := sc.pos(e); speed < 7 || p[2] > -10 || !near(p[1], .663, .03) || sc.rigid(e).LinearVelocity.Len() > .3 {
		t.Fatal("failed drive or braking", p, speed, sc.rigid(e).LinearVelocity)
	}
}

func TestImpactBreakBox(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	crate := sc.body(1, vec3{0, 3, 0}, ident(), box(vec3{.6, .4, .4}), func(b *physics.RigidBody) { b.Mass = 9 })
	ids := []uuid.UUID{id(2), id(3), id(4)}
	for range 100 {
		sc.tick(1)
		if len(sc.sp.Contacts()) == 0 {
			continue
		}
		if ok, err := rigid.BreakBox(sc.s, crate, sc.sp.Contacts(), 1e6, 0, ids); err != nil || ok {
			t.Fatal("broke below threshold", err)
		}
		if ok, err := rigid.BreakBox(sc.s, crate, sc.sp.Contacts(), 4, 0, []uuid.UUID{id(2), id(2)}); err == nil || ok {
			t.Fatal("accepted duplicate parts")
		}
		if ok, err := rigid.BreakBox(sc.s, crate, sc.sp.Contacts(), 4, 0, ids); err != nil || !ok {
			t.Fatal(err)
		}
		if _, ok := sc.s.Lookup(id(1)); ok {
			t.Fatal("original box survived")
		}
		sc.tick(90)
		var total float32
		for _, key := range ids {
			e, ok := sc.s.Lookup(key)
			if !ok || sc.pos(e)[1] < .18 {
				t.Fatal("fragment lost", key)
			}
			total += sc.rigid(e).Mass
		}
		if total != 9 {
			t.Fatal("mass loss", total)
		}
		return
	}
	t.Fatal("no impact")
}
