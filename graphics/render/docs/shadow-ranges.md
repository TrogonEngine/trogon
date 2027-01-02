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
* Use one compute dispatch with a row per uncached projection and a row
  for the primary camera when eligible. Upload five planes per row, a matrix,
  displacement margin and drawing addresses per model. Upload local bounds
  again only when the ordered mesh handles change.
* Test the side and far planes with a conservative margin. Omitting the near
  plane preserves depth-clamped casters. When counted draws and 4,352 bytes
  of workgroup storage are available with shared geometry enabled, one
  64-lane workgroup handles each model and projection. Lanes mark visible
  blocks and count the starts of contiguous runs. A prefix sum puts runs
  in original triangle order. The last run ends at the actual index count.
* The GPU writes the number of runs followed by indexed arguments, including
  the index, vertex and instance offsets. Each model reserves an extra
  command slot per projection for the count. An empty view overwrites the
  count with zero. The CPU never reads back visibility during a frame.
* Without counted draws the GPU emits one command per block, with zero
  instances for invisible blocks. Either path can use the original buffers
  when a mesh has no shared allocation.

The path requires virtual local shadows, multi-draw indirect, instance
culling and sufficient compute and storage limits. It runs for single-view
frames with at least six dirty projections and 64 eligible blocks. It
handles up to 32 models and 1,024 blocks. Other batches follow the usual
path. Instanced draws, custom vertex programs, GPU conditional page updates
and probe captures retain their existing paths. Resource allocation failure
falls back to whole meshes.

## Shared geometry

The renderer retains each mesh's original buffers for readback, custom
shaders and passes with their own indirect addressing. With virtual pages,
GPU shadow culling, hardware scissoring, counted multi-draw and indirect
first instance support, two independent allocations can reduce rebindings.
Each is created on demand. The base allocation is 32 MiB. A device that
supports 64 MiB buffers can use 64 MiB for an allocation when at least
256 MiB of streaming headroom remains. If the larger request fails the
renderer retries at 32 MiB. Neither allocation grows during rendering.

* The first buffer stores positions and indices for rigid shadow casters.
  The compact payload limit is 2 MiB per mesh. Meshes with per-block
  bounds skip this copy.
* The second buffer stores full vertices and indices for payloads
  up to 16 MiB. Each allocation starts at a multiple of 192 bytes, so
  both 48-byte and 64-byte layouts can select a signed base vertex.
  Depth, opaque, surface decal and shadow draws can reuse the bindings.
  Decals keep their per-run receiver filters.

Only synchronous static uploads qualify. A range becomes visible when
both writes succeed. A full buffer or failed transfer leaves the mesh on
its original path. Destroying a mesh returns both ranges to their ordered
free lists, where neighboring holes coalesce. Queue ordering keeps writes
to recycled ranges behind earlier submissions.

## Counted draws for small rigid meshes

Small batches can share the layered shadow dispatch with large batches
when at least two unmasked projections are dirty. Built-in wind and alpha
mask casters keep their full vertex attributes. Four or more compatible
batches can form a separate counted list for one material and vertex
layout. Unsupported or sparse lists retain individual draws. Blended,
fading and custom-vertex casters stay outside these lists.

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

## Verification

From the engine module, run the renderer tests with the shared toolchain.

```sh
GOD3_GFX_BACKEND=vulkan go test ./graphics/render -count=1 -v \
  -run '^Test(SharedGeometry.*|Vulkan(CountedShadows|SharedGeometry|RangeCompaction|ShadowRanges))$'
```

Check for skips on devices missing the required capabilities. The tests
compare camera and shadow pixels against full draws and serial rendering,
move and replace a caster, exercise independent wind and cutout lists,
and check failed transfers and reuse. The compute test reads back the
count and arguments for 1,024 blocks across two projections, including
a partial tail, multiple runs, an empty row and a large instance index.
