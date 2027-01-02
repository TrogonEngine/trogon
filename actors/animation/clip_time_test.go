package anim_test

import (
	"math"
	"testing"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/actors/animation"
)

func TestAdjacentClipKeys(t *testing.T) {
	left := math.Nextafter32(1, 0)
	r := anim.Rig{
		Joints: []anim.Joint{{Parent: -1, Bind: anim.Identity()}},
		Clips:  []anim.Clip{{Name: "Jump", Duration: 1}},
		Tracks: [][]anim.Track{{{Position: []anim.Key[mgl32.Vec3]{
			{Tick: left, Value: mgl32.Vec3{3, 0, 0}}, {Tick: 1, Value: mgl32.Vec3{9, 0, 0}},
		}}}},
		Morphs: []anim.Morph{{Name: "Blink"}},
		MorphTracks: [][][]anim.Key[float32]{{{
			{Tick: left, Value: .25, Step: true}, {Tick: 1, Value: .75},
		}}},
	}
	if err := r.Validate(); err != nil {
		t.Fatal(err)
	}
	pose, weights := r.NewPose(), r.NewMorphs()
	for _, tc := range []struct {
		time      float64
		x, weight float32
	}{
		{float64(left), 3, .25}, {(float64(left) + 1) / 2, 6, .25}, {1, 9, .75},
	} {
		r.SampleClipAt(pose, weights, 0, tc.time)
		if pose[0].Position[0] != tc.x || weights[0] != tc.weight {
			t.Fatalf("at %.12f got %v %v", tc.time, pose[0].Position, weights)
		}
	}
	if testing.AllocsPerRun(100, func() { r.SampleClipAt(pose, weights, 0, .8) }) != 0 {
		t.Fatal("allocated while sampling")
	}
}
