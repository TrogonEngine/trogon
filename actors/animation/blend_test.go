package anim_test

import (
	"math"
	"math/rand/v2"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
)

func one(angle, x float32) anim.Pose {
	l := anim.Identity()
	l.Rotation, l.Position, l.Scale = turned(angle, mgl32.Vec3{0, 1, 0}), mgl32.Vec3{x, 0, 0}, mgl32.Vec3{1 + x, 1, 1}
	return anim.Pose{l}
}

func TestBlendIsAnalytic(t *testing.T) {
	for _, w := range []float32{0, .25, .5, .9, 1} {
		for _, flip := range []float32{1, -1} {
			a, b := one(.2, 1), one(1.4, 3)
			b[0].Rotation = b[0].Rotation.Scale(flip) // the same rotation
			a.Blend(b, w, nil)
			samePose(t, a, one(.2+1.2*w, 1+2*w), 1e-6)
		}
	}
	// 350 degrees apart is 10 degrees the short way.
	a := one(0, 0)
	a.Blend(one(350*math.Pi/180, 0), .5, nil)
	samePose(t, a, one(-5*math.Pi/180, 0), 1e-6)
}

func TestBlendEndsAreExact(t *testing.T) {
	r := human(t)
	rng := rand.New(rand.NewPCG(1, 2))
	a, b := randomPose(r, rng), randomPose(r, rng)
	p := slices.Clone(a)
	for _, w := range []float32{0, -1, float32(math.NaN())} {
		p.Blend(b, w, nil)
		p.Add(b, w, nil)
		if !slices.Equal(p, a) {
			t.Fatalf("weight %v moved the pose", w)
		}
	}
	p.Blend(b, 1, nil)
	if !slices.Equal(p, b) {
		t.Fatal("weight 1 did not copy the pose")
	}
}

func TestMaskBranch(t *testing.T) {
	r := human(t)
	m := r.Branch(spine, .5)
	for i, w := range m {
		want := float32(0)
		if slices.Contains([]int{spine, neck, head, leftShoulder, leftElbow, leftHand}, i) {
			want = .5
		}
		if w != want {
			t.Fatalf("joint %d has weight %v", i, w)
		}
	}
	rng := rand.New(rand.NewPCG(3, 4))
	a, b := randomPose(r, rng), randomPose(r, rng)
	p, half := slices.Clone(a), slices.Clone(a)
	p.Blend(b, 1, m)
	half.Blend(b, .5, nil)
	for i := range p {
		if m[i] == 0 && p[i] != a[i] || m[i] != 0 && p[i] != half[i] {
			t.Fatalf("joint %d ignores the mask", i)
		}
	}
	if err := m.Validate(r); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []anim.Mask{{}, m[:3], append(slices.Clone(m[:joints-1]), 1.5), append(slices.Clone(m[:joints-1]), float32(math.NaN()))} {
		if bad.Validate(r) == nil {
			t.Fatalf("accepted mask %v", bad)
		}
	}
}

func TestAverage(t *testing.T) {
	p := one(9, 9)
	// Weights are relative and the result is symmetric about the middle.
	p.Average([]anim.Pose{one(.1, 1), one(.3, 2), one(.5, 3)}, []float32{2, 4, 2})
	samePose(t, p, one(.3, 2), 1e-6)
	p.Average([]anim.Pose{one(.1, 1), one(.3, 2)}, []float32{0, 5})
	samePose(t, p, one(.3, 2), 1e-6)
	before := slices.Clone(p)
	p.Average([]anim.Pose{one(.1, 1), one(1, 1)}, []float32{-1, float32(math.Inf(1))})
	if !slices.Equal(p, before) {
		t.Fatal("worthless weights changed the pose")
	}
}

func TestAdditive(t *testing.T) {
	r := human(t)
	rng := rand.New(rand.NewPCG(5, 6))
	for range 50 {
		base, src, ref := randomPose(r, rng), randomPose(r, rng), randomPose(r, rng)
		src[head].Scale = mgl32.Vec3{2, .5, 1}
		diff := make(anim.Pose, joints)

		diff.Difference(ref, ref)
		p := slices.Clone(base)
		p.Add(diff, 1, nil)
		samePose(t, p, base, 2e-6)

		diff.Difference(src, ref)
		p = slices.Clone(ref)
		p.Add(diff, 1, nil)
		samePose(t, p, src, 2e-6)
		p = slices.Clone(base)
		p.Add(diff, .3, r.Branch(spine, 1))
		sound(t, p)
		if p[leftHip] != base[leftHip] || p[head] == base[head] {
			t.Fatal("additive layer ignores the mask")
		}
	}
	// Half an additive turn is half the angle, half a scale is half the way.
	diff := make(anim.Pose, 1)
	diff.Difference(one(.8, 1), one(.2, 0))
	p := one(1, 0)
	p.Add(diff, .5, nil)
	if !sameTurn(p[0].Rotation, turned(1.3, mgl32.Vec3{0, 1, 0}), 1e-6) || !near(p[0].Scale[0], 1.5, 1e-6) {
		t.Fatal(p)
	}
	zero := one(0, 0)
	zero[0].Scale = mgl32.Vec3{}
	diff.Difference(one(0, 1), zero)
	if diff[0].Scale != (mgl32.Vec3{1, 1, 1}) {
		t.Fatal("divided by a zero scale", diff)
	}
}

func TestSamplingMatchesRig(t *testing.T) {
	r := human(t)
	r.Clips[1].Fade = 5
	var c anim.Clock
	p, model, want, skin, wantSkin := r.NewPose(), make([]mgl32.Mat4, joints), make([]mgl32.Mat4, joints), make([]mgl32.Mat4, joints), make([]mgl32.Mat4, joints)
	for tick := range 20 {
		c.Advance(r.Clips, uint16(min(tick/4, 1)), uint32(anim.One), nil)
		r.SampleClock(p, c)
		r.Matrices(p, model, skin)
		r.Pose(c, want, wantSkin)
		if !slices.Equal(model, want) || !slices.Equal(skin, wantSkin) {
			t.Fatalf("tick %d differs", tick)
		}
	}
	r.SampleClip(p, 1, 7*anim.One)
	r.Matrices(p, model, nil)
	r.Pose(anim.Clock{Current: 1, Time: 7 * anim.One, Blended: 5, Started: true}, want, nil)
	if !slices.Equal(model, want) {
		t.Fatal("clip sample differs")
	}
}
