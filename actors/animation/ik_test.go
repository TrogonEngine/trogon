package anim_test

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
)

var (
	leg = anim.Limb{Upper: leftHip, Mid: leftKnee, End: leftAnkle, Pole: ahead}
	arm = anim.Limb{Upper: leftShoulder, Mid: leftElbow, End: leftHand, Pole: mgl32.Vec3{0, 0, -1}}
)

func bones(r *anim.Rig, p anim.Pose, l anim.Limb) (a, b, c mgl32.Vec3) {
	return r.Global(p, l.Upper).Position, r.Global(p, l.Mid).Position, r.Global(p, l.End).Position
}

func checked[S anim.Solver](tb testing.TB, r *anim.Rig, s S) S {
	tb.Helper()
	if err := s.Validate(r); err != nil {
		tb.Fatal(err)
	}
	return s
}

func TestTwoBoneReachesTarget(t *testing.T) {
	r := human(t)
	rng := rand.New(rand.NewPCG(12, 13))
	for trial := range 2000 {
		limb := []anim.Limb{leg, arm}[trial%2]
		p := randomPose(r, rng)
		a, b, c := bones(r, p, limb)
		upper, lower := b.Sub(a).Len(), c.Sub(b).Len()
		aim := mgl32.Vec3{float32(rng.NormFloat64()), float32(rng.NormFloat64()), float32(rng.NormFloat64())}.Normalize()
		span := mgl32.Abs(upper-lower) + .01 + rng.Float32()*(2*min(upper, lower)-.02)
		target := a.Add(aim.Mul(span))
		hold := r.Global(p, limb.End).Rotation
		before := slices.Clone(p)
		checked(t, r, anim.TwoBone{Limb: limb, Target: target, Weight: 1}).Apply(r, p)
		sound(t, p)
		na, nb, nc := bones(r, p, limb)
		if !sameVec(nc, target, 2e-4) {
			t.Fatalf("trial %d: %v misses %v", trial, nc, target)
		}
		if na != a || !near(nb.Sub(na).Len(), upper, 2e-5) || !near(nc.Sub(nb).Len(), lower, 2e-5) {
			t.Fatalf("trial %d: bones changed length", trial)
		}
		if !sameTurn(r.Global(p, limb.End).Rotation, hold, 1e-4) {
			t.Fatalf("trial %d: end joint turned", trial)
		}
		// The middle joint bends towards the pole, in the pole's plane.
		out := nb.Sub(a).Sub(aim.Mul(nb.Sub(a).Dot(aim)))
		pole := limb.Pole.Sub(aim.Mul(limb.Pole.Dot(aim)))
		if out.Len() > 1e-2 && pole.Len() > 1e-2 && out.Normalize().Dot(pole.Normalize()) < .999 {
			t.Fatalf("trial %d: bends towards %v, pole %v", trial, out, pole)
		}
		for i := range p {
			if i != limb.Upper && i != limb.Mid && i != limb.End && p[i] != before[i] || p[i].Position != before[i].Position {
				t.Fatalf("trial %d: joint %d moved", trial, i)
			}
		}
	}
}

// Walk the target from the hip through and beyond full reach. The knee must
// move smoothly when the limb is soft.
func TestTwoBoneSoftReach(t *testing.T) {
	r := human(t)
	soft := leg
	soft.Soft = .1
	p := r.NewPose()
	a, b, c := bones(r, p, leg)
	full := b.Sub(a).Len() + c.Sub(b).Len()
	prevSpan, prevBend := float32(-1), float32(0)
	for i := 1; i <= 3000; i++ {
		d := full * float32(i) / 1500
		copy(p, r.NewPose())
		anim.TwoBone{Limb: soft, Target: a.Add(mgl32.Vec3{.3, -.9, .1}.Normalize().Mul(d)), Weight: 1}.Apply(r, p)
		sound(t, p)
		_, nb, nc := bones(r, p, leg)
		span := nc.Sub(a).Len()
		if span > full || span < prevSpan-1e-5 {
			t.Fatalf("at %v the limb spans %v after %v", d, span, prevSpan)
		}
		if d > .1*full && d < .9*full && !near(span, d, 1e-4) {
			t.Fatalf("at %v the limb spans %v", d, span)
		}
		bend := float32(math.Acos(float64(mgl32.Clamp(nb.Sub(a).Normalize().Dot(nc.Sub(nb).Normalize()), -1, 1))))
		if d > .1*full && mgl32.Abs(bend-prevBend) > .01 {
			t.Fatalf("at %v the knee snaps by %v", d, bend-prevBend)
		}
		prevSpan, prevBend = span, bend
	}
	if prevSpan < full*.999 {
		t.Fatal("never straightens", prevSpan)
	}
}

func TestTwoBoneStraightLimb(t *testing.T) {
	r := human(t)
	for i := range r.Joints {
		r.Joints[i].Bind.Position[2] *= map[bool]float32{true: 0, false: 1}[i != pelvis]
	}
	// A straight limb has no bend plane. Tiny bends to any side must not
	// decide how the thigh twists.
	want := anim.Pose(nil)
	for _, axis := range []mgl32.Vec3{{}, {1, 0, 0}, {-1, 0, 0}, {0, 0, 1}, {0, 0, -1}} {
		p := r.NewPose()
		p[leftKnee].Rotation = turned(1e-3*axis.Len(), axis)
		hip := r.Global(p, leftHip).Position
		anim.TwoBone{Limb: leg, Target: hip.Add(mgl32.Vec3{0, -.6, 0}), Weight: 1}.Apply(r, p)
		if _, knee, ankle := bones(r, p, leg); !sameVec(ankle, hip.Add(mgl32.Vec3{0, -.6, 0}), 1e-5) || knee[2] < .1 {
			t.Fatalf("knee at %v, ankle at %v", knee, ankle)
		}
		if want == nil {
			want = p
		}
		samePose(t, p, want, .03)
	}
}

func TestTwoBoneSurvivesBadTargets(t *testing.T) {
	r := human(t)
	p := r.NewPose()
	hip := r.Global(p, leftHip).Position
	nan, inf := float32(math.NaN()), float32(math.Inf(1))
	for _, v := range []mgl32.Vec3{{nan, 0, 0}, {0, inf, 0}} {
		anim.TwoBone{Limb: leg, Target: v, Weight: 1}.Apply(r, p)
		if !slices.Equal(p, r.NewPose()) {
			t.Fatal("followed", v)
		}
	}
	for _, v := range []mgl32.Vec3{hip, hip.Add(mgl32.Vec3{1e-20, 0, 0}), {1e30, 0, 0}, {3e38, -3e38, 3e38}, hip.Add(ahead), hip.Sub(ahead)} {
		p := r.NewPose()
		anim.TwoBone{Limb: leg, Target: v, Weight: 1}.Apply(r, p)
		sound(t, p)
	}
	folded := r.NewPose()
	folded[leftKnee].Rotation = turned(math.Pi, mgl32.Vec3{1, 0, 0})
	anim.TwoBone{Limb: leg, Target: hip.Add(mgl32.Vec3{0, -.5, 0}), Weight: 1}.Apply(r, folded)
	if _, _, c := bones(r, folded, leg); !sameVec(c, hip.Add(mgl32.Vec3{0, -.5, 0}), 1e-4) {
		t.Fatal(c)
	}
	p[leftKnee].Position = mgl32.Vec3{}
	before := slices.Clone(p)
	if anim.TwoBone.Apply(anim.TwoBone{Limb: leg, Target: hip, Weight: 1}, r, p); !slices.Equal(p, before) {
		t.Fatal("turned a limb without bones")
	}
}

func TestTwoBoneWeight(t *testing.T) {
	r := human(t)
	s := anim.TwoBone{Limb: arm, Target: mgl32.Vec3{.3, 1.6, .2}}
	p := r.NewPose()
	if s.Apply(r, p); !slices.Equal(p, r.NewPose()) {
		t.Fatal("weight 0 moved the pose")
	}
	last := float32(math.Inf(1))
	for _, w := range []float32{.25, .5, .75, 1} {
		p := r.NewPose()
		s.Weight = w
		s.Apply(r, p)
		_, _, c := bones(r, p, arm)
		if miss := c.Sub(s.Target).Len(); miss >= last {
			t.Fatalf("weight %v is %v away", w, miss)
		} else {
			last = miss
		}
	}
	if last > 1e-5 {
		t.Fatal(last)
	}
}

func gaze() anim.LookAt {
	return anim.LookAt{Joints: []int{spine, neck, head}, Shares: []float32{1, 2, 3}, Forward: ahead, Up: mgl32.Vec3{0, 1, 0}, MaxYaw: 1.2, MaxPitch: .8, Weight: 1}
}

func TestLookAt(t *testing.T) {
	r := human(t)
	l := checked(t, r, gaze())
	for _, target := range []mgl32.Vec3{{0, 1.6, 5}, {3, 1.6, 3}, {-3, 2.5, 4}, {2, .2, 3}} {
		p := r.NewPose()
		l.Target = target
		l.Apply(r, p)
		sound(t, p)
		h := r.Global(p, head)
		if want := target.Sub(h.Position).Normalize(); !sameVec(h.Rotation.Rotate(ahead), want, 2e-3) {
			t.Fatalf("looks along %v, want %v", h.Rotation.Rotate(ahead), want)
		}
		// The eyes stay level.
		if side := h.Rotation.Rotate(mgl32.Vec3{1, 0, 0}); !near(side[1], 0, 1e-5) {
			t.Fatalf("head rolls, right side is %v", side)
		}
		// Shares 1:2:3 of one turn about one axis.
		total := angle(h.Rotation)
		if got := angle(r.Global(p, spine).Rotation); !near(got, total/6, 2e-3) {
			t.Fatalf("spine took %v of %v", got, total)
		}
		if got := angle(r.Global(p, neck).Rotation); !near(got, total/2, 2e-3) {
			t.Fatalf("neck took %v of %v", got, total)
		}
		for i := range p {
			if i != spine && i != neck && i != head && p[i] != r.Joints[i].Bind {
				t.Fatalf("joint %d moved", i)
			}
		}
	}
}

func angle(q mgl32.Quat) float32 {
	return 2 * float32(math.Atan2(float64(q.V.Len()), math.Abs(float64(q.W))))
}

func TestLookAtLimits(t *testing.T) {
	r := human(t)
	l := gaze()
	yawOf := func(v mgl32.Vec3) (yaw, pitch float32) {
		p := r.NewPose()
		l.Target = v
		l.Apply(r, p)
		sound(t, p)
		f := r.Global(p, head).Rotation.Rotate(ahead)
		return float32(math.Atan2(float64(f[0]), float64(f[2]))), float32(math.Asin(float64(f[1])))
	}
	if yaw, _ := yawOf(mgl32.Vec3{100, 1.6, -20}); !near(yaw, 1.2, 1e-3) {
		t.Fatal(yaw)
	}
	if _, pitch := yawOf(mgl32.Vec3{0, 100, 20}); !near(pitch, .8, 1e-3) {
		t.Fatal(pitch)
	}
	if _, pitch := yawOf(mgl32.Vec3{0, -100, 20}); !near(pitch, -.8, 1e-3) {
		t.Fatal(pitch)
	}
	// Once around the body without a snap, through the point behind it.
	prev, _ := yawOf(mgl32.Vec3{0, 1.6, 20})
	for i := 1; i <= 2000; i++ {
		a := float64(i) / 2000 * 2 * math.Pi
		yaw, pitch := yawOf(mgl32.Vec3{float32(20 * math.Sin(a)), 1.6, float32(20 * math.Cos(a))})
		if mgl32.Abs(yaw-prev) > .02 || mgl32.Abs(yaw) > 1.2001 || mgl32.Abs(pitch) > .81 {
			t.Fatalf("at %v the yaw goes from %v to %v", a, prev, yaw)
		}
		prev = yaw
	}
	for _, v := range []mgl32.Vec3{{0, 1.65, 0}, {0, 50, 0}, {0, -50, 0}, {3e38, 3e38, 3e38}} {
		yawOf(v)
	}
	p := r.NewPose()
	l.Target = mgl32.Vec3{float32(math.NaN()), 0, 0}
	if l.Apply(r, p); !slices.Equal(p, r.NewPose()) {
		t.Fatal("followed a NaN")
	}
	l.Target, l.Up = mgl32.Vec3{1, 1, 1}, ahead // looks along its yaw axis
	if l.Apply(r, p); !sameTurn(p[head].Rotation, mgl32.QuatIdent(), 1e-6) {
		t.Fatal(p[head])
	}
}

func TestFootPlacement(t *testing.T) {
	r := human(t)
	right := anim.Limb{Upper: rightHip, Mid: rightKnee, End: rightAnkle, Pole: ahead}
	flat := r.NewPose()
	_, _, l0 := bones(r, flat, leg)
	_, _, r0 := bones(r, flat, right)
	slope := mgl32.Vec3{.2, 1, -.1}.Normalize()
	f := checked(t, r, anim.FootPlacement{Pelvis: pelvis, MaxDrop: .4, MaxRise: .4, MaxTilt: .6, Feet: []anim.Foot{
		{Limb: leg, Height: .2, Normal: slope, Weight: 1},
		{Limb: right, Height: -.1, Normal: mgl32.Vec3{0, 3, 0}, Weight: 1},
	}})
	p := r.NewPose()
	f.Apply(r, p)
	sound(t, p)
	if hips := r.Global(p, pelvis).Position; !sameVec(hips, mgl32.Vec3{0, .85, 0}, 1e-5) {
		t.Fatal("pelvis at", hips)
	}
	_, _, l1 := bones(r, p, leg)
	_, _, r1 := bones(r, p, right)
	if !sameVec(r1, r0.Sub(mgl32.Vec3{0, .1, 0}), 1e-4) {
		t.Fatalf("right ankle at %v", r1)
	}
	// The left ankle keeps its height, measured along the slope's normal.
	if ground := (mgl32.Vec3{l0[0], .2, l0[2]}); !near(l1.Sub(ground).Dot(slope), l0[1], 1e-4) || !near(l1[0], l0[0], 1e-4) || !near(l1[2], l0[2], 1e-4) {
		t.Fatalf("left ankle at %v", l1)
	}
	if sole := r.Global(p, leftAnkle).Rotation.Rotate(mgl32.Vec3{0, 1, 0}); !sameVec(sole, slope, 1e-4) {
		t.Fatalf("sole faces %v", sole)
	}

	// Flat ground at zero changes nothing.
	f.Feet[0].Height, f.Feet[0].Normal, f.Feet[1].Height = 0, mgl32.Vec3{0, 1, 0}, 0
	p = r.NewPose()
	f.Apply(r, p)
	samePose(t, p, flat, 2e-3)

	// Limits hold, and bad ground counts as none.
	f.Feet[0].Height, f.Feet[0].Normal = -9, mgl32.Vec3{5, 1, 0}
	p = r.NewPose()
	f.Apply(r, p)
	if hips := r.Global(p, pelvis).Position; !near(hips[1], .55, 1e-5) {
		t.Fatal(hips)
	}
	if tilt := angle(r.Global(p, leftAnkle).Rotation); !near(tilt, .6, 1e-3) {
		t.Fatal("tilts by", tilt)
	}
	f.Feet[0].Height, f.Feet[1].Weight = float32(math.NaN()), 0
	p = r.NewPose()
	if f.Apply(r, p); !slices.Equal(p, flat) {
		t.Fatal("followed bad ground")
	}
	f.Feet[0].Height, f.Feet[0].Normal = 0, mgl32.Vec3{float32(math.NaN()), 1, 0}
	f.Apply(r, p)
	sound(t, p)
}

func TestSolverValidation(t *testing.T) {
	r := human(t)
	nan := float32(math.NaN())
	limb := func(edit func(*anim.Limb)) anim.TwoBone {
		l := leg
		edit(&l)
		return anim.TwoBone{Limb: l, Weight: 1}
	}
	look := func(edit func(*anim.LookAt)) anim.LookAt {
		l := gaze()
		edit(&l)
		return l
	}
	foot := func(edit func(*anim.FootPlacement)) anim.FootPlacement {
		f := anim.FootPlacement{Pelvis: pelvis, Feet: []anim.Foot{{Limb: leg, Weight: 1}}, MaxDrop: 1, MaxRise: 1, MaxTilt: 1}
		edit(&f)
		return f
	}
	checked(t, r, foot(func(*anim.FootPlacement) {}))
	for i, s := range []anim.Solver{
		limb(func(l *anim.Limb) { l.End = 99 }),
		limb(func(l *anim.Limb) { l.Upper = -1 }),
		limb(func(l *anim.Limb) { l.Mid = rightKnee }),
		limb(func(l *anim.Limb) { l.Mid = leftHip }),
		limb(func(l *anim.Limb) { l.Pole = mgl32.Vec3{} }),
		limb(func(l *anim.Limb) { l.Pole[1] = nan }),
		limb(func(l *anim.Limb) { l.Soft = 1 }),
		anim.TwoBone{Limb: leg, Weight: nan},
		look(func(l *anim.LookAt) { l.Joints = nil }),
		look(func(l *anim.LookAt) { l.Joints = []int{head, neck, spine} }),
		look(func(l *anim.LookAt) { l.Joints[1] = 99 }),
		look(func(l *anim.LookAt) { l.Shares = l.Shares[:2] }),
		look(func(l *anim.LookAt) { l.Shares[0] = -1 }),
		look(func(l *anim.LookAt) { l.Shares = []float32{0, 0, 0} }),
		look(func(l *anim.LookAt) { l.Forward = mgl32.Vec3{} }),
		look(func(l *anim.LookAt) { l.MaxYaw = 4 }),
		look(func(l *anim.LookAt) { l.Weight = nan }),
		foot(func(f *anim.FootPlacement) { f.Pelvis = 99 }),
		foot(func(f *anim.FootPlacement) { f.Pelvis = spine }),
		foot(func(f *anim.FootPlacement) { f.Feet = nil }),
		foot(func(f *anim.FootPlacement) { f.MaxTilt = 2 }),
		foot(func(f *anim.FootPlacement) { f.Feet[0].Weight = nan }),
		foot(func(f *anim.FootPlacement) { f.Feet[0].Soft = -1 }),
	} {
		if s.Validate(r) == nil {
			t.Errorf("solver %d accepted: %+v", i, s)
		}
	}
}

func FuzzSolvers(f *testing.F) {
	f.Add(uint64(1), float32(0), float32(1), float32(0), float32(.1), float32(1))
	f.Add(uint64(2), float32(1e38), float32(-1e-38), float32(math.Inf(1)), float32(0), float32(.5))
	r := human(f)
	f.Fuzz(func(t *testing.T, seed uint64, x, y, z, soft, weight float32) {
		p := randomPose(r, rand.New(rand.NewPCG(seed, 5)))
		l := leg
		l.Soft = soft
		g := gaze()
		g.Target, g.Weight = mgl32.Vec3{x, y, z}, weight
		back := anim.Chain{Joints: []int{pelvis, spine, neck, head}, Pole: mgl32.Vec3{z, x, y}, Iterations: 8, Tolerance: soft, Scratch: anim.NewChainScratch(4)}
		arm := anim.Chain{Joints: []int{spine, leftShoulder, leftElbow, leftHand}, Iterations: 8, Scratch: back.Scratch,
			Limits: []anim.Limit{{Swing: soft, Twist: weight}, {Hinge: mgl32.Vec3{x, y, z}, Min: -soft, Max: weight}, anim.Free}}
		for _, s := range []anim.Solver{
			anim.CCD{Chain: back, Target: mgl32.Vec3{x, y, z}, Weight: weight}, anim.FABRIK{Chain: back, Target: mgl32.Vec3{y, z, x}, Weight: weight},
			anim.CCD{Chain: arm, Target: mgl32.Vec3{x, y, z}, Weight: weight}, anim.FABRIK{Chain: arm, Target: mgl32.Vec3{z, y, x}, Weight: weight},
			anim.FootPlacement{Pelvis: pelvis, MaxDrop: 1, MaxRise: 1, MaxTilt: 1, Feet: []anim.Foot{{Limb: l, Height: y, Normal: mgl32.Vec3{z, x, y}, Weight: weight}}},
			anim.TwoBone{Limb: l, Target: mgl32.Vec3{x, y, z}, Weight: weight}, g,
		} {
			if s.Validate(r) == nil {
				s.Apply(r, p)
				sound(t, p)
			}
		}
	})
}
