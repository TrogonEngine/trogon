# Per-pixel indirect light

Set `render.Config.PixelGI`, or call `Renderer.SetPixelGI` between frames, to
trace bounced diffuse light for each pixel. It is off by default, including in
every quality preset. It only runs while ray tracing is on, with portable
compute traversal or native ray queries. `Renderer.PixelGIActive` reports
whether the last frame used it.

The traced light replaces the ambient term from the sky or an irradiance
volume. No probes are needed. Emissive surfaces light their surroundings, and
closed rooms no longer pick up skylight, neither as diffuse light nor in the
environment reflections of rough surfaces.

## How it works

1. Each cell of a half-resolution grid follows one path. At every hit the
   sun and one local light are tested for shadow. The local light is picked
   in proportion to what it would add, out of up to 32 candidates.
2. A path can reuse accumulated diffuse light at a surface visible last
   frame. Metallic hits follow a glossy GGX lobe using the metalness and
   roughness maps. A path can follow up to eight segments.
3. Cells accumulate over up to 32 frames. When nearby samples differ from
   the history by more than noise explains, the history is shortened.
   Abrupt lamp changes invalidate both the path cache and the final history
   inside the affected spheres. More than seven spheres reset the whole view.
4. Four filter passes smooth each cell over its own surface. The result is
   brought to full resolution with its gradient, so normal maps keep their
   detail.

## Cost

Measured on an RTX 3070 Ti at 1920 x 1080 in a simple room with one lamp:

| Traversal | Added frame time |
| --- | --- |
| Native ray queries | 2.1 ms |
| Portable compute | 3.7 ms |

Larger scenes cost more. Memory is about 36 bytes per scene pixel, or 75 MB
at 1920 x 1080. A view whose buffer exceeds the device's storage binding
limit, or whose height times three exceeds the texture limit, keeps the
usual ambient light and logs a warning once.

In that room the converged light is within 2% of the path-traced reference,
averaged over blocks of 8 x 8 pixels. The first frame after a camera cut is
within 14%.

## Moving receivers

Set a unique, stable `Instance.MotionID` on each moving opaque or masked
part. The renderer draws previous positions from the motion stream before
tracing, including skinning, morph targets and streamed deformation. This
also works with temporal antialiasing off. The velocity target costs eight
bytes per allocated pixel if the view did not already need it.

Previous depth, normal and owner must match at the projected position.
Large jumps discard accumulated lighting. A secondary hit without reliable
motion continues its path. The opaque velocity field holds 2,047 distinct
owners across adjacent frames. Additional owners skip history. Untagged
geometry follows the camera.

## Transparent receivers

Up to four alpha-blended PBR surfaces (eight with `Config.DeepTransparency`) in front of opaque geometry or the
sky get independent paths, depths and histories. Each cell searches up to
24 intersections in depth order. The material samples the closest matching
depth. Transparent history uses camera motion and checks depth and normal.

Each layer costs eight bytes of history and an RGBA16F band per pixel.
The count is limited by blended instance count, storage, texture height
and compute dispatch limits. When it changes, the accumulated light is
kept. Layers nothing needs any more go after 120 frames. When memory is
tight the front layers take priority. Extra layers and materials sampling a
separate refraction snapshot keep their ambient light.

## Limits

- A change in bounced light beyond a lamp's range can take several frames
  to settle. Very narrow specular paths can be noisy.
- Particles, plumage and materials with baked
  lightmaps keep their own ambient light.
- Custom shaders that compute ambient light themselves need
  `pixel_indirect` from `pixel_gi_sample.wgsl` to use the traced light.
