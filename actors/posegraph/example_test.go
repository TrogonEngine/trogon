package posegraph_test

import (
	"fmt"

	"github.com/go-gl/mathgl/mgl32"
	anim "github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/actors/posegraph"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

// Three guards walk. One of them is stopping, so it has a pose of its own for
// a moment. The hero has another skeleton in the same frame.
func ExamplePlayback_Apply() {
	rig := &anim.Rig{
		Joints: []anim.Joint{{Parent: -1, Bind: anim.Identity(), InverseBind: mgl32.Ident4()}},
		Clips:  []anim.Clip{{Name: "walk", Duration: 30, Loop: true}, {Name: "stand", Duration: 60, Loop: true}},
		Tracks: [][]anim.Track{{{}}, {{}}},
	}
	playback, err := posegraph.Compile(anim.GraphSpec{
		Entry:       "walk",
		Parameters:  []anim.Parameter{{Name: "stop", Kind: anim.TriggerParam}},
		States:      []anim.State{{Name: "walk", Clip: "walk"}, {Name: "stand", Clip: "stand"}},
		Transitions: []anim.Transition{{From: "walk", To: "stand", When: []anim.Condition{{Param: "stop", Op: anim.Set}}, Fade: 8}},
	}, rig, 1<<20)
	if err != nil {
		fmt.Println(err)
		return
	}
	stop, _ := playback.Graph.Trigger("stop")
	guards := []anim.GraphState{playback.Graph.Start(), playback.Graph.Start(), playback.Graph.Start()}
	for tick := range 10 {
		if tick == 6 {
			guards[1].Fire(stop)
		}
		for i := range guards {
			playback.Graph.Advance(&guards[i], uint32(anim.One), nil)
		}
	}

	var packet gfx.FramePacket
	renderer := new(target) // a *render.Renderer in a game
	first, err := playback.Apply(renderer, &packet, guards)
	hero, _ := packet.AddPalette(40)
	fmt.Println("guards from palette", first, "and the hero has", hero, err)
	fmt.Println(playback.Shared(), "of", len(guards), "from the table")
	// Output:
	// guards from palette 1 and the hero has 4 <nil>
	// 2 of 3 from the table
}
