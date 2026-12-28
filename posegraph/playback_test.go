package posegraph_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	anim "github.com/trogonengine/trogon/animation"
	"github.com/trogonengine/trogon/core/contracts/gfx"
	"github.com/trogonengine/trogon/posegraph"
	"github.com/trogonengine/trogon/render"
)

type target struct {
	clip   *render.PoseClip
	tracks []render.PoseTrack
	fail   bool
}

func (t *target) SetPosePlayback(c *render.PoseClip, tracks []render.PoseTrack) error {
	if t.fail {
		return errors.New("renderer closed")
	}
	t.clip, t.tracks = c, slices.Clone(tracks)
	return nil
}

func machine(t *testing.T, budget uint64) *posegraph.Playback {
	t.Helper()
	rig := &anim.Rig{
		Joints: []anim.Joint{
			{Parent: -1, Bind: anim.Identity(), InverseBind: mgl32.Ident4()},
			{Parent: 0, Bind: anim.Identity(), InverseBind: mgl32.Translate3D(0, -1, 0)},
		},
		Clips: []anim.Clip{{Name: "step", Duration: 4}, {Name: "rest", Duration: 2}},
		Tracks: [][]anim.Track{
			{{Position: []anim.Key[mgl32.Vec3]{{Tick: 0}, {Tick: 4, Value: mgl32.Vec3{4, 0, 0}}}}, {}},
			{{}, {Position: []anim.Key[mgl32.Vec3]{{Tick: 0, Value: mgl32.Vec3{0, 2, 0}}}}},
		},
	}
	spec := anim.GraphSpec{Entry: "a", States: []anim.State{{Name: "a", Clip: "step"}, {Name: "b", Clip: "rest"}}, Transitions: []anim.Transition{{From: "a", To: "b", Exit: 2, Fade: 2}}}
	b, err := posegraph.Compile(spec, rig, budget)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestSharedTableAndTransition(t *testing.T) {
	b := machine(t, 1024)
	states := []anim.GraphState{b.Graph.Start(), b.Graph.Start()}
	var p gfx.FramePacket
	r := new(target)
	step := func(shared bool) {
		t.Helper()
		p.Reset()
		old := slices.Clone(states)
		got, err := b.Apply(r, &p, states)
		if err != nil || got != shared || !slices.Equal(old, states) || len(p.Joints) != 4 || len(p.Palettes) != 2 || p.Palettes[1].First != 2 {
			t.Fatal(got, err, p.Palettes)
		}
		if shared {
			return
		}
		if r.clip != nil || len(r.tracks) != 0 {
			t.Fatal("stale clip")
		}
		for i := range states {
			for j, bone := range b.Graph.Rig().Joints {
				want := b.Graph.Socket(&states[i], j).Mul4(bone.InverseBind)
				if p.Joints[i*2+j] != want {
					t.Fatal(i, j, p.Joints[i*2+j], want)
				}
			}
		}
	}
	step(false)
	advance := func(i int, rate uint32) { b.Graph.Advance(&states[i], rate, nil) }
	advance(0, uint32(anim.One))
	advance(1, uint32(anim.One))
	advance(1, uint32(anim.One))
	step(true)
	var expected []mgl32.Mat4
	for i := range 5 {
		root := mgl32.Translate3D(float32(i), 0, 0)
		expected = append(expected, root, root.Mul4(mgl32.Translate3D(0, -1, 0)))
	}
	for range 3 {
		expected = append(expected, mgl32.Ident4(), mgl32.Translate3D(0, 1, 0))
	}
	clip, err := render.NewPoseClip(2, expected)
	if err != nil || !reflect.DeepEqual(r.clip, clip) || r.tracks[0].Frame != 1 || r.tracks[1].Frame != 2 {
		t.Fatal("baked samples differ", r.tracks, err)
	}
	first := r.clip
	advance(1, uint32(anim.One))
	step(false)
	advance(1, uint32(anim.One))
	step(true)
	if first != r.clip || r.tracks[1].Frame != 7 {
		t.Fatal("lost endpoint", r.tracks)
	}
	advance(0, uint32(anim.One)/2)
	step(false)
	p.Reset()
	if _, err = b.Apply(r, &p, nil); err != nil || r.clip != nil || len(p.Palettes) != 0 {
		t.Fatal(err)
	}
}

func TestPlaybackGuardAndFallback(t *testing.T) {
	b := machine(t, 0)
	actors := []anim.GraphState{b.Graph.Start()}
	b.Graph.Advance(&actors[0], uint32(anim.One), nil)
	var p gfx.FramePacket
	r := &target{fail: true}
	if _, err := b.Apply(r, &p, actors); err == nil || len(p.Joints) != 0 {
		t.Fatal("partial failed update")
	}
	r.fail = false
	if shared, err := b.Apply(r, &p, actors); shared || err != nil || p.Joints[0][12] != 1 {
		t.Fatal("host fallback", err)
	}
	if _, err := b.Apply(r, &p, actors); err == nil {
		t.Fatal("overwrote another palette")
	}
	p.Reset()
	actors[0].Playing = 10
	if _, err := b.Apply(r, &p, actors); err == nil || len(p.Joints) != 0 {
		t.Fatal("invalid checkpoint accepted")
	}
}
