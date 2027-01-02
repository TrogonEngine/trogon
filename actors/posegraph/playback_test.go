package posegraph_test

import (
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	anim "github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/actors/posegraph"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/render"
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
	// step checks which actors play from the table, and that the others have
	// the graph's own pose in the packet.
	step := func(shared ...bool) {
		t.Helper()
		p.Reset()
		old := slices.Clone(states)
		first, err := b.Apply(r, &p, states)
		if err != nil || first != 1 || !slices.Equal(old, states) || len(p.Joints) != 4 || len(p.Palettes) != 2 || p.Palettes[1].First != 2 {
			t.Fatal(first, err, p.Palettes)
		}
		n := 0
		for i := range states {
			if r.tracks[i].Packet == shared[i] {
				t.Fatal("actor", i, r.tracks[i])
			}
			if shared[i] {
				n++
				continue
			}
			same(t, b, &states[i], p.Joints[i*2:])
		}
		if b.Shared() != n {
			t.Fatal(b.Shared(), "shared actors, want", n)
		}
	}
	step(false, false)
	advance := func(i int, rate uint32) { b.Graph.Advance(&states[i], rate, nil) }
	advance(0, uint32(anim.One))
	advance(1, uint32(anim.One))
	advance(1, uint32(anim.One))
	step(true, true)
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
	step(true, false) // a fade costs only its own actor
	advance(1, uint32(anim.One))
	step(true, true)
	if first != r.clip || r.tracks[1].Frame != 7 {
		t.Fatal("lost endpoint", r.tracks)
	}
	advance(0, uint32(anim.One)/2)
	step(true, true)
	if r.tracks[0].Frame != 1.5 {
		t.Fatal("half a tick", r.tracks)
	}
	joints := make([]mgl32.Mat4, 2)
	r.clip.Sample(r.tracks[0], joints)
	same(t, b, &states[0], joints)

	b.Adjust = []func(anim.Pose){func(p anim.Pose) { p[1].Position[1] = 5 }}
	p.Reset()
	if _, err := b.Apply(r, &p, states); err != nil || b.Shared() != 1 || p.Joints[1][13] != 4 || p.Joints[2] != (mgl32.Mat4{}) {
		t.Fatal("adjusted pose", err, p.Joints)
	}
	p.Reset()
	if _, err = b.Apply(r, &p, nil); err != nil || r.clip != nil || len(p.Palettes) != 0 {
		t.Fatal(err)
	}
}

func same(t *testing.T, b *posegraph.Playback, s *anim.GraphState, joints []mgl32.Mat4) {
	t.Helper()
	for j, bone := range b.Graph.Rig().Joints {
		want := b.Graph.Socket(s, j).Mul4(bone.InverseBind)
		if !joints[j].ApproxEqualThreshold(want, 1e-6) {
			t.Fatal("joint", j, joints[j], want)
		}
	}
}

// A packet that already has a character keeps it, and the actors get their
// matrices from the same table on the CPU.
func TestPacketWithPalettes(t *testing.T) {
	b := machine(t, 1024)
	actors := []anim.GraphState{b.Graph.Start(), b.Graph.Start()}
	b.Graph.Advance(&actors[1], uint32(anim.One), nil)
	var p gfx.FramePacket
	_, hero := p.AddPalette(3)
	hero[2] = mgl32.Translate3D(7, 0, 0)
	r := &target{clip: new(render.PoseClip)}
	first, err := b.Apply(r, &p, actors)
	if err != nil || first != 2 || r.clip != nil || b.Shared() != 0 || p.Joints[2] != mgl32.Translate3D(7, 0, 0) {
		t.Fatal(first, err, b.Shared(), p.Joints)
	}
	for i := range actors {
		same(t, b, &actors[i], p.Joints[p.Palettes[int(first)-1+i].First:])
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
	if _, err := b.Apply(r, &p, actors); b.Shared() != 0 || err != nil || p.Joints[0][12] != 1 {
		t.Fatal("host fallback", err)
	}
	p.Reset()
	if _, err := b.Apply(r, &p, make([]anim.GraphState, gfx.MaxFrameJoints/2+1)); err == nil || len(p.Joints) != 0 {
		t.Fatal("too many actors accepted")
	}
	actors[0].Playing = 10
	if _, err := b.Apply(r, &p, actors); err == nil || len(p.Joints) != 0 {
		t.Fatal("invalid checkpoint accepted")
	}
}
