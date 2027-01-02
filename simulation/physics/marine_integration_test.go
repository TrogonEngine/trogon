package physics_test

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	"github.com/trogonengine/trogon/simulation/physics/marine"
	"github.com/trogonengine/trogon/simulation/physics/rigid"
)

func TestRigidHullAndRipples(t *testing.T) {
	sc := newScene(t)
	e := sc.body(1, vec3{0, 0, 0}, ident(), box(vec3{.9, .3, 1.8}), func(b *physics.RigidBody) { b.Mass = 200 })
	h := marine.Hull{
		Keel: vec3{0, -.4, 0}, Rudder: vec3{0, -.4, 1.5}, Density: 1000, FloatDrag: 50,
		ForwardDrag: 20, KeelDrag: 80, RudderDrag: 110,
	}
	for _, x := range []float32{-.7, .7} {
		for _, z := range []float32{-1.4, 1.4} {
			h.Floats = append(h.Floats, rigid.Pontoon{Center: vec3{x, 0, z}, Height: .6, Volume: .1})
		}
	}
	grid, err := marine.NewRippleGrid(41, 41, -20, -20, 0, 1, 4, 1)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 240 {
		b, err := rigid.Read(sc.s, e)
		if err != nil {
			t.Fatal(err)
		}
		p := b.Transform.Position
		v := b.Motion.LinearVelocity
		// A synthetic triangular panel advances with the hull, so the
		// pressure drops as the hull approaches the wind speed.
		panel := []vec3{p.Add(vec3{-1, 0, 0}), p.Add(vec3{1, 0, 0}), p.Add(vec3{0, 3, 0})}
		prev := make([]vec3, len(panel))
		for k := range panel {
			prev[k] = panel[k].Sub(v.Mul(dt))
		}
		sail := marine.SailLoad(panel, prev, [][3]int{{0, 1, 2}}, vec3{0, 0, -10}, p, dt, 1)
		steer := float32(0)
		if i > 100 {
			steer = .45
		}
		if err := h.Apply(sc.sp, b, sail, steer, vec3{}, grid.HeightAt, grid.Displace); err != nil {
			t.Fatal(err)
		}
		if err := grid.Step(dt); err != nil {
			t.Fatal(err)
		}
		sc.tick(1)
	}
	if p := sc.pos(e); !(p[2] < -3 && p[1] > -.08 && p[1] < .08 && sc.rigid(e).AngularVelocity[1] < -.01) {
		t.Fatal("sail, flotation or yaw", p, sc.rigid(e))
	}
	if a, ok := grid.HeightAt(0, -3); !ok || a == 0 {
		t.Fatal("no wake")
	}
}
