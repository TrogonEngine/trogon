package anim_test

import (
	"math"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
)

func single(clip string, mode anim.RootMode) anim.GraphSpec {
	return anim.GraphSpec{States: []anim.State{{Name: "only", Clip: clip}}, Entry: "only", Root: anim.Root{Joint: pelvis, Mode: mode}}
}

func TestRootMotionKeepsDisplacement(t *testing.T) {
	r := human(t)
	for _, mode := range []anim.RootMode{anim.RootPlanar, anim.RootFull} {
		g := compile(t, single("run", mode), r)
		for _, speed := range []uint32{rate / 2, rate, rate * 3, rate * 100} { // the last laps in one tick
			s, at := g.Start(), anim.Still()
			for range 48 {
				at = at.Then(g.Advance(&s, speed, nil))
			}
			loops := 48 * float32(speed) / float32(rate) / 24
			if !sameVec(at.Translation, mgl32.Vec3{0, 0, 1.8 * loops}, 1e-4*max(1, loops)) || !sameTurn(at.Rotation, mgl32.QuatIdent(), 1e-5) {
				t.Fatalf("%s at %d: moved %v in %v loops", mode, speed, at, loops)
			}
		}
	}
}

func TestRootMotionLeavesThePose(t *testing.T) {
	r := human(t)
	for _, mode := range []anim.RootMode{anim.RootPlanar, anim.RootFull} {
		g, plain := compile(t, single("walk", mode), r), compile(t, single("walk", anim.RootNone), r)
		a, b, at := g.Start(), plain.Start(), anim.Still()
		p, q := make(anim.Pose, joints), make(anim.Pose, joints)
		for tick := range 39 {
			at = at.Then(g.Advance(&a, rate, nil))
			if plain.Advance(&b, rate, nil) != anim.Still() {
				t.Fatal("moved without root motion")
			}
			g.Pose(&a, p)
			plain.Pose(&b, q)
			hips, want := r.Global(p, pelvis), r.Global(q, pelvis)
			if !near(hips.Position[0], 0, 1e-6) || !near(hips.Position[2], 0, 1e-6) {
				t.Fatalf("tick %d: pose still travels to %v", tick, hips.Position)
			}
			if bob := hips.Position[1]; mode == anim.RootPlanar && !near(bob, want.Position[1], 1e-6) || mode == anim.RootFull && !near(bob, .95, 1e-6) {
				t.Fatalf("%s tick %d: hips at height %v", mode, tick, bob)
			}
			// Motion and pose together are the authored animation.
			if back := at.Translation.Add(at.Rotation.Rotate(hips.Position)); !sameVec(back, want.Position, 1e-5) {
				t.Fatalf("%s tick %d: rebuilt %v, want %v", mode, tick, back, want.Position)
			}
			if !slices.Equal(p[pelvis+1:], q[pelvis+1:]) {
				t.Fatal("other joints changed")
			}
		}
	}
}

// A clip that walks a quarter circle closes the circle after four loops.
func TestRootMotionTurns(t *testing.T) {
	r := human(t)
	b := r.Joints[pelvis].Bind
	tr := &r.Tracks[1][pelvis]
	tr.Position, tr.Rotation = nil, nil
	for i := range 41 {
		a := float64(i) / 40 * math.Pi / 2
		x, z := float32(1-math.Cos(a)), float32(math.Sin(a))
		tr.Position = append(tr.Position, anim.Key[mgl32.Vec3]{Tick: float32(i), Value: b.Position.Add(mgl32.Vec3{x, -z, 0})})
		// Yaw is about the armature's Z.
		tr.Rotation = append(tr.Rotation, anim.Key[mgl32.Quat]{Tick: float32(i), Value: turned(float32(a), mgl32.Vec3{0, 0, 1}).Mul(b.Rotation)})
	}
	for _, mode := range []anim.RootMode{anim.RootPlanar, anim.RootFull} {
		g := compile(t, single("walk", mode), r)
		s := g.Start()
		_, quarter := run(g, &s, 40)
		if !sameVec(quarter.Translation, mgl32.Vec3{1, 0, 1}, 1e-4) || !sameTurn(quarter.Rotation, turned(math.Pi/2, mgl32.Vec3{0, 1, 0}), 1e-4) {
			t.Fatal(mode, quarter)
		}
		_, rest := run(g, &s, 120)
		if full := quarter.Then(rest); !sameVec(full.Translation, mgl32.Vec3{}, 1e-3) || !sameTurn(full.Rotation, mgl32.QuatIdent(), 1e-3) {
			t.Fatal(mode, full)
		}
		p := make(anim.Pose, joints)
		g.Pose(&s, p)
		if !sameTurn(r.Global(p, pelvis).Rotation, mgl32.QuatIdent(), 1e-5) {
			t.Fatal("pose still turns", r.Global(p, pelvis))
		}
	}
}

func TestRootMotionBlends(t *testing.T) {
	g := compile(t, locomotion(), human(t))
	s, speed := g.Start(), must(g.Float("speed"))
	s.SetFloat(speed, 2) // halfway between walk and run
	run(g, &s, 1)
	walk, gait := float32(1./40), float32((1.+1.8)/2/32)
	for i := range 6 {
		m := g.Advance(&s, rate, nil)
		if want := gait * float32(i+1) / 6; !near(m.Translation[2], want, 1e-5) {
			t.Fatalf("fade tick %d moves %v, want %v", i+1, m.Translation, want)
		}
	}
	if _, m := run(g, &s, 32); !near(m.Translation[2], 1.4, 1e-4) {
		t.Fatal(m)
	}
	s.SetFloat(speed, 0) // the space fades out as a plain walk
	for i := range 8 {
		m := g.Advance(&s, rate, nil)
		if want := walk * float32(7-i) / 8; !near(m.Translation[2], want, 1e-5) {
			t.Fatalf("stopping tick %d moves %v", i+1, m.Translation)
		}
	}
}
