package physics_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/foundation/core/contracts/physics"
	physicsplugin "github.com/trogonengine/trogon/simulation/physics"
)

func TestCompoundMassProperties(t *testing.T) {
	tetra, err := physicsplugin.NewConvexHull([]vec3{{}, {1, 0, 0}, {0, 1, 0}, {0, 0, 1}})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		parts  physicsplugin.Compound
		mass   float32
		volume float64
		center vec3
		tensor mgl32.Mat3
	}{
		{"tetrahedron", physicsplugin.Compound{{Hull: tetra}}, 1, 1.0 / 6, vec3{.25, .25, .25},
			mgl32.Mat3{.075, .0125, .0125, .0125, .075, .0125, .0125, .0125, .075}},
		{"rotated", physicsplugin.Compound{{
			Hull: solidHull(t, vec3{2, 1, .5}), Position: vec3{4, 5, 6}, Rotation: mgl32.QuatRotate(math.Pi/4, vec3{0, 0, 1}),
		}}, 3, 8, vec3{4, 5, 6}, mgl32.Mat3{2.75, -1.5, 0, -1.5, 2.75, 0, 0, 0, 5}},
		{"unequal volumes", physicsplugin.Compound{
			{Hull: solidHull(t, vec3{.5, .5, .5}), Position: vec3{99998, 0, 0}},
			{Hull: solidHull(t, vec3{1, .5, .5}), Position: vec3{100001, 0, 0}},
		}, 3, 3, vec3{100000, 0, 0}, mgl32.Mat3{.5, 0, 0, 0, 7, 0, 0, 0, 7}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := tc.parts.MassProperties(tc.mass)
			if err != nil {
				t.Fatal(err)
			}
			if math.Abs(p.Volume-tc.volume) > 1e-5 || p.Center.Sub(tc.center).Len() > 1e-5 {
				t.Fatalf("mass properties %+v", p)
			}
			for i, want := range tc.tensor {
				if !near(p.Inertia[i], want, 1e-5) {
					t.Fatalf("inertia %v, want %v", p.Inertia, tc.tensor)
				}
			}
		})
	}
	for _, mass := range []float32{0, -1, float32(math.NaN()), float32(math.Inf(1))} {
		if _, err := gate(t).MassProperties(mass); err == nil {
			t.Fatalf("accepted mass %v", mass)
		}
	}
	if _, err := (physicsplugin.Compound{}).MassProperties(1); err == nil {
		t.Fatal("accepted empty compound")
	}
}

func TestCompoundCenterOfMass(t *testing.T) {
	sc := newScene(t)
	_ = sc.sp.SetGravity(vec3{})
	c := sc.compound(1, physicsplugin.Compound{{Hull: solidHull(t, vec3{.5, .5, .5}), Position: vec3{2, 0, 0}}})
	c.Center = vec3{1, 0, 0}
	start := vec3{1, 2, 0}
	e := sc.body(1, start, ident(), c, func(b *physics.RigidBody) { b.Mass = 3; b.AngularDamping = 0 })
	sc.tick(1)
	center := start.Add(vec3{3, 0, 0})
	impulse := func(j, p vec3) {
		t.Helper()
		if err := sc.sp.ApplyImpulse(id(1), j, p); err != nil {
			t.Fatal(err)
		}
	}
	impulse(vec3{0, 3, 0}, center)
	sc.tick(1)
	if b := sc.rigid(e); b.AngularVelocity.Len() > 1e-5 || !near(b.LinearVelocity[1], 1, 1e-5) {
		t.Fatal(b)
	}
	// Stop translation, then use a pure couple with torque impulse 1 N m s.
	center = sc.pos(e).Add(vec3{3, 0, 0})
	impulse(vec3{0, -3, 0}, center)
	impulse(vec3{0, 1, 0}, center.Add(vec3{.5, 0, 0}))
	impulse(vec3{0, -1, 0}, center.Sub(vec3{.5, 0, 0}))
	sc.tick(60)
	got := sc.pos(e).Add(sc.xf(e).Rotation.Rotate(vec3{3, 0, 0}))
	if got.Sub(center).Len() > 1e-4 || !near(sc.rigid(e).AngularVelocity[2], 2, 1e-4) {
		t.Fatalf("centre %v, want %v, spin %v", got, center, sc.rigid(e).AngularVelocity)
	}
}

func TestCompoundInertiaCoupling(t *testing.T) {
	for _, lock := range []uint8{0, 2, 7} {
		sc := newScene(t)
		_ = sc.sp.SetGravity(vec3{})
		c := sc.compound(1, physicsplugin.Compound{{Hull: solidHull(t, vec3{2, 1, .5}), Rotation: mgl32.QuatRotate(math.Pi/4, vec3{0, 0, 1})}})
		e := sc.body(1, vec3{}, ident(), c, func(b *physics.RigidBody) { b.Mass = 3; b.AngularDamping = 0; b.LockRotation = lock })
		sc.tick(1)
		// Keep speed below the gyroscopic correction threshold.
		if err := sc.sp.ApplyImpulse(id(1), vec3{0, 0, .05}, vec3{0, 1, 0}); err != nil {
			t.Fatal(err)
		}
		sc.tick(1)
		want := vec3{.05 * 2.75 / 5.3125, .05 * 1.5 / 5.3125, 0}
		if lock == 2 {
			want = vec3{.05 / 2.75, 0, 0}
		} else if lock == 7 {
			want = vec3{}
		}
		if got := sc.rigid(e).AngularVelocity; got.Sub(want).Len() > 1e-5 {
			t.Fatalf("lock %d, spin %v, want %v", lock, got, want)
		}
	}
}
