package anim_test

import (
	"math"
	"math/rand/v2"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
)

const (
	armature = iota
	pelvis
	spine
	neck
	head
	leftHip
	leftKnee
	leftAnkle
	rightHip
	rightKnee
	rightAnkle
	leftShoulder
	leftElbow
	leftHand
	joints
)

const (
	leftStep  = 1
	rightStep = 2
	land      = 3
)

var ahead = mgl32.Vec3{0, 0, 1}

func turned(angle float32, axis mgl32.Vec3) mgl32.Quat { return mgl32.QuatRotate(angle, axis) }

// human faces +Z with its soles on Y zero. The armature is rotated like a
// Z-up export, so root motion must work in model space.
func human(tb testing.TB) *anim.Rig {
	tb.Helper()
	r := &anim.Rig{Joints: make([]anim.Joint, joints)}
	put := func(i, parent int, x, y, z float32) {
		l := anim.Identity()
		l.Position = mgl32.Vec3{x, y, z}
		r.Joints[i] = anim.Joint{Parent: parent, Bind: l, InverseBind: mgl32.Ident4()}
	}
	put(armature, -1, 0, 0, 0)
	r.Joints[armature].Bind.Rotation = turned(-math.Pi/2, mgl32.Vec3{1, 0, 0})
	put(pelvis, armature, 0, 0, .95)
	r.Joints[pelvis].Bind.Rotation = turned(math.Pi/2, mgl32.Vec3{1, 0, 0})
	put(spine, pelvis, 0, .2, 0)
	put(neck, spine, 0, .35, 0)
	put(head, neck, 0, .15, 0)
	put(leftHip, pelvis, .1, 0, 0)
	put(leftKnee, leftHip, 0, -.45, .02)
	put(leftAnkle, leftKnee, 0, -.4, -.02)
	put(rightHip, pelvis, -.1, 0, 0)
	put(rightKnee, rightHip, 0, -.45, .02)
	put(rightAnkle, rightKnee, 0, -.4, -.02)
	put(leftShoulder, spine, .2, .3, 0)
	put(leftElbow, leftShoulder, .28, 0, -.02)
	put(leftHand, leftElbow, .25, 0, .02)

	clip := func(name string, duration uint16, loop bool, events ...anim.Marker) []anim.Track {
		r.Clips = append(r.Clips, anim.Clip{Name: name, Duration: duration, Loop: loop, Events: events})
		r.Tracks = append(r.Tracks, make([]anim.Track, joints))
		return r.Tracks[len(r.Tracks)-1]
	}
	swing := func(t []anim.Track, joint int, end uint16, angles ...float32) {
		for i, a := range angles {
			t[joint].Rotation = append(t[joint].Rotation, anim.Key[mgl32.Quat]{Tick: float32(end) * float32(i) / float32(len(angles)-1), Value: turned(a, mgl32.Vec3{1, 0, 0})})
		}
	}
	move := func(t []anim.Track, end uint16, distance, rise float32) {
		b := r.Joints[pelvis].Bind.Position
		// Model +Z is the armature's -Y.
		t[pelvis].Position = []anim.Key[mgl32.Vec3]{{Tick: 0, Value: b}, {Tick: float32(end) / 2, Value: b.Add(mgl32.Vec3{0, -distance / 2, rise})}, {Tick: float32(end), Value: b.Add(mgl32.Vec3{0, -distance, 0})}}
	}
	swing(clip("idle", 60, true), neck, 60, 0, .05, 0)
	walk := clip("walk", 40, true, anim.Marker{Tick: 8, ID: leftStep}, anim.Marker{Tick: 28, ID: rightStep})
	swing(walk, leftHip, 40, -.4, .4, -.4)
	swing(walk, rightHip, 40, .4, -.4, .4)
	swing(walk, leftKnee, 40, .1, .7, .1)
	move(walk, 40, 1, .04)
	run := clip("run", 24, true, anim.Marker{Tick: 6, ID: leftStep}, anim.Marker{Tick: 18, ID: rightStep})
	swing(run, leftHip, 24, -.8, .8, -.8)
	swing(run, rightHip, 24, .8, -.8, .8)
	swing(run, leftKnee, 24, .2, 1.4, .2)
	move(run, 24, 1.8, .08)
	jump := clip("jump", 10, false, anim.Marker{Tick: 10, ID: land})
	swing(jump, leftHip, 10, 0, -.9, 0)
	swing(clip("wave", 30, true), leftShoulder, 30, 0, 1.2, 0)
	strafe := clip("strafe", 32, true, anim.Marker{Tick: 4, ID: leftStep}, anim.Marker{Tick: 20, ID: rightStep})
	swing(strafe, rightHip, 32, .2, -.2, .2)
	if err := r.Validate(); err != nil {
		tb.Fatal(err)
	}
	return r
}

func locomotion() anim.GraphSpec {
	return anim.GraphSpec{
		Parameters: []anim.Parameter{{Name: "speed", Kind: anim.FloatParam}, {Name: "grounded", Kind: anim.BoolParam, Value: 1}, {Name: "jump", Kind: anim.TriggerParam}},
		Spaces:     []anim.BlendSpace{{Name: "gait", X: "speed", Points: []anim.BlendPoint{{Clip: "walk", X: 1}, {Clip: "run", X: 3}}}},
		States:     []anim.State{{Name: "idle", Clip: "idle"}, {Name: "move", Space: "gait"}, {Name: "jump", Clip: "jump"}},
		Transitions: []anim.Transition{
			{To: "jump", Fade: 3, When: []anim.Condition{{Param: "jump", Op: anim.Set}}, Interrupt: anim.InterruptNever},
			{From: "idle", To: "move", Fade: 6, When: []anim.Condition{{Param: "speed", Op: anim.Above, Value: .1}}},
			{From: "move", To: "idle", Fade: 8, When: []anim.Condition{{Param: "speed", Op: anim.Below, Value: .1}}},
			{From: "jump", To: "idle", Fade: 4, Exit: 10, When: []anim.Condition{{Param: "grounded", Op: anim.Set}}},
		},
		Entry: "idle",
		Root:  anim.Root{Joint: pelvis, Mode: anim.RootPlanar},
	}
}

func compile(tb testing.TB, s anim.GraphSpec, r *anim.Rig) *anim.Graph {
	tb.Helper()
	g, err := s.Compile(r)
	if err != nil {
		tb.Fatal(err)
	}
	return g
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func near(a, b, tolerance float32) bool { return mgl32.Abs(a-b) <= tolerance }

func sameVec(a, b mgl32.Vec3, tolerance float32) bool { return a.Sub(b).Len() <= tolerance }

// sameTurn compares rotations, where q and -q are one.
func sameTurn(a, b mgl32.Quat, tolerance float32) bool {
	if a.Dot(b) < 0 {
		b = b.Scale(-1)
	}
	return a.Sub(b).Len() <= tolerance
}

func samePose(tb testing.TB, got, want anim.Pose, tolerance float32) {
	tb.Helper()
	for i := range want {
		if !sameVec(got[i].Position, want[i].Position, tolerance) || !sameVec(got[i].Scale, want[i].Scale, tolerance) || !sameTurn(got[i].Rotation, want[i].Rotation, tolerance) {
			tb.Fatalf("joint %d is %v, want %v", i, got[i], want[i])
		}
	}
}

func sound(tb testing.TB, p anim.Pose) {
	tb.Helper()
	for i, l := range p {
		for _, f := range []float32{l.Position[0], l.Position[1], l.Position[2], l.Scale[0], l.Scale[1], l.Scale[2], l.Rotation.W, l.Rotation.V[0], l.Rotation.V[1], l.Rotation.V[2]} {
			if math.IsNaN(float64(f)) || math.IsInf(float64(f), 0) {
				tb.Fatalf("joint %d is %v", i, l)
			}
		}
		if !near(l.Rotation.Len(), 1, 1e-4) {
			tb.Fatalf("joint %d has rotation length %v", i, l.Rotation.Len())
		}
	}
}

func randomPose(r *anim.Rig, rng *rand.Rand) anim.Pose {
	p := r.NewPose()
	for i := range p {
		axis := mgl32.Vec3{float32(rng.NormFloat64()), float32(rng.NormFloat64()), float32(rng.NormFloat64()) + .01}.Normalize()
		p[i].Rotation = p[i].Rotation.Mul(turned(float32(rng.Float64()*6-3), axis)).Normalize()
		p[i].Position = p[i].Position.Add(mgl32.Vec3{rng.Float32() * .05, rng.Float32() * .05, rng.Float32() * .05})
	}
	return p
}
