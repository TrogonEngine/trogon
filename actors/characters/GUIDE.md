# Character assembly and facial animation

Choose compatible parts, then drive expressions, blinks, gaze and speech from the audio cursor. The [dialogue example](../../examples/dialogue/main.go) runs without a renderer or audio device.

## Install

```sh
go get github.com/trogonengine/trogon@latest
```

Needs Go 1.27 or later.

## Sample a line of dialogue

Run this [example](../../examples/dialogue/main.go) from the repository root with Go 1.27 or later.

```sh
go run ./examples/dialogue
```

The example samples a blink, speech and gaze. Compare the two rows at 150 ms. Seeking back produces the same pose.

## Assemble a character

Call `characters.Assemble(rig, catalog, preset)` with one compatible part per required slot. Supply stable IDs, bind poses, sources and rights. Load `actor.Parts()` and save `actor.Preset()` as JSON.

## Import parts

Parts come from self-contained glTF or GLB files, through `characters.ImportGLTF(data, opts)`. Each mesh node becomes a part with ID `<source>#<node name>` in the slot named by its `slot` extra. Morph names come from the mesh's `targetNames` extra. The rig adopts the file's bind pose on first import; later imports with a different bind pose fail. A slot's `attach` joint must skin or parent its parts. Pass the previous parts as `opts.Previous` to reject reimports that drop a part or morph.

## Play a face

Compile timed morph tracks with `actor.Compile(tracks)`. Use weights from 0 to 1 and absolute clip times. Call `pose = clip.Sample(cursor, pose)` on playback or seek. Start with a nil slice and reuse it per reader.

Combine expression tracks, blinks, gaze and timed visemes with `actor.Perform(script)` and call `perf.Sample(cursor, &frame)`. Speech owns the mouth while a viseme is active, blinks own the lids and expression the rest; `Script.Order` changes that precedence. Gaze turns the eyes within their limits and returns the remainder as a clamped head offset. `Performer` samples any `Body` at the same cursor and leaves its pose unchanged. Frames depend only on the cursor, so replay, seek and pause match a continuous run. `perf.Length()` is when the last of it is over.

## In a game

The plugin [`presence`](presence) puts characters in a running Trogon App: parts to see, joints to move and a face that plays.

```go
cfg := presence.DefaultConfig()
cfg.Rigs = []presence.Rig{{Rig: rig, Joints: joints}} // presence.Joints(model) reads them
cfg.Parts = []presence.Part{{Part: coat, Mesh: coatMesh, Skin: heroModel}, {Part: face, Mesh: faceMesh, Skin: heroModel}}
cfg.Presets = []presence.Preset{{Rig: rig.ID, Preset: guide}}
cfg.Scripts = map[string]characters.Script{"greet": greet}
app := core.NewApp(store.NewPlugin(), assets, render, scenerender.NewPlugin(...), presence.NewPlugin(cfg))
```

Give an entity with a transform a `characters.character` that names the preset and a script ([example](presence/example_test.go)). Then:

- Each part is an ordinary `gfx.mesh_instance` entity. Another preset replaces only the parts that differ. One that the game destroys stays gone. Without its character a part goes in the next tick.
- Each tick moves the script's cursor on and writes its weights to the `gfx.morph_weights` of every part, by name. `Play`, `Seek`, `Playing` and `Loop` control it. The cursor is in the component and counts ticks, so replays, saves and restored checkpoints give the same weights, with a renderer or without.
- Each joint is an entity with a `world.transform` relative to its parent. Rigid parts hang on the joint of their slot's `attach`.
- A rig with clips plays them: set `Motion: presence.Motion(model)` next to `Joints`. Characters stand in their `idle`, and blend to `walk` and `run` by the component's `speed` in metres per second; `Gait` names other clips and speeds. Set `motion` to a clip's name, such as a wave, to play it over the gait, once or for as long as `motion` names it if the clip loops. It fades in, and fades out at its end or when `motion` changes; `Cast.MotionDone` says when it is over. The pose comes from package anim in `characters.animate`, after `world.propagate`: it writes where the joints and the parts on them are in the world, which is not state. Entities of your own that hang on a joint follow its rest pose. It runs before `physics.step`; name other systems that use where things are in the world there, such as `terrain.ground`, in `cfg.AnimateAfter`. A character with a `physics.ragdoll` falls from this pose and gets up into it.
- Without clips, or with `cfg.Still`, the joints stay at rest for your own animator: move them after `characters.perform` and before `world.propagate`; `Cast.Joints` finds them.
- The gaze is in the component's `eyes` and `head`, yaw and pitch. `presence.Turn` makes a rotation of either, for you to put on the joints.
- By default, skinned parts use one joint palette per character and the LODs of their mesh. A frame has room for `gfx.MaxFrameJoints`, about 1,000 characters of 60 joints; of more the nearest are posed and the rest stand at rest. Far characters cost less: joints that show smaller than `cfg.Detail` pixels follow the ones above them, and beyond some 100 m a new pose comes every two to four ticks. Name other systems that fill the frame packet, such as `terrain.draw`, in `cfg.DrawAfter`.

`presence.Of(w)` answers for a world: `Frame`, `Done`, `MotionDone`, and `Err` with the preset, part, morph, script or motion that is unknown. Such a character is logged once. Edit worlds show no characters, because only ticks make them.

## Drawing crowds

Set `cfg.Crowd` before calling `presence.New` to limit the joints sent to the renderer.

```go
cfg.Crowd = presence.CrowdLOD{
    ShareBelow: 12,   // pixels per model metre
    JointBudget: 6000,
    MaxPoseTicks: 6,
}
```

With these settings a 60-joint rig has room for up to 100 distinct poses, subject to space already used in the packet. Distant actors on the same rig with identical skin matrices share one palette. Each keeps its own position, morph weights and motion history. Sharing requires the actor to be below the threshold in every view. Near actors keep individual palettes. When space runs out, the nearest characters get priority and actors without a matching palette use their rigid meshes.

The pose interval adapts to projected size, up to six ticks in this example. Set `MaxPoseTicks` to one to sample every frame. These options affect drawing only. Script playback and gameplay still advance every simulation tick.

## Test

```sh
go test ./...
```

## Releases and license

Trogon is before 1.0, so a release can change an API or a file format in place. The engine modules share one [version](../../VERSION) and tag. See the [release policy](https://trogonengine.github.io/docs/trogon/versions/).

[GPL v3](../../LICENSE).

### Close-ups and crowds

The appearance package imports hair, brow and fur guides as Wavefront
OBJ polylines (one l record per guide, root first, in metres). Partition
guides at 128 control points per patch. ImportGroom returns tapered tubes
and two-sided cards with a shared skin. Use FacialMaterials for the hair
material and editable skin, sclera, iris and tooth parameters. Cloth
builds a rectangular patch with a pinned top row.

Bind one Motion per actor and patch. Advance by elapsed 60 Hz ticks with
local wind, gravity, drag, shape stiffness and body spheres. Reset on a
cut. Palette supplies joint translations for GPU skinning. These lightweight
constraints do not model fibre self-collision. Pose.Apply submits facial
controls and paired correction products in the mesh's morph target order.

`Fuzz` grows peach fuzz on a face: hairs of a millimetre or two that catch
light from behind as a soft rim. Regions and a map set where it is thick,
short or absent.

```go
fuzz, desc, err := appearance.Fuzz(face, appearance.FuzzStyle{
    Regions: []appearance.FuzzRegion{
        {Center: lips, Radius: .026, Density: 0, Length: 1},
        {Center: cheek, Radius: .05, Density: 1.6, Length: 1.3},
    },
})
```

Create the mesh and the material with the renderer, and draw the fuzz with
the transform, palette and morph weights of the face. It copies the joints
and morph targets of the skin under each hair. A hair is thinner than a pixel,
so the renderer draws it about a pixel wide and as much fainter. Farther away
fewer hairs stand for the rest, and where a pixel covers 8 mm there are none.
The mesh has at most 250,000 hairs of six vertices. The
[fuzz example](../../examples/fuzz/main.go) grows it on a baked mesh file.

Use Crowd.Append with a Wardrobe of local prototypes and keep the Crowd
value on the actor. Its animation callback refreshes every 1, 2 or 4 ticks
with hysteresis at 160 and 32 projected pixels per metre. The bind callback
assigns cached poses each frame. Choose lighter meshes for cards and the
proxy. Shadow maps and rays consume that same packet. Give different actors
distinct motion IDs if using temporal animation vectors.
