package anim_test

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/foundation/core"
)

func batch(tb testing.TB) (*core.Pool, []anim.Instance) {
	tb.Helper()
	g := core.NewTaskGroup(tb.Context(), "sample", nil)
	tb.Cleanup(func() {
		if err := g.Shutdown(5 * time.Second); err != nil {
			tb.Error(err)
		}
	})
	pool, err := core.NewPool(g, 4)
	if err != nil {
		tb.Fatal(err)
	}
	const bones = 45
	r := &anim.Rig{Joints: make([]anim.Joint, bones), Clips: []anim.Clip{{Name: "walk", Duration: 30, Loop: true}}, Tracks: [][]anim.Track{make([]anim.Track, bones)}}
	for i := range r.Joints {
		l := anim.Identity()
		l.Position = mgl32.Vec3{.01, .02, 0}
		r.Joints[i] = anim.Joint{Parent: (i+1)/2 - 1, Bind: l, InverseBind: mgl32.Ident4()}
		r.Tracks[0][i].Rotation = []anim.Key[mgl32.Quat]{{Tick: 0, Value: mgl32.QuatIdent()}, {Tick: 15, Value: mgl32.QuatRotate(.6, mgl32.Vec3{1, 0, 0})}, {Tick: 30, Value: mgl32.QuatIdent()}}
	}
	if err := r.Validate(); err != nil {
		tb.Fatal(err)
	}
	items := make([]anim.Instance, 64)
	for i := range items {
		items[i] = anim.Instance{Rig: r, Clock: anim.Clock{Time: uint64(i%30) * anim.One, Started: true}, Model: make([]mgl32.Mat4, bones), Skin: make([]mgl32.Mat4, bones), Visible: true}
	}
	return pool, items
}

func TestVisiblePoseAndSocket(t *testing.T) {
	pool, items := batch(t)
	items[3].Visible = false
	var b anim.Batch
	if b.Sample(pool, items) != 63 || items[3].Model[0] != (mgl32.Mat4{}) {
		t.Fatal("sampled hidden character")
	}
	for _, v := range items {
		if v.Visible && !v.Rig.Socket(v.Clock, 44).ApproxEqualThreshold(v.Skin[44], 1e-5) {
			t.Fatal("chain and full pose disagree")
		}
	}
}

func TestPoseAtSubtickBeforeKey(t *testing.T) {
	// At tick 300 the last 16.16 time before the key rounds up in float32.
	r := anim.Rig{
		Joints: []anim.Joint{{Parent: -1, Bind: anim.Identity()}},
		Clips:  []anim.Clip{{Name: "step", Duration: 300}},
		Tracks: [][]anim.Track{{{
			Position: []anim.Key[mgl32.Vec3]{
				{Tick: 299, Step: true},
				{Tick: 300, Value: mgl32.Vec3{1, 0, 0}},
			},
			Scale: []anim.Key[mgl32.Vec3]{
				{Tick: 299, Value: mgl32.Vec3{1, 1, 1}},
				{Tick: 300, Value: mgl32.Vec3{2, 1, 1}},
			},
		}}},
		Morphs: []anim.Morph{{Name: "blink"}},
		MorphTracks: [][][]anim.Key[float32]{{{
			{Tick: 299, Step: true}, {Tick: 300, Value: 1},
		}}},
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	var c anim.Clock
	c.Advance(r.Clips, 0, uint32(300*anim.One-1), nil)
	weights := r.NewMorphs()
	r.SampleMorphs(weights, c)
	if m := r.Socket(c, 0); m[12] != 0 || m[0] != 2-1/float32(anim.One) || weights[0] != 0 {
		t.Errorf("before key: position %v, scale %v, morph %v", m[12], m[0], weights[0])
	}
	c.Advance(r.Clips, 0, 1, nil)
	r.SampleMorphs(weights, c)
	if m := r.Socket(c, 0); m[12] != 1 || m[0] != 2 || weights[0] != 1 {
		t.Errorf("at key: position %v, scale %v, morph %v", m[12], m[0], weights[0])
	}
}

func BenchmarkSample64(b *testing.B) {
	pool, items := batch(b)
	var batch anim.Batch
	batch.Sample(pool, items)
	b.ReportAllocs()
	for b.Loop() {
		batch.Sample(pool, items)
	}
}
func BenchmarkSocket(b *testing.B) {
	_, items := batch(b)
	v := items[5]
	b.ReportAllocs()
	for b.Loop() {
		v.Rig.Socket(v.Clock, 44)
	}
}
