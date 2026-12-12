package anim_test

import (
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/plugins/anim"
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
