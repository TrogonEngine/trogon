package retarget_test

import (
	"fmt"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/actors/animation/retarget"
)

// legsOnly is a hips and two legs of the given length, named by pattern.
func legsOnly(length float32, hips, thigh, shin, foot string) retarget.Skeleton {
	var s retarget.Skeleton
	add := func(name string, parent int, x, y float32) {
		l := anim.Identity()
		l.Position = mgl32.Vec3{x, y, 0}
		s.Names = append(s.Names, name)
		s.Joints = append(s.Joints, anim.Joint{Parent: parent, Bind: l, InverseBind: mgl32.Ident4()})
	}
	add(hips, -1, 0, length)
	for i, side := range []string{"l", "r"} {
		top := len(s.Joints)
		add(fmt.Sprintf(thigh, side), 0, .1-.2*float32(i), 0)
		add(fmt.Sprintf(shin, side), top, 0, -length/2)
		add(fmt.Sprintf(foot, side), top+1, 0, -length/2)
	}
	return s
}

func Example() {
	source := legsOnly(1, "pelvis", "thigh_%s", "calf_%s", "foot_%s")
	target := legsOnly(1.5, "Hips", "%s_upper_leg", "%s_lower_leg", "%s_ankle")

	mapping, report, err := retarget.Auto(source, target)
	if err != nil {
		panic(err)
	}
	if err := report.Err(); err != nil {
		panic(err) // names the bones that need a hand-made pair
	}
	r, err := retarget.New(source, target, mapping, retarget.Options{})
	if err != nil {
		panic(err)
	}

	// The source walks one metre in 30 ticks with stiff legs.
	clips := &anim.Rig{Joints: source.Joints, Clips: []anim.Clip{{Name: "glide", Duration: 30}}, Tracks: [][]anim.Track{make([]anim.Track, len(source.Joints))}}
	clips.Tracks[0][0].Position = []anim.Key[mgl32.Vec3]{{Tick: 0, Value: mgl32.Vec3{0, 1, 0}}, {Tick: 30, Value: mgl32.Vec3{0, 1, 1}}}

	rig, baked, err := r.Bake(clips, nil)
	if err != nil {
		panic(err)
	}
	model := make([]mgl32.Mat4, len(rig.Joints))
	rig.Pose(anim.Clock{Time: 30 * anim.One, Started: true}, model, nil)
	fmt.Printf("%d pairs, scale %.1f\n", len(mapping), r.Scale())
	fmt.Printf("%s keeps %d of %d keys and ends at z=%.1f\n", baked[0].Clip, baked[0].Keys, baked[0].Samples, model[0][14])
	// Output:
	// 7 pairs, scale 1.5
	// glide keeps 2 of 248 keys and ends at z=1.5
}
