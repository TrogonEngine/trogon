# Vulkan resize and adapter checks

The [engine selection](../output/integration/QueueSync/selection.json) starts with a1a6a8369095. Its [Waterworks selection](../output/integration/QueueSync/consumer-final.json) starts with 6e2b9e9c1761. These are local Linux amd64 results from 18 December 2026. They cover private X11 windows and headless rendering.

## R12 · Resizing during a mixed frame

A resize request can arrive before the compositor grants the new size. In the [failing NVIDIA run](../output/integration/QueueSync/extent/nvidia-ordinary-idle.log) the engine used a 240 × 156 framebuffer with a 160 × 128 image. Validation reported VUIDs 04533 and 04534. The device was lost. A [trace in the opposite direction](../output/integration/QueueSync/extent/nvidia-trace-idle.log) also showed the engine reporting the old size when the image had already grown.

[GPU](../integrated/gpu/internal/core/surface.go) records the granted dimensions after configuration. The caller and backend keep their original configurations. [Platform](../integrated/platform/renderer.go) reports the same size to Render. If a backend supplies no usable extent the request provides both dimensions. If preparation fails, Platform restores the last size and skips acquisition. The [original failing test](../output/integration/QueueSync/core-before.log), [three regression tests](../output/integration/QueueSync/extent-unit.log) and [race run](../output/integration/QueueSync/race.log) cover these paths.

The [SDK test](../integrated/trogon/cmd/internal/integration/mixed_linux_test.go) alternates direct draws, four-sample resolves, a resolve followed by another window draw, work after a window draw, acquisition with no scene, and offscreen work with no acquisition. It reads back all 468 bytes of each 13 × 9 thumbnail or upload. Two resizes occur either during active drawing or on frames without acquisition.

The [first fixed run](../output/integration/QueueSync/fixed/result.json) and [repeat](../output/integration/QueueSync/repeat/result.json) each passed all eight combinations of NVIDIA or lavapipe, active or idle resize, and ordinary or traced calls. Each case ran 18 frames and checked 35 readbacks. The [trace collector](queue_sync.py) uses a temporary Go overlay. It relates actual image and framebuffer handles to the commands, queue submissions and presentations.

- Each traced case used one queue for 72 submissions, 16 uploads, 34 draws, 15 acquisitions and 15 presentation calls. Only the first submission using the acquired image waited on its semaphore. Present waited on one distinct signal per submission using the image.
- The [NVIDIA idle trace](../output/integration/QueueSync/fixed/nvidia-trace-idle.log) returned out-of-date at frames 6 and 12. Both replacement swapchains presented successfully at frames 7 and 13. In the [repeat](../output/integration/QueueSync/repeat/nvidia-trace-idle.log) the sizes changed at frames 6 and 12. Both timings are valid when the reported size matches the acquired image throughout.
- All runs required active synchronization validation. No synchronization hazards, validation warnings, double presentations or timeouts were reported. This exercise does not cover physical display changes, Wayland or suspend.

## R10 · Adapter comparison

The [full report](../output/integration/QueueSync/hardware/result.json) records adapter and driver identities, ICD hashes, granted limits, feature bits, test names and image hashes. All three adapters reported feature mask 0x31 and eight bind groups. No tested adapter needed the reduced path. No AMD GPU was present, so R10 remains partial.

| Adapter and driver | Storage buffers per shader stage reported by the device | Depot image | Store draws, aisle / vestibule | Cluster image SSIM |
| --- | ---: | --- | ---: | ---: |
| Intel UHD Graphics 770, Mesa 26.2.8 | 201,326,592 | [41 palettes](../output/integration/QueueSync/hardware/intel/depot.png) | 143 / 111 | 0.99994 |
| NVIDIA RTX 3070 Ti, 620.85.02 | 1,048,576 | [41 palettes](../output/integration/QueueSync/hardware/nvidia/depot.png) | 143 / 111 | 0.99984 |
| llvmpipe, Mesa 26.2.8 | 1,015,808 | [41 palettes](../output/integration/QueueSync/hardware/lvp/depot.png) | 135 / 111 | 0.99996 |

The limits above describe advertised capabilities. The tests did not allocate that many buffers. The [draw probe](probes/vendor_gpu/main.go) compares [two separate indirect draws](../output/integration/QueueSync/hardware/intel/loop.png) with [one multi-draw](../output/integration/QueueSync/hardware/intel/multi.png). It checks all 8,192 alpha-blended pixels against the expected colours, then requires identical bytes. The [Intel tests](../output/integration/QueueSync/hardware/intel/device_tests.log) exercise compute-driven drawing, raster readback, capabilities and bit counting. [BC decoding](../output/integration/QueueSync/hardware/intel/bc_decode.log) differed from CPU decoding by at most five channel units on each adapter. The [routes](../output/integration/QueueSync/hardware/intel/routes.log) check skinned palettes, draw budgets, valve symbols and steam.

### Why one Waterworks image changed

The [first comparison](../output/integration/QueueSync/intel/scene.log) failed on software and Intel in the same rock field. The [original pins](../output/integration/QueueSync/pinned/log) passed. The earlier [mesh simplifier alone](../output/integration/QueueSync/old/log) still left 1,568 pixels outside tolerance. Changing only the vertex shader's normal calculation in a disposable build [reduced that count to 16](../output/integration/QueueSync/old-normal/output.log). The old calculation scaled normals with the model matrix. The rocks use a vertical scale of 0.8 relative to their horizontal axes. The [current shader](../integrated/render/shaders/mesh_input.wgsl) uses the inverse transpose direction, which [matches a baked normal under scale and reflection](../output/integration/QueueSync/surface-normal.log).

I compared the [previous image](../waterworks/testdata/golden/m3-clusters.png) with the [new software render](goldens/m3-clusters.png). The silhouettes and placement agree. Lighting changed on the sloped faces. The [local automated review](../integrated/consumers/waterworks/testdata/golden/reviews.json) records both hashes and the reason. The [regenerated image](../output/integration/QueueSync/rerecord.log) matched the independently captured software image byte for byte. Only this reference changed. The [software suite](../output/integration/QueueSync/software.log) and all nine scene comparisons on each Vulkan adapter passed with the original thresholds. No human approval or upstream publication is implied.

## Reproduce

Use the [Vulkan prerequisites](VULKAN.md#reproduce) and a Khronos validation layer with synchronization validation. These runs used version 1.4.341 from the signed Fedora package in a temporary directory. With the layer installed in the standard location omit both layer flags.

```sh
work=$(mktemp -d)
export GOCACHE="$work/cache" GOENV=off CGO_ENABLED=0 GOPROXY=off GOFLAGS=-buildvcs=false
python3 -B plano-trogon/integrate.py integrated --verify
python3 -B plano-trogon/waterworks.py integrated --verify
python3 -B plano-trogon/queue_sync.py "$work/sync" \
  --layer "$layer_root/usr/share/vulkan/explicit_layer.d" --lib "$layer_root/usr/lib64"
python3 -B plano-trogon/vendors.py "$work/adapters" intel nvidia lvp
```

Select just the available ICDs for the adapter comparison. Use `radeon` on a host with the Mesa AMD driver. The runner fails a selected cell on a missing adapter, wrong vendor, skipped test, unverified route, image mismatch or missing hardware feature. The queue test requires both NVIDIA and lavapipe.
