package scene2d

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
)

func near2(a, b float32) bool { return abs(a-b) < 1e-3 }

func TestClip(t *testing.T) {
	rest := []Bone{{Parent: -1, Sprite: -1, Angle: 1}, {Parent: 0, Sprite: -1, Offset: mgl32.Vec2{2, 0}}}
	c := Clip{Seconds: 2, Loop: true, Tracks: []BoneTrack{
		{Bone: 1, Keys: []BoneKey{{At: .5, Angle: 1, Even: true}, {At: 1.5, Angle: 3, Offset: mgl32.Vec2{0, 4}, Even: true}}},
		{Bone: 9, Keys: []BoneKey{{Angle: 5}}},
	}}
	var pose []Bone
	for _, k := range []struct{ at, angle, y float32 }{{.5, 1, 0}, {1, 2, 2}, {1.5, 3, 4}, {0, 2, 2}, {3, 2, 2}, {-1, 2, 2}, {2, 2, 2}} {
		pose = c.Pose(pose, rest, k.at)
		if !near2(pose[1].Angle, k.angle) || !near2(pose[1].Offset[1], k.y) || pose[1].Offset[0] != 2 || pose[0].Angle != 1 {
			t.Errorf("at %v: %+v", k.at, pose)
		}
	}
	c.Loop = false
	if pose = c.Pose(pose, rest, 9); pose[1].Angle != 3 {
		t.Errorf("after the end: %+v", pose[1])
	}
	if pose = c.Pose(pose, rest, 0); pose[1].Angle != 1 {
		t.Errorf("before the first key: %+v", pose[1])
	}
	c.Tracks[0].Keys[0].Hold = true
	if pose = c.Pose(pose, rest, 1.4); pose[1].Angle != 1 {
		t.Errorf("held: %+v", pose[1])
	}
	a, b := []Bone{{Angle: 3}}, []Bone{{Angle: -3, Offset: mgl32.Vec2{2, 0}}}
	MixBones(a, b, .5)
	if !near2(a[0].Angle, math.Pi) || a[0].Offset[0] != 1 {
		t.Errorf("the long way round: %+v", a[0])
	}
}

func TestReach(t *testing.T) {
	root := mgl32.Vec2{5, 5}
	for _, bend := range []bool{false, true} {
		for _, point := range []mgl32.Vec2{{8, 9}, {3, 7}, {30, 5}} {
			bones := []Bone{{Parent: -1, Sprite: -1, Angle: .4}, {Parent: 0, Sprite: -1, Offset: mgl32.Vec2{1, 1}}, {Parent: 1, Sprite: 0, Offset: mgl32.Vec2{0, 3}}}
			tip := mgl32.Vec2{0, 2.5}
			ReachBones(bones, root, 1, 2, tip, point, bend)
			// The end of the lower bone, through a sprite of no size.
			s := Scene{Sprites: []Sprite{{}}}
			bones[2].Pivot = tip.Mul(-1)
			if err := s.Pose(bones, root); err != nil {
				t.Fatal(err)
			}
			got := mgl32.Vec2{s.Sprites[0].Rect.X, s.Sprites[0].Rect.Y}
			joint := root.Add(turn2(mgl32.Vec2{1, 1}, .4))
			want := point
			if d := point.Sub(joint); d.Len() > 5.5 {
				want = joint.Add(d.Normalize().Mul(5.5))
			}
			if got.Sub(want).Len() > 1e-2 {
				t.Errorf("bend %v to %v: reaches %v, want %v", bend, point, got, want)
			}
		}
	}
}
