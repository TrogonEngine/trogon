package physics_test

import (
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core/contracts/physics"
	"github.com/trogonengine/trogon/physics/rigid"
)

func car() rigid.Vehicle {
	v := rigid.Vehicle{Inertia: 1.1, MaxTorque: 310, BrakeTorque: 1400, Wheelbase: 2.2, MaxPower: 18000, RollingResistance: .01, DragArea: .6}
	for _, z := range []float32{-1.1, 1.1} {
		for _, x := range []float32{-.75, .75} {
			v.Wheels = append(v.Wheels, rigid.Wheel{Mount: vec3{x, 0, z}, Radius: .31, Travel: .44, Spring: 26000, Damper: 3500, Grip: .93, Powered: true, Steer: z < 0})
		}
	}
	v.Bars = []rigid.AntiRoll{{Left: 0, Right: 1, Rate: 7500}, {Left: 2, Right: 3, Rate: 7500}}
	return v
}

func TestVehicleTraction(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	chassis := box(vec3{.85, .2, 1.5})
	chassis.Layer = 2
	e := sc.body(1, vec3{0, .8, 0}, ident(), chassis, func(b *physics.RigidBody) { b.Mass = 920 })
	v := car()
	var state [4]rigid.WheelState
	var peak, lockSlip float32
	for i := range 360 {
		b, err := rigid.Read(sc.s, e)
		if err != nil {
			t.Fatal(err)
		}
		input := rigid.Pedals{Throttle: 1}
		if i >= 180 {
			input = rigid.Pedals{Brake: 1}
		}
		if err := v.Step(sc.sp, b, input, 1, dt, state[:]); err != nil {
			t.Fatal(err)
		}
		if i == 0 && (state[0].Grounded || state[0].AngularSpeed <= 0 || state[0].TireForce != (vec3{})) {
			t.Fatal("airborne wheel", state[0])
		}
		for k, w := range state {
			if !(w.TireForce.Len() <= w.Load*v.Wheels[k].Grip+.001) {
				t.Fatal("exceeded grip", w)
			}
			if i > 180 && w.AngularSpeed == 0 {
				lockSlip = max(lockSlip, mgl32.Abs(w.SlipSpeed))
			}
		}
		peak = max(peak, b.Motion.LinearVelocity.Len())
		sc.tick(1)
	}
	if speed := sc.rigid(e).LinearVelocity.Len(); !(speed < .2 && peak > 9 && lockSlip > 2) {
		t.Fatal("failed to drive, lock and brake", speed, peak, lockSlip)
	}
}

func TestVehicleSteering(t *testing.T) {
	sc := newScene(t)
	sc.floor()
	chassis := box(vec3{.85, .2, 1.5})
	chassis.Layer = 2
	e := sc.body(1, vec3{0, .67, 0}, ident(), chassis, func(b *physics.RigidBody) { b.Mass = 920 })
	v := car()
	var state [4]rigid.WheelState
	for i := range 150 {
		b, err := rigid.Read(sc.s, e)
		if err != nil {
			t.Fatal(err)
		}
		if err := v.Step(sc.sp, b, rigid.Pedals{Steer: .22, Throttle: .8}, 1, dt, state[:]); err != nil {
			t.Fatal(err)
		}
		if !(state[0].Steering > .22 && state[1].Steering < .22 && state[2].Steering == 0) {
			t.Fatal("inner and outer angles", state)
		}
		if i == 149 && !(state[0].Load < state[1].Load && b.Motion.AngularVelocity[1] > .1 && b.Transform.Position[0] < -1) {
			t.Fatal("failed turn or load transfer", state, b)
		}
		sc.tick(1)
	}
}
