# Rendering gameplay animation graphs

Use `github.com/trogonengine/trogon/posegraph` when several characters share
a skeleton and one gameplay state machine. Compile once when the rig loads.
Use the renderer’s storage binding limit or a smaller budget in bytes.

```go
playback, err := posegraph.Compile(spec, rig, 16<<20)
if err != nil {
    return err
}
actors := []anim.GraphState{playback.Graph.Start(), playback.Graph.Start()}
```

On each simulation tick, set parameters and advance each actor exactly once.
For example, advance actor zero at normal speed with the engine's 16.16 clock.

```go
motion := playback.Graph.Advance(&actors[0], uint32(anim.One), onMarker)
```

Apply root motion in gameplay. On the render thread, pass a stable snapshot of
the states to the renderer. Use a packet with empty joint and palette slices.

```go
shared, err := playback.Apply(renderer, packet, actors)
if err != nil {
    return err
}
packet.Instances[0].Palette = 1
packet.Instances[1].Palette = 2
```

The palette index is one plus the actor index. Multiple mesh parts can use the
same palette. The binding applies to the whole packet. Call `Apply` with no
actors on a fresh packet before handing playback to another system.

When `shared` is true the renderer can keep the skinning matrices resident
and select frames independently for each actor. Read `GPUAnimationStats().GPU`
after rendering to see whether the device used compute. Integer samples include
the held endpoint of each clip. Unstarted actors, crossfades, fractional ticks,
blend spaces and clips outside the budget use exact graph evaluation for the
whole batch. Rendering never advances the simulation. Morph weights, procedural
constraints and inverse kinematics remain the caller’s responsibility.
