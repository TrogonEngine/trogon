package physics

import "testing"

// Reuse one slot across changes to the step, gravity, damping and sleep.
// A joined body's inverse inertia changes as it turns between torque impulses.
func TestSubstepVelocityBits(t *testing.T) {
	var sp space
	d := &sp.d
	d.bodies = []body{{
		v: vec3{1, -.2, .8}, w: vec3{.7, .2, -1}, rot: quat{W: 1}, joined: true,
		invMass: .25, inertia: vec3{1, 2, 4}, invInertia: vec3{1, .5, .25},
	}}
	b := &d.bodies[0]
	f := wrench{force: vec3{3, -1, 5}, torque: vec3{.7, -4, 2}}
	d.pushed = []wrench{f}
	for tick := range 6 {
		n := float32(tick + 1)
		dt := n / 120
		h := dt / substeps
		d.gravity = vec3{n, -9.81, .3}
		b.def.GravityScale, b.def.LinearDamping, b.def.AngularDamping = n-3, .7*n, .4/n
		b.asleep, b.fixed = tick == 1, tick == 4
		d.obstacles(&sp, dt)
		d.narrow(&sp, h)
		d.solve(dt)
		got := &d.slots[0]
		if b.asleep || b.fixed {
			if got.im != 0 || got.v != (vec3{}) || got.w != (vec3{}) || got.dp != (vec3{}) {
				t.Fatalf("tick %d reused an active slot: %+v", tick, got)
			}
			continue
		}
		want := slot{v: b.v, w: b.w, dq: quat{W: 1}, im: b.invMass}
		for axis := range 3 {
			var u vec3
			u[axis] = 1
			want.inv[axis] = b.turned(u)
		}
		for range substeps {
			want.v = madd(want.v, d.gravity, float32(b.def.GravityScale*h))
			want.v = madd(want.v, f.force, float32(want.im*h))
			want.w = madd(want.w, want.turned(f.torque), h)
			want.v = scale(want.v, 1/(1+float32(b.def.LinearDamping*h)))
			want.w = scale(want.w, 1/(1+float32(b.def.AngularDamping*h)))
			want.dp = madd(want.dp, want.v, h)
			b.turn(&want, h)
			b.refresh(&want)
		}
		if !same3(got.v, want.v) || !same3(got.w, want.w) || !same3(got.dp, want.dp) {
			t.Fatalf("tick %d got %v %v %v, want %v %v %v", tick, got.v, got.w, got.dp, want.v, want.w, want.dp)
		}
	}
}
