# Virtual shadow pages on Vulkan

The renderer uses the atlas viewport for projection and a separate hardware
scissor for the current page. A scissor limits rasterization. It does not
limit attachment clears. A shared layer still uses load and a page draw to
preserve its neighbours. Devices without `gfx.ScissorDevice` support retain
the fragment clip. Masked and fading casters still evaluate their coverage.

## Large static meshes

The CPU still rejects whole instances against each light, including channel
and distance checks. On suitable Vulkan devices the GPU can additionally
reject parts of a large mesh. This is useful when many pages cover small,
disjoint regions of a single model.

* At upload, partition the original index buffer into consecutive blocks of
  512 triangles. Keep local bounds for static meshes of at least 16,000
  triangles with a single implicit submesh and no skin, morph targets or LODs.
* Use one compute dispatch per view, with one row per uncached projection.
  Upload five planes per row and a matrix and displacement margin per model.
  Upload local bounds again only when the ordered mesh handles change.
* Each invocation transforms one block's bounds and emits one indexed
  indirect command. An empty block has zero instances. Test the side and
  far planes with a conservative margin. Omitting the near plane preserves
  depth-clamped casters. No visibility data needs to return to the CPU.
* Submit the original vertex and index buffers in original primitive order.
  The last command covers only the remaining indices, including a short
  final block.

The path requires virtual local shadows, multi-draw indirect, instance
culling and sufficient compute and storage limits. It runs for single-view
frames with at least six dirty projections and 64 eligible blocks. It
handles up to 32 models and 1,024 blocks. Other batches follow the usual
path. Instanced draws, custom vertex programs, GPU conditional page updates
and probe captures retain their existing paths. Resource allocation failure
falls back to whole meshes.

To check the result, run `GOD3_GFX_BACKEND=vulkan go test ./render -run
'^TestVulkanShadowRanges$' -v` from the engine module. The test compares
pixels against full draws and shader clipping while moving and replacing a
caster. Check the log for a skip if the adapter lacks the required features.

## Counted draws for small rigid meshes

With GPU shadow culling and virtual pages enabled, Vulkan devices that
support multi-draw indirect count and indirect first instance can cull
small rigid batches in the same dispatch as the large batches. This path
needs at least two dirty unmasked projections and a large batch. It uses
a separate geometry buffer of up to 32 MiB, subject to available VRAM.
The renderer copies eligible synchronous mesh uploads of up to 512 KiB.
Streamed or mutable vertices, animated meshes, custom shaders, transparent
and fading casters keep their normal paths.

Each group tests up to 256 instances of a single depth pipeline against one
projection. Its first four bytes contain the GPU-written draw count. Packed
20-byte indexed arguments follow that count and reference the original
instance slots. A group with no survivors writes a zero count. Each row
reserves separate storage so the next page cannot overwrite these commands.

The extra records share the existing 32 MiB scratch budget for grouped
projections. If they do not fit, the renderer retries the large batches
alone. In the frame statistics, add `PackedCandidates` to `Candidates` for
the combined input count. `PackedGroups` counts additional workgroups per
eligible row. Neither counter requires a readback.

Run `GOD3_GFX_BACKEND=vulkan go test ./render -run '^TestVulkanCountedShadows$' -v`
to compare the grouped result against serial rendering. The test moves an
occluder between two lights and then beyond both light volumes.
