# Skeletal animation and state machines

Play, blend and retarget skeletal animation, drive morph targets and solve IK. Time is counted in ticks, so a replay gives the same pose.

## Install

```sh
go get github.com/trogonengine/trogon@latest
```

Needs Go 1.27 or later. The package name is `anim`.

## Blend idle and walk clips

Run this [example](character_test.go) from the repository root with Go 1.27 or later.

```sh
go test -v -run '^ExampleGraph$' .
```

The graph switches from idle to walking when speed rises above 0.1. It emits footsteps at ticks 2 and 6 and moves the character four units.

## Play a loop

This two-tick loop has a marker on each footfall. Four half-speed advances visit tick zero on entry, tick one and the start of the next loop.

```go
package main

import (
	"fmt"

	"github.com/trogonengine/trogon/actors/animation"
)

func main() {
	clips := []anim.Clip{{
		Name: "walk", Duration: 2, Loop: true,
		Events: []anim.Marker{{Tick: 0, ID: 1}, {Tick: 1, ID: 2}},
	}}
	if err := clips[0].Validate(); err != nil {
		panic(err)
	}
	var clock anim.Clock
	emit := func(id uint16) { fmt.Println(id) }
	for range 4 {
		clock.Advance(clips, 0, uint32(anim.One/2), emit)
	}
	// Prints 1, 2, 1 on separate lines.
}
```

- `Advance` takes a clip index and a rate in 16.16 fixed point. Use `uint32(anim.One)` for one clip tick per call. Copy the clock to save playback state.
- Markers need nonzero IDs and nondecreasing ticks. Place loop seam markers at tick zero. A single call can cross several loops and emit each marker several times. Pass `nil` to discard events.
- Switching clips starts the target at zero and advances it in the same call. Only the target emits markers. `Fade` counts calls to `Advance`, even at zero rate. Skip the call to pause both time and blending.

## Sample a rig

1. Use [`FromModel`](model.go) with a skin binding index or `anim.NoSkin`. For a hand-built `Rig`, call `Validate` before playback. Place parents before children and give roots a parent of `-1`. Each clip needs one track per joint. Empty channels use the joint's bind transform.
2. Allocate `model` and, for skinning, a separate `skin` slice of `mgl32.Mat4`, each with one entry per joint. `rig.Pose(clock, model, skin)` writes model-space transforms and the corresponding transforms multiplied by the inverse bind matrices. Pass `nil` for `skin` to skip skinning.
3. Use `GatherPalette` to reorder the skin matrices into a destination with one entry per binding joint. For a single attachment, `rig.Socket(clock, joint)` evaluates just the ancestor chain. To sample face weights at the same time, pass a buffer from `rig.NewMorphs()` to `rig.SampleMorphs(weights, clock)`.

## Build a state machine

A [`GraphSpec`](graph.go) lists typed parameters, blend spaces, states and transitions. `Compile` checks it against a rig and reports every problem by name: unknown references, unreachable states, conditions that exclude each other, transitions that can never win. Characters share the compiled `Graph`.

The compiler rejects a cycle of cuts that can keep winning for one fixed input with no dwell, fade or consumed trigger. It checks any-state priority first and then declaration order, including higher-priority fades that prevent a cut. Opposite speed thresholds can safely drive a two-way switch. The search reports a complexity error after 1,048,576 candidate checks. A positive `Exit` or `Fade` can break a cycle. Each `Advance` still enters at most one state.

Save the whole `GraphState` with the simulation tick. Call `Check` on the same compiled graph before resuming. For a playing state, `Heads[Playing-1].Via` indexes the winning transition in the original spec. The entry head uses 65535. The head stores clip time, elapsed ticks, marker progress and fade progress, so restoring a snapshot needs no extra transition or seek.

```go
graph, err := anim.GraphSpec{
    Parameters: []anim.Parameter{{Name: "speed", Kind: anim.FloatParam}},
    Spaces: []anim.BlendSpace{{Name: "gait", X: "speed", Points: []anim.BlendPoint{{Clip: "walk", X: 1}, {Clip: "run", X: 3}}}},
    States: []anim.State{{Name: "idle", Clip: "idle"}, {Name: "move", Space: "gait"}},
    Transitions: []anim.Transition{
        {From: "idle", To: "move", Fade: 6, When: []anim.Condition{{Param: "speed", Op: anim.Above, Value: .1}}},
        {From: "move", To: "idle", Fade: 8, When: []anim.Condition{{Param: "speed", Op: anim.Below, Value: .1}}},
    },
    Entry: "idle",
    Root:  anim.Root{Joint: hips, Mode: anim.RootPlanar},
}.Compile(rig)
speed, err := graph.Float("speed")
state := graph.Start()

// Each tick:
state.SetFloat(speed, 2)
placement = placement.Then(graph.Advance(&state, uint32(anim.One), onMarker))
```

- [`GraphState`](state.go) is plain data. Copy it to take a snapshot, feed it to `Hash`, and run `Graph.Check` on loaded data. To interpolate for rendering, pose the last two states.
- Time is in 16.16 clip ticks. `Exit` counts ticks played since entry, across loops. `Fade` counts `Advance` calls whatever the rate. Graphs ignore `Clip.Fade`.
- Triggers stay set until a transition uses them. `Interrupt` picks which transitions may cut into a fade: those of the new state, those of the state it left, or none. Once the state it left is gone from the blend, those of the new state apply. Up to four states fade together, so cutting in does not pop. A fifth replaces the lightest.
- Clips in a [blend space](space.go) share one phase. Those with markers must list the same IDs in the same order. The heaviest clip fires them, at most once per cycle. While a clip without markers is heaviest, a marker is lost only if its moment passes in every clip. Fading-out states fire none.
- [Root motion](root.go) leaves the pose and comes back from `Advance`, blended like the pose. Y is up.

For a crowd with one skeleton and one graph, [posegraph](../posegraph/README.md) plays the clips on the graphics card.

## Compose a character

A [`Character`](character.go) applies layers, then solvers, and writes matrices. `CharacterBatch` evaluates many through a `core.Pool` with the same result for any worker count.

```go
hero := anim.Character{
    Rig: rig,
    Layers: []anim.Layer{
        {Graph: graph, State: &state, Weight: 1},
        {Graph: wave, State: &waving, Weight: 1, Mask: rig.Branch(shoulder, 1)},
    },
    Solvers: []anim.Solver{&feet, &gaze},
    Pose: rig.NewPose(), Model: model, Skin: skin, Visible: true,
}
err := hero.Validate() // once, when the parts change
batch.Evaluate(pool, characters)
```

- A layer with a `Reference` pose adds its difference from it. Without one it replaces. [`Pose`](blend.go) has the same operations for your own buffers.
- [`TwoBone`](ik.go) reaches for a point and bends towards a pole direction. Set `Soft` to about `.05` so the limb eases into full reach.
- [`LookAt`](look.go) spreads a limited turn over a joint chain.
- [`CCD` and `FABRIK`](chain.go) reach for a point with a [`Chain`](chain.go) of any length, such as a tail, a spine or a tentacle. `FABRIK` spreads the bend evenly and converges in a few passes; `CCD` keeps the joints near the end busiest. Each joint but the last can have a [`Limit`](chain.go): a hinge with an angle range, or a cone of swing with a twist. The joint before a hinge turns it towards the target, as a hip does a knee, so leave that joint some twist; a chain of several hinges side by side may still stop short. A `Pole` direction picks the side the chain bends to. Give the chain a [`ChainScratch`](chain.go) and neither solver allocates. Their results are the same bits on every processor.
- [`FootPlacement`](foot.go) fits feet to ground heights and normals that you supply, such as ray cast hits. A foot with weight 0 ignores the ground and stays where the animation has it, even when another foot moves the pelvis. The solver keeps no history.
- [`Footing`](footing.go) is a `FootPlacement` that finds the ground itself and smooths its steps. Soles follow a slope exactly; on stairs the feet and pelvis move on while the simulated body jumps. It never moves that body.

```go
feet := anim.Footing{HalfLife: 3, FootPlacement: legs}
ground := func(from mgl32.Vec3, reach float32) (point, normal mgl32.Vec3, ok bool) {
    hit, ok := space.RayCast(from, mgl32.Vec3{0, -1, 0}, reach, terrainLayer) // not the character's own
    return hit.Point, hit.Normal, ok
}
// Each tick, after physics and before Evaluate:
feet.At, feet.Airborne = placement, !body.OnFloor
feet.Probe(ground)
```

## Inertialize a transition

A crossfade samples both states for the whole fade. A transition with `Blend: anim.Inertialize` samples only the new state: in the tick it fires each joint goes on as it moved, and the difference from the new pose eases out over `Fade` ticks along a quintic that ends without speed or acceleration. The pose then is the new state's, bit for bit. Give the layer an [`Inertia`](inertia.go):

```go
graph, err := anim.GraphSpec{
    // ...
    Transitions: []anim.Transition{
        {From: "idle", To: "move", Fade: 10, Blend: anim.Inertialize, When: []anim.Condition{{Param: "speed", Op: anim.Above, Value: .1}}},
    },
}.Compile(rig)
hero.Layers[0].Inertia = new(anim.Inertia) // one for each layer of each character
```

- An `Inertia` remembers the last two poses that its layer gave out, so evaluate the character once a tick, every tick, hidden or not. While the layer has no weight it forgets them, so a transition that fires as the layer comes back cuts. Copy its `Joints` and `Morphs` with the `GraphState` to take a snapshot. Without an `Inertia` the transition cuts.
- A transition that fires while another settles starts from the settling pose. A crossfade lets the settle go on and a cut ends it. `InterruptNever` holds off other transitions until the settle ends, and `InterruptSource` does not apply.
- Masks and weights work as with a crossfade: the layer settles the joints it samples, then blends. Root motion comes from the new state at once.
- With your own buffers, pass the pose from `Graph.Pose` to `Inertia.Apply` with the times from `Graph.Settling`.
- To get up from a ragdoll, put the joint-local pose of the bodies in with `Inertia.Hold(lying, nil)` in the tick that an inertialized transition into the get-up state fires. The next transition starts from it.

## Move a face

Clips also drive morph targets. `FromModel` fills [`Rig.Morphs`](morph.go) and
their tracks, and takes `NoSkin` for a model without a skin. Weights go through
blend spaces, fades, layers and masks as the joint of their mesh does.

```go
hero.Morphs = rig.NewMorphs()
hero.Overrides = []anim.MorphOverride{{Morph: rig.Morph(head, "blink"), Weight: 1, Blend: 1}} // the game wins

weights, err := gfx.NewMorphWeights(rig.MorphNames(head)...) // for the entity of that mesh
link := rig.LinkMorphs(head, &weights)
// Each tick, after Evaluate:
link.Write(&weights, hero.Morphs)
```

- A clip without a track for a target holds it at rest, as it does a joint. Mask
  a layer to the face to leave the rest alone.
- `Write` skips targets that the rig does not know. Set those from elsewhere,
  such as speech, with `weights.Set`.

## Retargeting

[`retarget`](retarget) plays the clips of one humanoid rig on another with different proportions, bind pose, joint axes or joint count. [Example](retarget/example_test.go).

```go
source, err := retarget.SkeletonOf(walker, 0)
target, err := retarget.SkeletonOf(hero, 0) // needs no clips
mapping, report, err := retarget.Auto(source, target)
err = report.Err() // names contested or missing bones
r, err := retarget.New(source, target, mapping, retarget.Options{})

rig, baked, err := r.Bake(walkerRig, nil) // offline: a target rig for Rig.Pose
r.Pose(walkerPose, model, skin)           // or per pose, without allocating
```

- `Auto` knows Mixamo, Unreal, Rigify, VRM and common glTF names. It skips a bone that two joints claim. Add or replace pairs by hand: a `Mapping` is a slice.
- Rotations transfer relative to the bind pose in model space. Limbs line up with the source's bind pose, so T-poses and A-poses mix. Hips motion scales with leg length. Bone lengths stay the target's. Source scale and other translation are dropped.
- Extra spine joints share the bend and extra limb joints share the twist. Other unpaired joints follow their parent.
- `BakeOptions.Distance` and `Angle` bound what key reduction may change in any joint's model-space position and rotation, at every whole tick and source key. `Baked` reports what it did change.
- `BakeOptions.Plant` and `PosePlanted` hold planted feet still with a two-bone solve and measure the slide that remains. Clips that walk in place need `Travel`, or `Step.Move` at runtime. Only the ankle is held, on level ground.
- Paired joints need positive bind scale, even on all axes wherever a paired joint hangs below.

`Channels` turns baked tracks into a model's animation channels.

## Test

```sh
GOWORK=off CGO_ENABLED=0 go test -short ./...
```

## Releases and license

Trogon is before 1.0, so a release can change an API or a file format in place. The engine modules share one [version](../../VERSION) and tag. See the [release policy](https://trogonengine.github.io/docs/trogon/versions/).

[GPL v3](../../LICENSE).
