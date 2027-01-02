# Particle emitters and shaders

Particle effects for 3D and 2D, computed on the CPU. They follow the simulation clock, so a paused game and a replay show the same particles.

## Install

```sh
go get github.com/trogonengine/trogon@latest
```

Needs Go 1.27 or later.

## Emit rising steam

An `Emitter` adds its particles to a frame packet. It needs no GPU.

```go
package main

import (
	"fmt"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/graphics/effects"
)

func main() {
	steam := effects.Emitter{
		ID: 8, Count: 32, Lifetime: 120,
		Velocity: [3]float32{0, 2, 0}, Jitter: [3]float32{.1, 0, .1},
		Start: [2]float32{.05, .05}, End: [2]float32{.4, .4},
		Color: [4]float32{1, 1, 1, .25},
	}
	frame := gfx.FramePacket{Tick: 60, Alpha: .5}
	steam.Append(&frame, frame.Tick, frame.Alpha)
	fmt.Println(len(frame.Billboards)) // 32
}
```

## Sample each frame

Call [`Emitter.Append`](emitter.go) after scene extraction and before frame publication. It adds `Count` billboards to the packet, preserving earlier emitters. When reusing a packet, call `frame.Reset()` **before** extracting the next scene. This clears all frame data and keeps the slice capacity.

- `Tick` and `Lifetime` count 60 Hz ticks. `Alpha` is the fractional tick in `[0, 1)`. The example samples a continuous emitter at tick 60.5. Each particle repeats every 120 ticks.
- `Velocity` and `Jitter` use world units per second. `Acceleration` uses world units per second squared. A stable `ID` keeps the same starting spread, velocity jitter and age offsets when seeking or replaying.
- `Start` and `End` are half-width and half-height in world units. They interpolate linearly. Opacity peaks at `Color[3]` halfway through a particle's lifetime and fades to zero at the ends.
- A zero `Lifetime` or nonpositive `Count` leaves the packet unchanged.

## Build an effect

An [`Effect`](effect.go) groups sources with birth shapes, bursts, drag, wind, a bouncing floor and curves over life. `New` validates it against a particle budget. `Append` finds the particles alive at any tick directly, so seeking costs the same as playing.

```go
sparks, _ := effects.Preset("sparks")
sys, err := effects.New(sparks)
// Each frame, for as long as the effect lasts:
sys.Append(frame, effects.Play{ID: 100, Start: hitTick, Pose: effects.Pose{Position: hit}}, tick, alpha)
```

- `effects.Presets()` lists the 16 ready-made kinds, from steam and fire to explosion, lightning and portal. `Generate` varies them.
- `Play.Follow` moves the effect. Particles keep the pose of their birth unless the source is `Local`. `Play.Stop` ends emission and lets live particles finish.
- `Play.ID` is the first emitter ID. Reserve `sys.Sources()` consecutive IDs for each play.
- `Bounds` gives a box for a fixed pose. If `Play.Follow` moves the effect, combine the boxes for the poses over the longest particle lifetime. Account for changes from `Play.Modify` and `Play.Weather` yourself.
- To avoid growing the frame slices, leave room for `sys.Peak()` more billboards, up to `sys.Sources()` new entries in `frame.Looks` and up to `len(sparks.Glows)` new lights.
- `Load` and `Save` use JSON and refuse unknown fields.

## Wind and rain on terrain

Attach [Weather](weather.go) to a 3D play for wind and ground contact. The example uses a sheet of water at Y = 0. Replace `Height` with a terrain sampler for hills. A ring follows the local slope, expands and fades. For snow, leave the ripple settings at zero to remove flakes as they touch the ground.

```go
rain, err := effects.Preset("rain")
if err != nil { return err }
// Leave time for a ripple after the drop reaches the water.
rain.Sources[0].Lifetime = 66
sys, err := effects.New(rain)
if err != nil { return err }

weather := &effects.Weather{
    Height: func(x, z float32) float32 { return 0 },
    Flow: func(p mgl32.Vec3, tick float64) mgl32.Vec3 {
        gust := math.Sin(tick/45 + float64(p[2])*.3)
        return mgl32.Vec3{1 + float32(gust), 0, 0}
    },
    RippleSeconds: .22,
    RippleRadius:  .14,
}
if err := sys.AddShaders(renderer); err != nil { return err }
if err := weather.AddShaders(renderer); err != nil { return err }
play := effects.Play{ID: 120, Weather: weather, WeatherCache: new(effects.WeatherCache)}

// Each frame
sys.Append(frame, play, tick, alpha)
```

`Flow` supplies additional drift in metres per second, including for sources with zero drag. Both callbacks must return the same finite values on replay. Prewarm can sample negative ticks. For moving emitters, each trail starts at the pose of its birth. The weather path handles world-space 3D sources without `Swirl` or an authored `Floor`. Local and flat sources retain their usual motion.

`WeatherCache` is optional and saves most of the cost of steady playback: each frame continues the flights of the last one instead of repeating them from birth. The picture is the same without it, also after a seek. Keep one per play. Replacing `Flow` or `Height` is noticed, but call `Reset` after changing something they read, such as edited terrain. Store the functions once: a closure or method value made anew for each frame counts as replaced.

Sampling runs at 20 Hz with a cap of 96 steps per particle lifetime. The first sampled crossing is refined along the flight path. A ridge narrower than the distance between samples can be missed. Particles born on or below the surface disappear immediately. Ripples replace the original particle and end at its scheduled death or after `RippleSeconds`, whichever comes first. Reserve one extra look for the stock ring shader. Expand culling bounds by maximum drift speed times lifetime in seconds, plus the ripple radius and a small margin for the 3 mm lift above the surface.

## Generate effects for 3D and 2D

[`Generate`](generate.go) makes an effect from a short recipe. The same recipe always gives the same effect, and a new seed gives a new variation.

```go
e, err := effects.Generate(effects.Recipe{
    Kind: "explosion", Seed: 7, Size: 2,
    Colors: []mgl32.Vec3{{.2, .4, 1}},
})
flat, err := effects.Generate(effects.Recipe{Kind: "fire", Flat: true}) // for a 2D scene
```

The command writes the same thing as JSON for `Load`:

```sh
go run ./cmd/effectgen -kind explosion -2d -seed 7 -set sources.sparks.speed=12 -o boom.json
```

## Light and shaders

A source's [`Look`](look.go) says how much of the scene's light its particles take, how much passes through them and whether they are round. Its `Texture` names an image drawn over each particle; [`Play.Textures`](system.go) turns the name into the renderer's texture. `Atlas` and `Flipbook` animate the image's frames, `Blend` is `additive` or `premultiplied`, and `Soft` fades particles near the scene behind them. `Heat` makes the air around particles shimmer; with the blend `unseen` only that shows, for the air over a fire or behind an engine. Textures and flipbooks work in 2D and 3D. Depth fading and heat require a 3D scene. [`Glow`](glow.go) does the reverse: it is a light the effect casts on the scene. Both work in 3D and in the renderer's [2D scene](https://github.com/TrogonEngine/trogon/tree/main/graphics/render/scene/scene2d).

Give the renderer an effect's shaders before its first frame. Without them the particles are soft discs.

```go
err := sys.AddShaders(renderer, pass2D) // either or both
```

To draw particles your own way, write one WGSL function and put it in the effect's `Shaders`. The same text runs in 3D and in 2D, and the renderer adds the light.

```wgsl
fn surface(p: Particle) -> Surface {
    let ring = 1.0 - smoothstep(0.0, 0.1, abs(length(p.uv) - p.age));
    return painted(vec4<f32>(p.color.rgb, p.color.a * ring));
}
```

[particle.wgsl](https://github.com/TrogonEngine/trogon/blob/main/graphics/render/shaders/particle.wgsl) lists what a shader can read, return and call. `StockShader` returns the text of the nine that come with the module, to start from.

## Change anything

- An `Effect` is plain data: change any field, or use `Set` with a path such as `"sources.flame.look.light"`. `Fields` lists every number with its range, for an inspector.
- `Spin`, `Swirl`, `Stretch` and `Facing` turn particles, carry them around an axis, stretch them along their path and lay them on the ground.
- `Play.Modify` is called for each particle, to move, recolour or hide it from Go. Keep it a pure function, so that pauses and replays still match.

Particles have no image textures or flipbooks. In 3D they do not fade where they meet a surface, so large smoke shows a line on the ground.

## Test

```sh
GOWORK=off go test ./...
```

## Releases and license

Trogon is before 1.0, so a release can change an API or a file format in place. The engine modules share one [version](../../VERSION) and tag. See the [release policy](https://trogonengine.github.io/docs/trogon/versions/).

[GPL v3](../../LICENSE).

## GPU events

In Studio's 3D status bar, open **Effects**. Select a clip, assign an
event and an emitter, then scrub in ten-tick steps or use the arrow keys
for individual ticks. Add a linked emitter to reuse a template with a
different delay and envelope. The count, range and significance controls
affect all clips using that template. Select size, opacity or speed to
edit a linear multiplier at the playhead. Save writes effects.json to
the project root. The preview fires the selected event at tick zero.

    g, err := effects.LoadGraph(data)
    if err != nil { return err }
    return g.Append(packet, []effects.Event{{Name:"Explosion", Tick:120, Origin:hit}})

Use a fresh packet per frame and retain the relevant event history. The
clock is 60 Hz with fractional Alpha. A speed change scales the whole
analytic trajectory. Depth collisions are view-local single reflections
from visible opaque depth, so replay requires the same scene and camera.
For view-independent collisions, set `WorldCollision` or supply
`Colliders`. Up to eight world-space boxes and spheres take precedence
over nearby mesh bounds. A sweep uses 16 chords and handles the first
impact. The GPU writes contact events into reserved child slots before
visibility culling. `Impact.Limit` reserves one child per eligible parent
slot, with no recursion. Children expire with their own lifetime or the
end of the parent event. Give them a separate `Look`, launch speed along
the normal, random velocity and acceleration.

Set `RibbonPixels` for curvature-dependent segments and distance-based
UVs. A shared 16-interval estimate guides subdivision up to the admitted
count. This tolerance is a target, with no guarantee at sharp cusps.

`SmokeDrag` integrates four velocity samples from the latest
`Renderer.StepSmoke` field. For a separate plume, enable
`SmokeConfig.ParticleFlow` and assign `SmokeVolume = plume.VolumeID()`.
This follows the current field across the analytical path. Replay the
same simulation steps to reproduce it.

Rigid particles can override up to eight `Submaterials` for opaque,
masked and blended PBR ranges. `gfx.Fracture.Append` switches an
intact instance to pre-cut pieces at a specified tick. Each piece carries
the parent transform and pivot velocity plus the velocity due to spin.
The second material covers cut faces. Supply pre-cut meshes and local
poses when building the effect. Sort order is
per 256-slot block. Set `GPUEmitter.ExactSort` on compatible alpha
sprites to merge all marked blocks into one back-to-front draw. Marked
emitters share the shader, lighting mode, blend and texture. A second GPU
pass combines the sorted blocks. Distinct seeds break equal-depth ties.
Use standard blending to see exact compositing.
Set `ParticleLook.ShadowOpacity` to cast soft shadows from up to 64
light-facing discs on opaque receivers. Coverage uses the equivalent
area of each sprite. It ignores detailed texture alpha and custom shaping.
Additive and invisible sprites never contribute. The shadow path uses
analytical events and world contacts, without GPU-only smoke drift or
child sprites.

On supported Vulkan, DX12 and Metal devices, the particle compute pass
uses up to 16 groups of 256 invocations for a 4,096-particle emitter.
Distance and significance scale its count once, before assigning slots.
All blocks use continuous particle identities and ribbon age. Each
unsorted block has a separate draw. There is no CPU simulation fallback.
Use Renderer.ReadEffectStats(view) only for explicit inspections. PixelArea
is projected quad coverage in pixels before clipping, masking and depth
tests, so divide by internal render area to estimate overdraw. Capture
the particle simulation pass for GPU time.

Enable `Config.MeasureParticleOverdraw` to count surviving fragments
with a separate additive pass against opaque depth. Inspect
`ReadParticleOverdraw(view)` for per-pixel counts, total fragments,
peak overlap and the number of saturated pixels. Values at 2,048 are
lower bounds. This pass covers sprites, ribbons and splats, excluding
indexed meshes. Readback synchronizes the device.
