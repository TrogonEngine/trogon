package scene3d

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func TestXRAnchorPose(t *testing.T) {
	var stage xrStage
	stage.fit(Vec3{-300, -450, 120}, Vec3{1700, 650, 220}, .65, true)
	stage.place(mgl32.Translate3D(1, 1.5, 2), mgl32.Translate3D(-.2, .77, .5).Mul4(mgl32.HomogRotate3DZ(.3)), true)
	p, q := stage.rigidPose()
	pose := xrTranslate(p).Mul4(q.Mat4())
	for _, delta := range pose.Sub(stage.anchor) {
		if math.Abs(float64(delta)) > 1e-5 {
			t.Fatal("orientation did not survive conversion", pose, stage.anchor)
		}
	}
	base, scale := stage.pivot, stage.metres
	next := mgl32.Translate3D(.4, .1, -.5).Mul4(mgl32.HomogRotate3DY(.9)).Mul4(pose)
	if !stage.track(next) || !stage.placed || stage.pivot != base || stage.metres != scale {
		t.Fatal("changed model fit")
	}
	if !stage.spaceFromWorld().Mul4x1(base.Vec4(1)).ApproxEqualThreshold(next.Col(3), 1e-5) {
		t.Fatal("model base moved off the anchor")
	}
	if !stage.worldFromSpace().Mul4x1(next.Col(3)).ApproxEqualThreshold(base.Vec4(1), .001) {
		t.Fatal("anchor inverse")
	}
	invalid := next
	invalid[12] = float32(math.NaN())
	for _, bad := range []Mat4{{}, invalid, mgl32.Scale3D(-1, 1, 1), mgl32.Scale3D(1, 2, 1)} {
		if stage.track(bad) || stage.anchor != next {
			t.Fatal("invalid pose accepted")
		}
	}
	stage.grab(mgl32.Ident4())
	if stage.track(pose) {
		t.Fatal("tracking overrode a controller grab")
	}
}

func TestXRStage(t *testing.T) {
	head := mgl32.Translate3D(2, 1.7, 4).Mul4(mgl32.HomogRotate3DY(.45)).Mul4(mgl32.HomogRotate3DZ(.15))
	lo, hi := Vec3{-1000, -700, -300}, Vec3{1200, 950, 600}
	r := xrStage{}
	r.fit(lo, hi, 0, false)
	if !r.placed || r.spaceFromWorld() != mgl32.Ident4() {
		t.Fatal("world coordinates changed")
	}
	r.fit(lo, hi, .55, true)
	surface := mgl32.Translate3D(1, .84, 1.2).Mul4(mgl32.HomogRotate3DZ(.16))
	r.place(head, surface, true)
	m := r.spaceFromWorld()
	if r.placed || m.Mul4x1(Vec4{100, -700, 150, 1}).Sub(surface.Col(3)).Len() > 1e-5 {
		t.Fatal("base did not land on surface")
	}
	if m.Col(1).Vec3().Normalize().Sub(surface.Col(1).Vec3()).Len() > 1e-5 {
		t.Fatal("wrong surface normal")
	}
	if math.Abs(float64(m.Mul4x1(hi.Sub(lo).Vec4(0)).Len())-.55) > 1e-6 {
		t.Fatal("wrong physical size")
	}
	for _, v := range []Vec3{lo, hi, r.pivot} {
		if back := r.worldFromSpace().Mul4x1(m.Mul4x1(v.Vec4(1))).Vec3(); back.Sub(v).Len() > .005 {
			t.Fatal("round trip", v, back)
		}
	}
	grip := mgl32.Translate3D(0, 1.2, -.2)
	rotate := mgl32.HomogRotate3DY(.4).Mul4(mgl32.Translate3D(.25, .02, 0))
	r.grab(grip)
	r.follow(rotate.Mul4(grip))
	if !r.placed || !r.spaceFromWorld().ApproxEqualThreshold(rotate.Mul4(m), 1e-5) {
		t.Fatal("grip moved model in wrong coordinates")
	}
	r.fit(lo, hi, 1.3, false)
	r.place(head, Mat4{}, false)
	if r.anchor.Col(1) != (Vec4{0, 1, 0, 0}) {
		t.Fatal("head roll tilted model")
	}
	proj := mgl32.Frustum(-.056, .062, -.04, .07, .05, 200)
	left := head.Mul4(mgl32.Translate3D(-.032, 0, 0))
	right := head.Mul4(mgl32.Translate3D(.032, 0, 0))
	a, b := r.camera(left, proj), r.camera(right, proj)
	if math.Abs(float64(a.Position.Sub(b.Position).Len()*r.metres)-.064) > 1e-5 {
		t.Fatal("eye separation")
	}
	for _, eye := range []Mat4{left, right} {
		vp := proj.Mul4(eye.Inv()).Mul4(r.spaceFromWorld())
		if !frustum(vp).contains(lo, hi) {
			t.Fatal("model culled")
		}
	}
}

func TestXRRay(t *testing.T) {
	s := New().Scene()
	s.Camera = Camera{Position: Vec3{0, 0, -10}, Target: Vec3{0, 0, -20}, FOV: 45, Near: 5}
	saved := s.Camera
	g := Box(2, 2, 2)
	for _, z := range []float32{-4, 0} {
		o := Mesh(g, nil)
		o.Position = Vec3{2, 1, z}
		o.Scale = Vec3{-1, 1, 1}
		s.Add(o)
	}
	h, ok := s.RaycastRay(Vec3{2, 1, 3}, Vec3{0, 0, -5})
	if !ok || h.Distance != 2 || h.Point != (Vec3{2, 1, 1}) || h.Normal[2] < .99 {
		t.Fatal(h)
	}
	h.Object.Hidden = true
	if h, ok := s.RaycastRay(Vec3{2, 1, 3}, Vec3{0, 0, -1}); !ok || h.Distance != 6 {
		t.Fatal(h)
	}
	for _, d := range []Vec3{{}, {float32(math.NaN()), 0, -1}, {1, 0, 0}} {
		if _, ok := s.RaycastRay(Vec3{2, 1, 3}, d); ok {
			t.Fatal("unexpected hit", d)
		}
	}
	if s.Camera != saved {
		t.Fatal("ray changed desktop camera")
	}
}

func TestXRHand(t *testing.T) {
	hand := xrHand()
	var joints [25]Vec4
	joints[0] = Vec4{0, .5, 0, .01}
	joints[4] = Vec4{.1, .45, 0, .008}
	joints[5] = Vec4{.02, .52, 0, .009}
	joints[6] = Vec4{.03, .57, 0, .008}
	xrJoints(hand, joints)
	index := hand.children[29]
	if index.Hidden || index.Position.Sub(Vec3{.01, .51, 0}).Len() > 1e-6 {
		t.Fatal("wrong finger root")
	}
	if !hand.children[28].Hidden || hand.children[30].Hidden {
		t.Fatal("incorrect hand tracking state")
	}
	joints[5] = Vec4{}
	xrJoints(hand, joints)
	if !index.Hidden || !hand.children[5].Hidden || !hand.children[30].Hidden {
		t.Fatal("untracked joint retained")
	}
}
