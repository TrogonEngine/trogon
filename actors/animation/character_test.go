package anim_test

import (
	"fmt"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/go-gl/mathgl/mgl32"

	"github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/foundation/core"
)

func workers(tb testing.TB, n int) *core.Pool {
	tb.Helper()
	g := core.NewTaskGroup(tb.Context(), "characters", nil)
	tb.Cleanup(func() {
		if err := g.Shutdown(5 * time.Second); err != nil {
			tb.Error(err)
		}
	})
	return must(core.NewPool(g, n))
}

// crowd builds characters with a state machine, a masked wave over the upper
// body and both feet on uneven ground.
func crowd(tb testing.TB, n int) []anim.Character {
	tb.Helper()
	r := human(tb)
	base := compile(tb, locomotion(), r)
	wave := compile(tb, anim.GraphSpec{States: []anim.State{{Name: "wave", Clip: "wave"}}, Entry: "wave"}, r)
	right := anim.Limb{Upper: rightHip, Mid: rightKnee, End: rightAnkle, Pole: ahead, Soft: .05}
	left := leg
	left.Soft = .05
	mask := r.Branch(leftShoulder, .8)
	items := make([]anim.Character, n)
	for i := range items {
		states := []anim.GraphState{base.Start(), wave.Start()}
		states[0].SetFloat(must(base.Float("speed")), float32(i%5))
		for range i%40 + 1 {
			base.Advance(&states[0], rate, nil)
			wave.Advance(&states[1], rate, nil)
		}
		slope := mgl32.Vec3{float32(i%3-1) * .1, 1, .1}
		items[i] = anim.Character{
			Rig:     r,
			Layers:  []anim.Layer{{Graph: base, State: &states[0], Weight: 1}, {Graph: wave, State: &states[1], Weight: 1, Mask: mask}},
			Solvers: []anim.Solver{&anim.FootPlacement{Pelvis: pelvis, MaxDrop: .3, MaxRise: .3, MaxTilt: .5, Feet: []anim.Foot{{Limb: left, Height: .05, Normal: slope, Weight: 1}, {Limb: right, Height: -.04, Normal: slope, Weight: 1}}}},
			Pose:    r.NewPose(), Model: make([]mgl32.Mat4, joints), Skin: make([]mgl32.Mat4, joints), Visible: true,
		}
		if err := items[i].Validate(); err != nil {
			tb.Fatal(err)
		}
	}
	return items
}

func TestCharactersIgnoreWorkerCount(t *testing.T) {
	var want []anim.Character
	for _, n := range []int{1, 2, 7} {
		items := crowd(t, 33)
		items[5].Visible = false
		var b anim.CharacterBatch
		if got := b.Evaluate(workers(t, n), items); got != 32 {
			t.Fatal(got)
		}
		if items[5].Model[0] != (mgl32.Mat4{}) {
			t.Fatal("evaluated a hidden character")
		}
		if want == nil {
			want = items
		}
		for i := range items {
			if !slices.Equal(items[i].Model, want[i].Model) || !slices.Equal(items[i].Skin, want[i].Skin) || !slices.Equal(items[i].Pose, want[i].Pose) {
				t.Fatalf("character %d differs with %d workers", i, n)
			}
			sound(t, items[i].Pose)
		}
	}
}

func TestLayers(t *testing.T) {
	c := crowd(t, 1)[0]
	c.Solvers = nil
	base, wave := make(anim.Pose, joints), make(anim.Pose, joints)
	c.Layers[0].Graph.Pose(c.Layers[0].State, base)
	c.Layers[1].Graph.Pose(c.Layers[1].State, wave)

	want := slices.Clone(base)
	want.Blend(wave, 1, c.Layers[1].Mask)
	if c.Evaluate(); !slices.Equal(c.Pose, want) {
		t.Fatal("replacing layer differs from a blend")
	}
	c.Layers[1].Reference = c.Rig.NewPose()
	diff := make(anim.Pose, joints)
	diff.Difference(wave, c.Layers[1].Reference)
	want = slices.Clone(base)
	want.Add(diff, .5, c.Layers[1].Mask)
	c.Layers[1].Weight = .5
	if c.Evaluate(); !slices.Equal(c.Pose, want) {
		t.Fatal("additive layer differs from an added difference")
	}
	model := make([]mgl32.Mat4, joints)
	if c.Rig.Matrices(want, model, nil); !slices.Equal(c.Model, model) {
		t.Fatal("matrices differ")
	}
	for _, off := range []func(*anim.Layer){
		func(l *anim.Layer) { l.Weight = 0 },
		func(l *anim.Layer) { l.State = new(anim.GraphState) }, // never advanced
	} {
		saved := c.Layers[1]
		off(&c.Layers[1])
		if c.Evaluate(); !slices.Equal(c.Pose, base) {
			t.Fatal("idle layer changed the pose")
		}
		c.Layers[1] = saved
	}
}

func TestCharacterValidation(t *testing.T) {
	for i, spoil := range []func(*anim.Character){
		func(c *anim.Character) { c.Rig = nil },
		func(c *anim.Character) { c.Pose = c.Pose[:3] },
		func(c *anim.Character) { c.Skin = c.Skin[:3] },
		func(c *anim.Character) { c.Layers[0].Graph = nil },
		func(c *anim.Character) { c.Rig = human(t) },
		func(c *anim.Character) { c.Layers[1].Weight = float32(math.Inf(1)) },
		func(c *anim.Character) { c.Layers[1].Mask = c.Layers[1].Mask[:2] },
		func(c *anim.Character) { c.Layers[1].Reference = anim.Pose{} },
		func(c *anim.Character) { c.Layers[1].Reference = make(anim.Pose, joints) },
		func(c *anim.Character) { c.Layers[0].State.Playing = 9 },
		func(c *anim.Character) { c.Solvers[0] = nil },
		func(c *anim.Character) { c.Solvers[0] = anim.TwoBone{} },
	} {
		c := crowd(t, 1)[0]
		if spoil(&c); c.Validate() == nil {
			t.Errorf("case %d accepted", i)
		}
	}
}

func TestTicksDoNotAllocate(t *testing.T) {
	items := crowd(t, 8)
	look := gaze()
	look.Target = mgl32.Vec3{1, 1, 4}
	for i := range items {
		items[i].Solvers = append(items[i].Solvers, &look, &anim.TwoBone{Limb: arm, Target: mgl32.Vec3{.3, 1.2, .3}, Weight: .5})
	}
	items[0].Layers[1].Reference = items[0].Rig.NewPose()
	pool := workers(t, 4)
	var b anim.CharacterBatch
	b.Evaluate(pool, items)
	g := items[0].Layers[0].Graph
	speed, jump := must(g.Float("speed")), must(g.Trigger("jump"))
	steps, tick := 0, 0
	emit := func(uint16) { steps++ }
	move := anim.Still()
	var average anim.Pose = items[0].Rig.NewPose()
	weights, poses := []float32{1, 2}, []anim.Pose{items[0].Pose, items[1].Pose}
	if n := testing.AllocsPerRun(200, func() {
		tick++
		for i := range items {
			s := items[i].Layers[0].State
			s.SetFloat(speed, float32((tick+i)%5))
			if (tick+i)%50 == 0 {
				s.Fire(jump)
			}
			move = move.Then(g.Advance(s, rate, emit))
		}
		b.Evaluate(pool, items)
		average.Average(poses, weights)
		g.Socket(items[0].Layers[0].State, leftHand)
	}); n != 0 {
		t.Fatalf("%v allocations per tick", n)
	}
	if steps == 0 || move == anim.Still() {
		t.Fatal("nothing moved")
	}
}

func BenchmarkCharacters64(b *testing.B) {
	items := crowd(b, 64)
	pool := workers(b, 4)
	var batch anim.CharacterBatch
	b.ReportAllocs()
	for b.Loop() {
		for i := range items {
			for k := range items[i].Layers {
				l := &items[i].Layers[k]
				l.Graph.Advance(l.State, rate, nil)
			}
		}
		batch.Evaluate(pool, items)
	}
}

func BenchmarkAdvance(b *testing.B) {
	l := crowd(b, 3)[2].Layers[0]
	b.ReportAllocs()
	for b.Loop() {
		l.Graph.Advance(l.State, rate, nil)
	}
}

func ExampleGraph() {
	identity := anim.Joint{Parent: -1, Bind: anim.Identity(), InverseBind: mgl32.Ident4()}
	rig := &anim.Rig{
		Joints: []anim.Joint{identity},
		Clips: []anim.Clip{
			{Name: "idle", Duration: 60, Loop: true},
			{Name: "walk", Duration: 4, Loop: true, Events: []anim.Marker{{Tick: 2, ID: 1}}},
		},
		Tracks: [][]anim.Track{{{}}, {{Position: []anim.Key[mgl32.Vec3]{{Tick: 0}, {Tick: 4, Value: mgl32.Vec3{0, 0, 2}}}}}},
	}
	graph, err := anim.GraphSpec{
		Parameters: []anim.Parameter{{Name: "speed", Kind: anim.FloatParam}},
		States:     []anim.State{{Name: "idle", Clip: "idle"}, {Name: "walk", Clip: "walk"}},
		Transitions: []anim.Transition{
			{From: "idle", To: "walk", When: []anim.Condition{{Param: "speed", Op: anim.Above, Value: .1}}},
			{From: "walk", To: "idle", Fade: 6, When: []anim.Condition{{Param: "speed", Op: anim.Below, Value: .1}}},
		},
		Entry: "idle",
		Root:  anim.Root{Joint: 0, Mode: anim.RootPlanar},
	}.Compile(rig)
	if err != nil {
		fmt.Println(err)
		return
	}
	speed, _ := graph.Float("speed")
	state := graph.Start()
	place := anim.Still()
	for tick := range 9 {
		if tick == 1 {
			state.SetFloat(speed, 1)
		}
		place = place.Then(graph.Advance(&state, uint32(anim.One), func(id uint16) { fmt.Println("step at tick", tick) }))
	}
	fmt.Println(graph.Current(&state), place.Translation)
	// Output:
	// step at tick 2
	// step at tick 6
	// walk [0 0 4]
}
