package retarget_test

import (
	"math"
	"reflect"
	"testing"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/actors/animation/retarget"
	"github.com/trogonengine/trogon/foundation/core/contracts/assets"
)

func TestDeterminism(t *testing.T) {
	run := func() (*anim.Rig, []retarget.Baked) {
		s, d := human().build(t), giant().build(t)
		src := animate(t, s, "walk", cycle, true, chestOf(3, walk(true)))
		out, reports, err := mustNew(t, s, d, retarget.Options{}).Bake(src, []retarget.BakeOptions{{Plant: true}})
		if err != nil {
			t.Fatal(err)
		}
		return out, reports
	}
	rig, report := run()
	for range 3 {
		if r, p := run(); !reflect.DeepEqual(r, rig) || !reflect.DeepEqual(p, report) {
			t.Fatal("two runs differ")
		}
	}
}

// The bound covers the whole pose, however tight or loose it is.
func TestReductionBound(t *testing.T) {
	b := giant()
	b.fingers = true
	s, d := human().build(t), b.build(t)
	src := animate(t, s, "dance", 60, true, chestOf(3, dance))
	r := mustNew(t, s, d, retarget.Options{})
	last := math.MaxInt
	for _, tol := range []float32{1e-9, 1e-4, 1e-3, 1e-2, 1e-1} {
		_, p, err := r.BakeClip(src, 0, retarget.BakeOptions{Distance: tol, Angle: 2 * tol})
		if err != nil {
			t.Fatal(err)
		}
		if tol > 1e-9 && (p.Distance > tol || p.Angle > 2*tol) || p.Distance > 1e-5 && p.Distance > tol {
			t.Errorf("bound %g: %+v", tol, p)
		}
		if tol == 1e-9 && p.Keys != p.Samples {
			t.Errorf("a bound below rounding dropped keys: %+v", p)
		}
		if p.Keys > last {
			t.Errorf("bound %g needs %d keys, a tighter one %d", tol, p.Keys, last)
		}
		last = p.Keys
	}
	if last > 600 {
		t.Errorf("%d keys at a 10 cm bound", last)
	}
}

func TestStillTracksNeedNoKeys(t *testing.T) {
	s, d := human().build(t), giant().build(t)
	src := animate(t, s, "still", 30, false, func(float32) (map[string]mgl32.Quat, mgl32.Vec3) {
		return map[string]mgl32.Quat{"Head": mgl32.QuatRotate(.5, mgl32.Vec3{0, 1, 0})}, mgl32.Vec3{}
	})
	tracks, p, err := mustNew(t, s, d, retarget.Options{}).BakeClip(src, 0, retarget.BakeOptions{})
	if err != nil || p.Keys != 1 || len(tracks[find(t, d, "Head")].Rotation) != 1 {
		t.Fatalf("%v %+v", err, p)
	}
}

// Stepped source keys jump at their tick and not before it.
func TestStepsStaySharp(t *testing.T) {
	s, d := human().build(t), giant().build(t)
	for _, when := range []float32{10, 10.3, 400.7} {
		src := &anim.Rig{Joints: s.Joints, Clips: []anim.Clip{{Name: "step", Duration: 500}}, Tracks: [][]anim.Track{make([]anim.Track, len(s.Joints))}}
		head := find(t, s, "Head")
		turn := mgl32.QuatRotate(1, mgl32.Vec3{0, 1, 0})
		src.Tracks[0][head].Rotation = []anim.Key[mgl32.Quat]{{Tick: 0, Value: mgl32.QuatIdent(), Step: true}, {Tick: when, Value: turn}}
		out, _, err := mustNew(t, s, d, retarget.Options{}).Bake(src, nil)
		if err != nil {
			t.Fatal(err)
		}
		i := find(t, d, "Head")
		turned := func(tick float32) float64 { return apart(rot(play(out, 0, tick)[i]), rot(bindPose(d)[i])) }
		if a, b := turned(when-.01), turned(when+.01); a > 1e-3 || math.Abs(b-1) > 1e-3 {
			t.Errorf("step at %g: turned %g before, %g after", when, a, b)
		}
	}
}

func TestBakeErrors(t *testing.T) {
	s, d := human().build(t), giant().build(t)
	r := mustNew(t, s, d, retarget.Options{})
	fresh := func() *anim.Rig { return animate(t, s, "walk", 4, false, chestOf(3, walk(true))) }
	nan := float32(math.NaN())
	for _, c := range []struct {
		name  string
		edit  func(*anim.Rig, *retarget.BakeOptions)
		parts []string
	}{
		{"rig", func(r *anim.Rig, _ *retarget.BakeOptions) { r.Clips[0].Duration = 0 }, []string{"clip"}},
		{"joints", func(r *anim.Rig, _ *retarget.BakeOptions) {
			r.Joints, r.Tracks[0] = r.Joints[:5], r.Tracks[0][:5]
		}, []string{"walk", "5 joints"}},
		{"parent", func(r *anim.Rig, _ *retarget.BakeOptions) {
			r.Joints = append([]anim.Joint(nil), r.Joints...)
			r.Joints[3].Parent = 0
		}, []string{"walk", `"Spine1"`}},
		{"nan key", func(r *anim.Rig, _ *retarget.BakeOptions) { r.Tracks[0][6].Rotation[2].Value.W = nan }, []string{"walk", `"Head"`, "tick"}},
		{"distance", func(_ *anim.Rig, o *retarget.BakeOptions) { o.Distance = -1 }, []string{"walk", "-1"}},
		{"angle", func(_ *anim.Rig, o *retarget.BakeOptions) { o.Angle = nan }, []string{"walk", "NaN"}},
		{"travel", func(_ *anim.Rig, o *retarget.BakeOptions) { o.Travel[1] = nan }, []string{"walk", "travel"}},
	} {
		src, o := fresh(), retarget.BakeOptions{}
		c.edit(src, &o)
		_, _, err := r.Bake(src, []retarget.BakeOptions{o})
		t.Run(c.name, func(t *testing.T) { wantErr(t, err, c.parts...) })
	}
	_, _, err := r.Bake(fresh(), []retarget.BakeOptions{})
	wantErr(t, err, "0 bake options")
	_, _, err = r.BakeClip(fresh(), 7, retarget.BakeOptions{})
	wantErr(t, err, "no clip 7")
	plain, err := retarget.New(s, d, retarget.Mapping{{Source: 3, Target: 3}}, retarget.Options{})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = plain.BakeClip(fresh(), 0, retarget.BakeOptions{Plant: true})
	wantErr(t, err, "walk", "both legs")
	long := fresh()
	long.Clips[0].Duration = math.MaxUint16
	for i := range long.Tracks[0] {
		for k := range 40000 {
			long.Tracks[0][i].Scale = append(long.Tracks[0][i].Scale, anim.Key[mgl32.Vec3]{Tick: float32(k) + float32(i+1)/128, Value: mgl32.Vec3{1, 1, 1}})
		}
	}
	_, _, err = r.BakeClip(long, 0, retarget.BakeOptions{})
	wantErr(t, err, "walk", "samples")
}

func model(s retarget.Skeleton) *assets.Model {
	m := &assets.Model{Name: "target"}
	for i, j := range s.Joints {
		q := j.Bind.Rotation
		m.Nodes = append(m.Nodes, assets.ModelNode{Name: s.Names[i], Parent: int32(j.Parent), Translation: j.Bind.Position, Rotation: [4]float32{q.V[0], q.V[1], q.V[2], q.W}, Scale: j.Bind.Scale})
	}
	return m
}

// A clip-less target model takes the baked clips, survives its file format and
// plays the same through anim.FromModel.
func TestModelRoundTrip(t *testing.T) {
	s, want := human().build(t), giant().build(t)
	m := model(want)
	m.Nodes = append(m.Nodes, assets.ModelNode{Name: "Head", Parent: 0, Rotation: [4]float32{0, 0, 0, 1}, Scale: [3]float32{1, 1, 1}, Mesh: assets.MustParseGUID("6f1d2a3b-0000-4000-8000-000000000001")})
	b := assets.Binding{Node: uint32(len(want.Joints)), Vertices: []assets.Influence{{Weights: [4]float32{1}}}}
	for i, j := range want.Joints {
		b.Joints, b.InverseBind = append(b.Joints, uint32(i)), append(b.InverseBind, j.InverseBind)
	}
	m.Bindings = []assets.Binding{b}
	d, err := retarget.SkeletonOf(m, 0)
	if err != nil {
		t.Fatal(err)
	}
	if d.Names[len(want.Joints)] != "" {
		t.Error("the mesh called Head kept its name")
	}
	if !reflect.DeepEqual(d.Names[:len(want.Joints)], want.Names) || d.Joints[4].InverseBind != want.Joints[4].InverseBind {
		t.Error("skeleton changed on the way through the model")
	}
	out, reports, err := mustNew(t, s, d, retarget.Options{}).Bake(animate(t, s, "walk", cycle, true, chestOf(3, walk(true))), nil)
	if err != nil {
		t.Fatal(err)
	}
	channels, err := retarget.Channels(out.Tracks[0])
	if err != nil {
		t.Fatal(err)
	}
	m.Animations = []assets.Animation{{Name: reports[0].Clip, Duration: out.Clips[0].Duration, Channels: channels}}
	_, back, err := assets.DecodeModel(assets.EncodeModel(assets.GUID{1}, m), assets.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	rig, err := anim.FromModel(back, 0)
	if err != nil {
		t.Fatal(err)
	}
	for k := float32(0); k <= cycle; k += 9.5 {
		if !reflect.DeepEqual(play(rig, 0, k), play(out, 0, k)) {
			t.Fatalf("tick %g differs", k)
		}
	}
	if _, err := retarget.SkeletonOf(m, 4); err == nil {
		t.Error("accepted a missing binding")
	}
	if d, err := retarget.SkeletonOf(m, -1); err != nil || d.Joints[4].InverseBind != mgl32.Ident4() {
		t.Error(err)
	}
	m.Nodes[2].Parent = 9
	if _, err := retarget.SkeletonOf(m, -1); err == nil {
		t.Error("accepted a broken model")
	}
	mixed := []anim.Track{{}, {Scale: []anim.Key[mgl32.Vec3]{{Step: true}, {Tick: 1}}}}
	_, err = retarget.Channels(mixed)
	wantErr(t, err, "joint 1")
}
