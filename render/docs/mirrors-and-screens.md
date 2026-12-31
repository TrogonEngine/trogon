# Mirrors, portals and screens

These show another view of the scene inside the picture. None of them traces rays, so they work on every device. Each one costs the drawing of a view of its size.

## Mirrors and portals

Add a `gfx.Portal` to `FramePacket.Portals`, or a `gfx.portal` component to an entity. The opening is a rectangle in the local XY plane, seen from its +Z side. Without an exit it is a mirror:

```go
p.Portals = append(p.Portals, gfx.Portal{Transform: wall, Size: mgl32.Vec2{1.2, 2}})
```

`Exit` leads somewhere else. What lies in front of the exit, along its +Z axis, shows in the opening. For a doorway to walk through, make two portals that name each other. When the camera's eye crosses the plane of one, multiply its pose by `Exit * half a turn about Y * Transform⁻¹`. Set `Lens.Cut` in that frame.

| Field | Use |
| --- | --- |
| `Round` | an ellipse in place of the rectangle |
| `Tint`, `Fresnel`, `Fallback` | old silver, plain glass, and the colour where no view shows |
| `Roughness` | brushed metal or frosted glass. The blur is even, not stronger for distant things |
| `Normal`, `Distortion` | waves or dents that bend the image |
| `Depth` | how often a mirror shows in a mirror, 1 to 5 |
| `Resolution`, `Range` | save time on large or distant openings |

The renderer skips an opening that faces away, lies out of the view or is behind the plane of the mirror that shows it. It draws only the part of the other view that the opening covers. A frame has at most 16 such views. The largest openings get them first. `RenderStats.Portals` counts them.

Limits:

- An opening casts and receives no shadow. Put a wall behind it if light must not pass.
- Traced reflections, pixel GI and path rays can pass through the first 16 valid openings up to four times per segment. They preserve the aperture shape, transform and tint. Raster views inside the opening use shadow maps and screen-space occlusion.
- Puddle reflections, the smoke of `StepSmoke` and bloom apply to the opening as a flat surface, not to the image in it.
- Rough mirrors blur distant subjects more than those close to the glass.
- Several views in a frame turn off the reuse of shadow maps between frames.

## Camera focus

When the main lens has a positive focus distance and f-stop, the
renderer stores optical distance in a separate two-channel half-float
image for views containing openings. Visible subjects in the opening
use the full virtual camera distance, including intervening mirrors.
An opaque door frame keeps its own depth. Focus uses the same normal
map coordinates as the colour image. A transparent subject that does
not write depth still uses the opaque depth behind it.

## Reflected motion

Temporal views match the full sequence of opening indices to the previous
frame. Keep each opening in the same packet slot as it moves. A missing
link, a change of aperture or material, and a camera cut start new history.
Tracked solid meshes project their previous pose through the old virtual
camera. Untracked geometry uses the subject depth and assumes a stationary
world point. Each parent removes the crop and horizontal flip of its child.
The root tests the previous opening plane at the reprojected pixel. Normal
map distortion and movement of transparent subjects remain approximate.

## Light through openings

Reflected rays use the same face-on reflectance, grazing-angle blend
and fallback colour as the raster opening. Normal maps use the material
ray texture cache and repeat in metres. A cone of ray directions approximates
the raster roughness filter. This needs multiple samples for a smooth
result. The central depth guide keeps the unblurred direction.

Traced direct and full lighting and both reference modes connect lamps,
the sun and the moon through one linked opening. A lamp still needs to be
in the traced light list. The receiver and the light see the same rectangle
or ellipse. A light that casts shadows tests blockers on each side,
including glass, and the range of a lamp covers the sum of both distances.
Clouds shade the place behind the opening. Real-time lighting rotates a
sample of at most eight lamps per pixel. The reference renderer uses every
lamp. The raster lighting pass keeps its local shadow maps.

An opening or a mirror also takes the light that would pass through it
straight on, even from a light without shadows, because the receiver sees
another place there. Of two openings in the same place only the first one
counts. Light that a mirror sends on arrives as a reflection or as photons.
Later bounces of real-time full lighting still see the local lights only.

Caustic photons travel through up to four openings along a path in air.
They carry the accumulated tint, distance and direction to the next
surface. An additional crossing terminates the photon. Changing an
opening invalidates the previous caustic history. A volumetric beam
record still holds only the final free segment.

## A camera's picture as a texture

`CreateViewTexture` makes a texture for a view to draw into. Any material can show it:

```go
feed, _ := r.(gfx.ViewTextures).CreateViewTexture("door camera", 640, 360)
p.Views = append(p.Views, gfx.View{Target: gfx.TargetTexture, Texture: feed,
    View: doorCamera, Proj: proj, Interval: 1.0 / 10, WhenSeen: true})
```

The picture is ready in the same frame, wherever the view is in the list. A camera may look at its own screen: there it sees the picture of the frame before. `Interval` limits how often the view draws, and `WhenSeen` skips it while no other view has the screen in sight. The texture gets new mip levels with each picture, so a small screen far away does not shimmer. The picture is tone-mapped, as a real camera's is. Give the material an emissive strength near 1.

Traced reflections and traced light follow the picture too, also that of a film or of the program. They see it with 128 by 128 texels. `WhenSeen` does not count a screen that shows only in them.

On an entity, `gfx.screen` does all this. It shows the `gfx.camera` of another entity in place of the mesh's material.

`View.Clip` cuts a view at a plane, for a game that builds its own mirrors or cutaways. Fog on the sky is approximate there, and depth of field is off.

## Pictures from the program

`gfx.DynamicTextures` has a texture that the program rewrites, with levels made on the GPU:

```go
id, _ := r.(gfx.DynamicTextures).CreateDynamicTexture("scoreboard", 512, 256)
r.(gfx.DynamicTextures).WriteDynamicTexture(id, rgba)
```

## Films

Package `video` plays a film on such a texture. It reads motion JPEG in AVI files, animated GIFs and numbered images. Use `video.OpenCompressed(ctx, path)` for local MP4 and WebM files.
By default it runs `ffprobe` and `ffmpeg` from PATH. The optional
[GStreamer build](graphics-options.md#video-textures) decodes in process
and adds MP4 and WebM support to `video.Open` for bundled assets.
Keep the context alive for playback
and call `Close` on the decoder afterwards. Opening indexes the frame
timestamps, decoding streams RGBA frames and seeking backwards restarts
the decoder. All these paths are silent.

To prepare a Motion JPEG AVI for playback without a codec installation, run

```sh
ffmpeg -i film.mp4 -c:v mjpeg -q:v 4 -an film.avi
```

```go
film, _ := video.Open(file, size)
player, _ := video.NewPlayer(film, video.Options{Loop: true})
screen, _ := video.NewScreen(r, "film", player)
// The material shows screen.Texture. Then, once a frame:
screen.Update(gameTime)
```

The player decodes on its own goroutines, a few frames ahead. Its clock moves only with `Update`, `Advance` or `Seek`, so the film stops when the game does. To follow a sound track, call `Seek` with the sound's time every frame. If decoding is too slow, frames are dropped and the film stays in time.

A 1920 by 1080 JPEG frame takes 15 to 40 ms of one processor core. Up to three frames decode at once. The copy to the GPU is 8 MB for each new frame, so choose the size that the screen has in the game.

`screen.Light(1)` also sends the film to light image 1. A rectangle light with `Image: 1` in front of the screen then lights the room in the film's colours. The renderer needs a light image in `Config.LightImages` for it.

For another format, implement `video.Decoder`: a size, the time of each frame, and `Decode`. Add the method `Parallel` if its frames are independent.

On an entity, `gfx.video` plays a film in place of the mesh's material. `scenerender.Config.Video` opens the film that the component names, and `Plugin.Film` returns its player.

`go run ./examples/render/materials -out captures -scene mirrors` draws an example. So do the scenes `portal`, `monitors` and `video`.
