# Crowds from animation graphs

Use `github.com/trogonengine/trogon/actors/posegraph` when several characters share a skeleton and one gameplay state machine. It bakes the clips into one table on the graphics card. Each character then sends 16 bytes a frame instead of all its joints.

## Set up

Compile once when the rig loads. The last argument limits the table in bytes. Pass the renderer's storage binding limit or a smaller budget.

```go
playback, err := posegraph.Compile(spec, rig, 16<<20)
if err != nil {
    return err
}
actors := []anim.GraphState{playback.Graph.Start(), playback.Graph.Start()}
```

On each simulation tick, set parameters and advance each actor exactly once. Apply the root motion that it returns in gameplay.

```go
motion := playback.Graph.Advance(&actors[0], uint32(anim.One), onMarker)
```

## Draw

On the render thread, pass a stable snapshot of the states. Call `Apply` before anything else adds a palette to the packet.

```go
first, err := playback.Apply(renderer, packet, actors)
if err != nil {
    return err
}
for i := range actors {
    packet.Instances[i].Palette = first + uint32(i)
}
hero, joints := packet.AddPalette(len(skin)) // any other character
copy(joints, skin)
```

Several mesh parts can use the same palette. Keep the actors in the same order from frame to frame, so that motion blur and temporal anti-aliasing can follow them. When the number of joints in the frame changes, both start again for one frame. Call `Apply` without actors before you hand playback to another system.

## What plays from the table

| An actor | Its pose comes from |
| --- | --- |
| Plays one clip, at any speed | The table. Between two ticks it is a mix of their matrices |
| Is in a crossfade or a blend space | The graph, for this actor only |
| Is in a state that did not fit the budget | The graph, for this actor only |
| Has a function in `Adjust` | The graph, then the function |

`Shared` returns how many actors came from the table. Read `GPUAnimationStats()` after rendering to see whether the device used compute, how many palettes the packet supplied and how many bytes they took. Without compute the renderer samples the table on the CPU.

If the packet already has palettes, `Apply` still works. It then writes every actor's joints into the packet, which looks the same and costs more to upload.

## Change a pose

Set `Adjust` for inverse kinematics, aiming, or a transition with `Blend: anim.Inertialize`. Without it such a transition cuts.

```go
playback.Adjust = make([]func(anim.Pose), len(actors))
playback.Adjust[0] = func(pose anim.Pose) { aim(pose, target) }
```

Set an entry back to nil when the actor no longer needs it, so that it plays from the table again.

Rendering never advances the simulation. Morph weights stay with the caller.
