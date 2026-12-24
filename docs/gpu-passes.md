# Viewport GPU passes

In the 3D scene editor, open the **View** menu at the top of the view
and choose **GPU passes**. Studio captures
the next viewport frame. Use **Capture** or **R** for another sample,
the arrow keys to change pages, and **Esc** to close. A capture waits for
timestamp results once. Closing the report cancels any outstanding request.
A device replacement discards the report.

| Column | Meaning |
| --- | --- |
| GPU ms | Sum of timestamp intervals in the pass. A dash means no interval was timed. Very short passes can take less than one timer tick. |
| CPU ms | Elapsed encoding or preparation time, including waits within that stage. |
| Draws and Dispatch | Recorded commands, counting one per indirect command. |
| Upload B | Successful host buffer and texture writes during that stage, in bytes. |
| Live MiB | Live tracked buffer and texture memory after the stage. This is device-wide. Do not sum the rows. |
| Hits | Successful pipeline cache lookups. |
| Wait ms | Time waiting for outstanding device submissions inside the stage. |
| Pages | Resident, missing and evicted pages for a streaming stage. Missing includes groups waiting for GPU memory. |

An extraction skipped because the scene is resident has no streaming rows.
Pending pages can be served over several frames without a GPU wait. Device
memory excludes driver overhead. GPU timing requires timestamp query support.

## Inspect pixels

Open a 3D scene with meshes, choose **GPU passes** in the **View** menu, then **Inspect pixels**.
The Vulkan renderer traces a snapshot, scaled to fit 800 × 600. Click a pixel
to read the object, entity, material handle, roughness, mesh memory, LOD and
depth. Select **Resample** after a change to compare motion between captures.
**Passes** returns to the timing report.

Lighting divides direct and indirect radiance by albedo with a small floor.
Albedo, roughness, world normals and depth show the first covered hit. Motion
captures camera and rigid movement. The overdraw estimate counts up to 24
covered ray intersections, including back faces. GPU fragment invocation
counts may differ. GI probes show projected probe markers over irradiance.
Shadows show sun visibility. Residency maps the selected mesh's tracked
vertex and index bytes.

The light list identifies contributors among the first 32 resident local
light slots. The reflection label estimates whether the reference ray can
use the sky or probe, scene geometry or reprojected screen detail. This
snapshot uses ray-visible geometry. Raster-only effects can differ.
