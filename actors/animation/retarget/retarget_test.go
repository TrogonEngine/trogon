package retarget_test

import (
	"math"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/actors/animation/retarget"
)

// limbs lists bones whose direction in the target must equal the source's.
var limbs = [][2]string{
	{"LeftArm", "LeftForeArm"}, {"LeftForeArm", "LeftHand"}, {"RightArm", "RightForeArm"}, {"RightForeArm", "RightHand"},
	{"LeftUpLeg", "LeftLeg"}, {"LeftLeg", "LeftFoot"}, {"RightUpLeg", "RightLeg"}, {"RightLeg", "RightFoot"},
}

// agree compares limb directions and checks that the target keeps its lengths.
func agree(t *testing.T, s, d retarget.Skeleton, align mgl32.Quat, src, dst []mgl32.Mat4) {
	t.Helper()
	dir := func(k retarget.Skeleton, m []mgl32.Mat4, b [2]string) mgl32.Vec3 {
		return at(m[find(t, k, b[1])]).Sub(at(m[find(t, k, b[0])])).Normalize()
	}
	for _, b := range limbs {
		if off := align.Rotate(dir(s, src, b)).Sub(dir(d, dst, b)).Len(); off > 2e-5 {
			t.Errorf("%s points %g away from the source", b[0], off)
		}
	}
	bind := bindPose(d)
	for i, j := range d.Joints {
		if j.Parent < 0 || d.Names[i] == "Hips" {
			continue
		}
		want, got := at(bind[i]).Sub(at(bind[j.Parent])).Len(), at(dst[i]).Sub(at(dst[j.Parent])).Len()
		if math.Abs(float64(want-got)) > 2e-5*float64(max(want, 1)) {
			t.Errorf("%s is %g from its parent, %g in the bind pose", d.Names[i], got, want)
		}
	}
}

func TestIdentity(t *testing.T) {
	b := human()
	b.roll, b.twists, b.fingers = .4, false, true
	s := b.build(t)
	src := animate(t, s, "dance", 60, true, chestOf(3, dance))
	src.Clips[0].Fade, src.Clips[0].Events = 4, []anim.Marker{{Tick: 3, ID: 7}}
	r := mustNew(t, s, s, retarget.Options{})
	if r.Scale() != 1 || r.Align() != mgl32.QuatIdent() {
		t.Fatal(r.Scale(), r.Align())
	}
	const distance, angle = .001, .004
	out, reports, err := r.Bake(src, []retarget.BakeOptions{{Distance: distance, Angle: angle}})
	if err != nil {
		t.Fatal(err)
	}
	if c := out.Clips[0]; c.Name != "dance" || c.Duration != 60 || c.Fade != 4 || !c.Loop || !slices.Equal(c.Events, src.Clips[0].Events) {
		t.Fatal(c)
	}
	p := reports[0]
	if p.Distance > distance || p.Angle > angle || p.Distance == 0 || p.Keys >= p.Samples*3/4 {
		t.Fatalf("%+v", p)
	}
	// Half ticks lie between the samples that the bound covers.
	for tick := float32(0); tick <= 60; tick += .5 {
		want, got, live := play(src, 0, tick), play(out, 0, tick), make([]mgl32.Mat4, len(s.Joints))
		r.Pose(want, live, nil)
		for i := range want {
			if d := at(want[i]).Sub(at(got[i])).Len(); d > distance*1.1 {
				t.Fatalf("tick %g: baked %s is %g off", tick, s.Names[i], d)
			}
			if d := apart(rot(want[i]), rot(got[i])); d > angle*1.1 {
				t.Fatalf("tick %g: baked %s is turned %g", tick, s.Names[i], d)
			}
			if !near(live[i], want[i], 5e-6) {
				t.Fatalf("tick %g: live %s\n%v\nwant\n%v", tick, s.Names[i], live[i], want[i])
			}
		}
	}
}

func TestProportionsKeepDirectionsAndLengths(t *testing.T) {
	long := human()
	long.legs, long.arms = 1.3, .8
	a := long
	a.droop = .8
	rolled := a
	rolled.roll = .7
	cm := rolled // local offsets in centimetres with Z up, put right by the root
	cm.root.Scale = mgl32.Vec3{.01, .01, .01}
	cm.root.Rotation = mgl32.QuatRotate(-math.Pi/2, mgl32.Vec3{1, 0, 0})
	twisted := rolled
	twisted.twists = true
	lean := human()
	lean.spine = 1
	for name, b := range map[string]body{"long": long, "a-pose": a, "rolled": rolled, "centimetres": cm, "twists": twisted, "one spine": lean} {
		t.Run(name, func(t *testing.T) {
			s, d := human().build(t), b.build(t)
			src := animate(t, s, "dance", 60, true, chestOf(3, dance))
			r := mustNew(t, s, d, retarget.Options{})
			if w := b.legs; math.Abs(float64(r.Scale()-w)) > 1e-5 {
				t.Fatalf("scale %g, legs %g", r.Scale(), w)
			}
			dst, back := make([]mgl32.Mat4, len(d.Joints)), make([]mgl32.Mat4, len(s.Joints))
			rest := at(bindPose(d)[find(t, d, "Hips")])
			home := at(bindPose(s)[find(t, s, "Hips")])
			reverse := mustNew(t, d, s, retarget.Options{})
			for tick := float32(0); tick < 60; tick += 7 {
				m := play(src, 0, tick)
				r.Pose(m, dst, nil)
				agree(t, s, d, mgl32.QuatIdent(), m, dst)
				want := at(m[find(t, s, "Hips")]).Sub(home).Mul(b.legs)
				if got := at(dst[find(t, d, "Hips")]).Sub(rest); got.Sub(want).Len() > 1e-5 {
					t.Errorf("hips moved %v, want %v", got, want)
				}
				// There and back gives the source again.
				if reverse.Pose(dst, back, nil); b.spine == 3 {
					for i := range back {
						if !near(back[i], m[i], 2e-5) {
							t.Fatalf("round trip moved %s", s.Names[i])
						}
					}
				}
			}
		})
	}
}

// Whatever the bind poses, a source resting in its own bind
// pose puts the target's arms in that pose, and hands keep facing along them.
func TestBindPosesAgree(t *testing.T) {
	tee, a := human(), human()
	a.droop, a.roll = .9, .5
	for _, c := range []struct{ from, to body }{{tee, a}, {a, tee}} {
		s, d := c.from.build(t), c.to.build(t)
		r := mustNew(t, s, d, retarget.Options{})
		src, dst := bindPose(s), make([]mgl32.Mat4, len(d.Joints))
		r.Pose(src, dst, nil)
		agree(t, s, d, mgl32.QuatIdent(), src, dst)
		// The hand turned with the arm: same turn as a bind that differs only
		// in droop.
		bind := bindPose(d)
		for _, side := range []string{"Left", "Right"} {
			h, f := find(t, d, side+"Hand"), find(t, d, side+"ForeArm")
			turn := func(i int) mgl32.Quat { return rot(dst[i]).Mul(rot(bind[i]).Conjugate()) }
			if x := apart(turn(h), turn(f)); x > 1e-5 {
				t.Errorf("%s hand turned %g against its forearm", side, x)
			}
			if x := apart(turn(h), mgl32.QuatIdent()); math.Abs(x-.9) > 1e-5 {
				t.Errorf("%s arm turned %g, want .9", side, x)
			}
			if x := apart(turn(find(t, d, side+"Foot")), mgl32.QuatIdent()); x > 1e-5 {
				t.Errorf("%s foot left the ground by %g", side, x)
			}
		}
	}
}

// A target whose bind pose stands with its legs apart brings them together and
// comes up to its full height, so its feet stay level with the floor.
func TestStanceKeepsFeetOnTheFloor(t *testing.T) {
	wide := human()
	wide.spread, wide.legs, wide.roll = .3, 1.2, .2
	for _, c := range []struct{ from, to body }{{human(), wide}, {wide, human()}} {
		s, d := c.from.build(t), c.to.build(t)
		r := mustNew(t, s, d, retarget.Options{})
		src, dst, bind := bindPose(s), make([]mgl32.Mat4, len(d.Joints)), bindPose(d)
		r.Pose(src, dst, nil)
		agree(t, s, d, mgl32.QuatIdent(), src, dst)
		for _, n := range []string{"LeftFoot", "RightFoot", "LeftToeBase"} {
			i := find(t, d, n)
			if x := at(dst[i])[1] - at(bind[i])[1]; math.Abs(float64(x)) > 1e-5 {
				t.Errorf("%s is %g above the floor", n, x)
			}
		}
	}
}

// A source in Z-up, X-forward centimetres with nothing on the root.
func TestModelAxes(t *testing.T) {
	b := human()
	b.unit = 100
	axes := mgl32.Mat4ToQuat(mgl32.Mat3FromCols(mgl32.Vec3{0, 1, 0}, mgl32.Vec3{0, 0, 1}, mgl32.Vec3{1, 0, 0}).Mat4())
	s := b.build(t)
	s.Joints[1].Bind.Position = axes.Rotate(s.Joints[1].Bind.Position)
	s.Joints[1].Bind.Rotation = axes.Mul(s.Joints[1].Bind.Rotation)
	d := human().build(t)
	r := mustNew(t, s, d, retarget.Options{})
	if x := apart(r.Align(), axes.Conjugate()); x > 1e-6 {
		t.Fatalf("alignment is %g off", x)
	}
	if math.Abs(float64(r.Scale()*100-1)) > 1e-5 {
		t.Fatal(r.Scale())
	}
	src := bindPose(s)
	src[1] = mgl32.Translate3D(10, 0, 0).Mul4(src[1]) // forward
	dst := make([]mgl32.Mat4, len(d.Joints))
	r.Pose(src, dst, nil)
	if got := at(dst[1]).Sub(at(bindPose(d)[1])); got.Sub(mgl32.Vec3{0, 0, .1}).Len() > 1e-5 {
		t.Fatalf("10 cm forward became %v", got)
	}
	// An explicit alignment wins.
	r = mustNew(t, s, d, retarget.Options{Align: mgl32.Quat{W: 2}, Scale: 3})
	if r.Align() != mgl32.QuatIdent() || r.Scale() != 3 {
		t.Fatal(r.Align(), r.Scale())
	}
}

// A target that stands a few degrees off must not tilt the motion, but one
// turned well away from the axes must be followed.
func TestAlignmentSnaps(t *testing.T) {
	for _, c := range []struct{ yaw, want float32 }{{.1, 0}, {-.2, 0}, {math.Pi / 2, math.Pi / 2}, {math.Pi, math.Pi}, {.6, .6}} {
		d := human().build(t)
		d.Joints[0].Bind.Rotation = mgl32.QuatRotate(c.yaw, mgl32.Vec3{0, 1, 0})
		r := mustNew(t, human().build(t), d, retarget.Options{})
		if x := apart(r.Align(), mgl32.QuatRotate(c.want, mgl32.Vec3{0, 1, 0})); x > 1e-5 {
			t.Errorf("yaw %g aligned %g away from %g", c.yaw, x, c.want)
		}
	}
}

func TestSpineCounts(t *testing.T) {
	for _, n := range [][2]int{{1, 3}, {2, 5}, {5, 2}, {3, 3}, {4, 1}} {
		a, b := human(), human()
		a.spine, b.spine, b.roll = n[0], n[1], .3
		s, d := a.build(t), b.build(t)
		r := mustNew(t, s, d, retarget.Options{})
		lean := mgl32.QuatRotate(.9, mgl32.Vec3{1, 0, 0})
		top := func(n int) string {
			if n == 1 {
				return "Spine"
			}
			return "Spine" + string(rune('0'+n-1))
		}
		src := animate(t, s, "lean", 1, false, func(float32) (map[string]mgl32.Quat, mgl32.Vec3) {
			return map[string]mgl32.Quat{top(n[0]): lean}, mgl32.Vec3{}
		})
		dst, bind := make([]mgl32.Mat4, len(d.Joints)), bindPose(d)
		r.Pose(play(src, 0, 0), dst, nil)
		turn := func(name string) float64 {
			i := find(t, d, name)
			return apart(rot(dst[i]).Mul(rot(bind[i]).Conjugate()), mgl32.QuatIdent())
		}
		for _, j := range []string{top(n[1]), "Neck", "Head", "LeftShoulder", "LeftArm"} {
			if x := turn(j); math.Abs(x-.9) > 1e-5 {
				t.Errorf("%v: %s leans %g, want .9", n, j, x)
			}
		}
		// The bend grows up the spine.
		last := turn("Hips")
		if last > 1e-5 {
			t.Errorf("%v: hips turned %g", n, last)
		}
		for i := range n[1] {
			x := turn(top(i + 1))
			if x < last-1e-5 {
				t.Errorf("%v: %s leans less than the joint below", n, top(i+1))
			}
			last = x
		}
		if n[0] == 1 && n[1] == 3 {
			if x := turn("Spine1"); x < .1 || x > .8 {
				t.Errorf("%v: Spine1 leans %g, want a share", n, x)
			}
		}
	}
}

// A twist joint halfway along the forearm takes its share of the hand's roll
// and none of its bend.
func TestTwistIsShared(t *testing.T) {
	b := human()
	b.twists, b.droop = true, .7
	s, d := human().build(t), b.build(t)
	r := mustNew(t, s, d, retarget.Options{})
	x := mgl32.Vec3{1, 0, 0}
	src := animate(t, s, "roll", 1, false, func(float32) (map[string]mgl32.Quat, mgl32.Vec3) {
		return map[string]mgl32.Quat{"LeftHand": mgl32.QuatRotate(1.2, x).Mul(mgl32.QuatRotate(.5, mgl32.Vec3{0, 0, 1}))}, mgl32.Vec3{}
	})
	dst := make([]mgl32.Mat4, len(d.Joints))
	r.Pose(play(src, 0, 0), dst, nil)
	agree(t, s, d, mgl32.QuatIdent(), play(src, 0, 0), dst)
	arm, half := find(t, d, "LeftForeArm"), find(t, d, "LeftForeArmTwist")
	bind := bindPose(d)
	rel := func(m []mgl32.Mat4) mgl32.Quat { return rot(m[arm]).Conjugate().Mul(rot(m[half])) }
	got := apart(rel(bind), rel(dst))
	if want := 1.2 * .12 / .25; math.Abs(got-want) > 1e-3 {
		t.Fatalf("twist joint turned %g, want %g", got, want)
	}
}

func TestStrideScalesWithLegs(t *testing.T) {
	s := human().build(t)
	src := animate(t, s, "walk", cycle, true, chestOf(3, walk(true)))
	for _, legs := range []float32{.5, 1, 1.3} {
		b := human()
		b.legs = legs
		d := b.build(t)
		out, _, err := mustNew(t, s, d, retarget.Options{}).Bake(src, nil)
		if err != nil {
			t.Fatal(err)
		}
		h := find(t, d, "Hips")
		if got := at(play(out, 0, cycle)[h]).Sub(at(play(out, 0, 0)[h]))[2]; math.Abs(float64(got-stride*legs)) > 1e-3 {
			t.Errorf("legs %g stride %g, want %g", legs, got, stride*legs)
		}
	}
}

// Root motion on a root joint stays on the root joint.
func TestRootMotion(t *testing.T) {
	long := human()
	long.legs = 2
	s, d := human().build(t), long.build(t)
	m := append(auto(t, s, d), retarget.Pair{Bone: retarget.Root, Source: 0, Target: 0})
	r, err := retarget.New(s, d, m, retarget.Options{})
	if err != nil {
		t.Fatal(err)
	}
	src := bindPose(s)
	for i := range src {
		src[i] = mgl32.Translate3D(0, 0, 3).Mul4(src[i])
	}
	dst, bind := make([]mgl32.Mat4, len(d.Joints)), bindPose(d)
	r.Pose(src, dst, nil)
	for _, i := range []int{0, 1, 5} {
		if got := at(dst[i]).Sub(at(bind[i])); got.Sub(mgl32.Vec3{0, 0, 6}).Len() > 1e-5 {
			t.Errorf("%s moved %v", d.Names[i], got)
		}
	}
}

func TestSkinPalette(t *testing.T) {
	b := human()
	b.roll, b.legs = .4, 1.2
	s, d := human().build(t), b.build(t)
	r := mustNew(t, s, d, retarget.Options{})
	model, skin := make([]mgl32.Mat4, len(d.Joints)), make([]mgl32.Mat4, len(d.Joints))
	r.Pose(bindPose(s), model, skin)
	for i := range skin {
		if !near(skin[i], mgl32.Ident4(), 1e-5) {
			t.Fatalf("%s deforms the bind pose: %v", d.Names[i], skin[i])
		}
	}
}

// Broken input at runtime must not spread.
func TestBrokenSourcePose(t *testing.T) {
	s := human().build(t)
	r := mustNew(t, s, s, retarget.Options{})
	nan := float32(math.NaN())
	for name, m := range map[string]mgl32.Mat4{
		"nan": {nan, nan, nan, nan, nan, nan, nan, nan, nan, nan, nan, nan, nan, nan, nan, nan}, "zero": {}, "mirror": mgl32.Scale3D(-1, 1, 1),
		"flat": mgl32.Scale3D(1, 0, 1), "shear": {1, 0, 0, 0, 1, 0, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}, "inf": mgl32.Scale3D(1, float32(math.Inf(1)), 1),
	} {
		src, dst, bind := bindPose(s), make([]mgl32.Mat4, len(s.Joints)), bindPose(s)
		arm := find(t, s, "LeftArm")
		src[arm] = m
		src[1] = m
		src[1][12], src[1][13], src[1][14] = bind[1][12], bind[1][13], bind[1][14]
		if name == "nan" {
			src[1][12] = nan
		}
		var p retarget.Plant
		for range 3 {
			r.PosePlanted(&p, retarget.Step{Ticks: 1, Turn: nan}, src, dst, nil)
		}
		if !near(dst[arm], bind[arm], 1e-5) || !near(dst[1], bind[1], 1e-5) {
			t.Errorf("%s: arm left its bind pose: %v", name, dst[arm])
		}
	}
}

func TestNewErrors(t *testing.T) {
	type edit struct {
		s, d retarget.Skeleton
		m    retarget.Mapping
		o    retarget.Options
	}
	nan := float32(math.NaN())
	bone := func(e *edit, b retarget.Bone) *retarget.Pair {
		return &e.m[slices.IndexFunc(e.m, func(p retarget.Pair) bool { return p.Bone == b })]
	}
	cases := []struct {
		name  string
		edit  func(e *edit)
		parts []string
	}{
		{"empty", func(e *edit) { e.m = nil }, []string{"empty"}},
		{"unknown bone", func(e *edit) { e.m[3].Bone = 200 }, []string{"unknown bone"}},
		{"source range", func(e *edit) { bone(e, retarget.LeftHand).Source = 900 }, []string{"LeftHand", "900"}},
		{"target range", func(e *edit) { bone(e, retarget.LeftHand).Target = -1 }, []string{"LeftHand", "-1"}},
		{"target twice", func(e *edit) { bone(e, retarget.LeftHand).Target = bone(e, retarget.RightHand).Target }, []string{`"RightHand"`, "both"}},
		{"source twice", func(e *edit) { bone(e, retarget.LeftHand).Source = bone(e, retarget.RightHand).Source }, []string{`"RightHand"`, "both"}},
		{"bone twice", func(e *edit) { bone(e, retarget.LeftHand).Bone = retarget.RightHand }, []string{"RightHand", `"LeftHand"`}},
		{"limb order", func(e *edit) {
			a, b := bone(e, retarget.LeftLowerArm), bone(e, retarget.LeftHand)
			a.Source, b.Source = b.Source, a.Source
		}, []string{"source", `"LeftForeArm"`, "not below"}},
		{"crossed limb", func(e *edit) {
			a, b := bone(e, retarget.LeftLowerArm), bone(e, retarget.RightLowerArm)
			a.Target, b.Target = b.Target, a.Target
		}, []string{"target", `"RightForeArm"`, "not below"}},
		{"inverted", func(e *edit) {
			a, b := bone(e, retarget.Neck), bone(e, retarget.Head)
			a.Source, b.Source = b.Source, a.Source
		}, []string{`"Neck"`, `"Head"`, "above"}},
		{"root below hips", func(e *edit) {
			e.m = append(e.m, retarget.Pair{Bone: retarget.Root, Source: 0, Target: bone(e, retarget.Hips).Target})
			e.m = slices.DeleteFunc(e.m, func(p retarget.Pair) bool { return p.Bone == retarget.Hips })
			e.m = append(e.m, retarget.Pair{Bone: retarget.Hips, Source: 1, Target: 0})
		}, []string{"Hips", "not below"}},
		{"no legs", func(e *edit) {
			e.m = slices.DeleteFunc(e.m, func(p retarget.Pair) bool { return p.Bone == retarget.LeftFoot || p.Bone == retarget.RightFoot })
		}, []string{"Options.Scale"}},
		{"zero scale", func(e *edit) { e.d.Joints[1].Bind.Scale[1] = 0 }, []string{"target", `"Hips"`, "positive"}},
		{"mirrored", func(e *edit) { e.s.Joints[1].Bind.Scale[0] = -1 }, []string{"source", `"Hips"`, "positive"}},
		{"uneven", func(e *edit) { e.d.Joints[1].Bind.Scale[1] = 2 }, []string{"target", `"Hips"`, "uneven"}},
		{"nan bind", func(e *edit) { e.d.Joints[4].Bind.Position[1] = nan }, []string{"target", `"Spine2"`, "finite"}},
		{"long rotation", func(e *edit) { e.s.Joints[4].Bind.Rotation.W = 3 }, []string{"source", `"Spine2"`, "rotation"}},
		{"huge", func(e *edit) {
			e.s.Joints[0].Bind.Scale = mgl32.Vec3{1e10, 1e10, 1e10}
			e.s.Joints[1].Bind.Position[1] = 1e30
		}, []string{"source", `"Hips"`, "finite"}},
		{"flat bone", func(e *edit) { e.d.Joints[find(t, e.d, "LeftHand")].Bind.Position = mgl32.Vec3{} }, []string{"target", `"LeftForeArm"`, "same place"}},
		{"flat source bone", func(e *edit) { e.s.Joints[find(t, e.s, "LeftHand")].Bind.Position = mgl32.Vec3{} }, []string{"source", `"LeftHand"`, "same place"}},
		{"parent", func(e *edit) { e.s.Joints[4].Parent = 4 }, []string{"source", `"Spine2"`, "parent"}},
		{"names", func(e *edit) { e.s.Names = e.s.Names[1:] }, []string{"source", "names"}},
		{"scale", func(e *edit) { e.o.Scale = -1 }, []string{"scale"}},
		{"align", func(e *edit) { e.o.Align.W = nan }, []string{"alignment"}},
		{"contact", func(e *edit) { e.o.Contact.Speed = -1 }, []string{"contact speed"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := edit{s: human().build(t), d: human().build(t)}
			e.m = auto(t, e.s, e.d)
			c.edit(&e)
			_, err := retarget.New(e.s, e.d, e.m, e.o)
			wantErr(t, err, c.parts...)
		})
	}
}

// Rigs without legs or hips still transfer rotations.
func TestPlainPairs(t *testing.T) {
	s := human().build(t)
	b := human()
	b.roll = .5
	d := b.build(t)
	arm, hand := find(t, s, "LeftArm"), find(t, s, "LeftHand")
	r, err := retarget.New(s, d, retarget.Mapping{{Source: arm, Target: arm}, {Source: arm, Target: hand}}, retarget.Options{})
	if err != nil || r.Scale() != 1 || r.CanPlant() {
		t.Fatal(err)
	}
	q := mgl32.QuatRotate(.7, mgl32.Vec3{0, 0, 1})
	src, dst, bind := bindPose(s), make([]mgl32.Mat4, len(d.Joints)), bindPose(d)
	src[arm] = src[arm].Mul4(q.Mat4())
	var p retarget.Plant
	r.PosePlanted(&p, retarget.Step{Ticks: 1}, src, dst, nil)
	for _, i := range []int{arm, hand} {
		if x := apart(rot(dst[i]), q.Mul(rot(bind[i]))); x > 1e-5 {
			t.Errorf("%s is %g off", d.Names[i], x)
		}
	}
}

func big(tb testing.TB) (retarget.Skeleton, retarget.Skeleton) {
	a, b := human(), human()
	a.spine, a.fingers = 5, true
	b = a
	b.legs, b.droop, b.roll, b.twists = 1.3, .8, .4, true
	s, d := a.build(tb), b.build(tb)
	for len(d.Joints) < 60 {
		d.Names = append(d.Names, "")
		d.Joints = append(d.Joints, anim.Joint{Parent: 1, Bind: anim.Identity(), InverseBind: mgl32.Ident4()})
	}
	return s, d
}

func TestRuntimeDoesNotAllocate(t *testing.T) {
	s, d := big(t)
	src := animate(t, s, "walk", cycle, true, chestOf(5, walk(false)))
	r := mustNew(t, s, d, retarget.Options{})
	pose, model, skin := play(src, 0, 9), make([]mgl32.Mat4, len(d.Joints)), make([]mgl32.Mat4, len(d.Joints))
	var p retarget.Plant
	if n := testing.AllocsPerRun(50, func() {
		r.Pose(pose, model, skin)
		r.PosePlanted(&p, retarget.Step{Ticks: 1, Turn: .01}, pose, model, skin)
	}); n != 0 {
		t.Fatal(n, "allocations")
	}
}

func BenchmarkPose60(b *testing.B) {
	s, d := big(b)
	src := animate(b, s, "walk", cycle, true, chestOf(5, walk(false)))
	r := mustNew(b, s, d, retarget.Options{})
	pose, model, skin := play(src, 0, 9), make([]mgl32.Mat4, len(d.Joints)), make([]mgl32.Mat4, len(d.Joints))
	b.Run("plain", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			r.Pose(pose, model, skin)
		}
		b.ReportMetric(float64(len(d.Joints)), "joints")
	})
	b.Run("planted", func(b *testing.B) {
		var p retarget.Plant
		b.ReportAllocs()
		for b.Loop() {
			r.PosePlanted(&p, retarget.Step{Ticks: 1, Move: mgl32.Vec3{0, 0, .02}}, pose, model, skin)
		}
	})
}

func BenchmarkBakeWalk(b *testing.B) {
	s, d := big(b)
	src := animate(b, s, "walk", cycle, true, chestOf(5, walk(true)))
	r := mustNew(b, s, d, retarget.Options{})
	for b.Loop() {
		if _, _, err := r.BakeClip(src, 0, retarget.BakeOptions{Plant: true}); err != nil {
			b.Fatal(err)
		}
	}
}
