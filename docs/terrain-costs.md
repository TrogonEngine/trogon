# Terrain patch costs

Measured on 2026-12-13 with an Intel i7-12700 (20 threads), Go 1.27.1 linux/amd64, `GOWORK=off CGO_ENABLED=0`, procedural at `a75a2aa`.

## Draw and GPU memory

Measured on 2026-12-16 on an RTX 3070 Ti with Vulkan, in the SDK's `BenchmarkTourFrame`: a character walks seed 42 at 1920 by 1080, drawn offscreen with shadows and 256 m of view, for 5000 frames of one simulation tick each, beside other work on the machine.

| | |
|---|---|
| Frame, with its tick | 1.4 ms, 99th percentile 2.2 ms |
| Draws a frame, shadow maps included | 207 |
| Instances a frame, trees and shadow maps included | 1784 |
| GPU memory of the process | 316 MiB |

What the `terrain` plugin uploads with its defaults (32 m patches, 256 m view, full detail to 64 m), counted on 2026-12-16 with a renderer that records it:

| | Count | Bytes |
|---|---|---|
| Patches drawn | 257 | |
| Triangles, water included | 100258 | |
| Vertices (48 bytes) and indices (`uint32`) | | 3.9 MB |
| Ground textures, 136 by 136 texels and 3 mips each | 257 | 25.3 MB |

Each patch is one instance and, where it has water, one more. The renderer leaves out those outside the view.

## Mesh size per 32 m patch

From `Example_patchCosts`, which `go test` checks. A vertex is a position, a normal and a biome byte, 28 bytes in Go. Indices are `uint16`.

| Level | Spacing | Vertices | Vertex bytes | Triangles | Index bytes |
|---|---|---|---|---|---|
| 0 | 1 m | 1089 | 30492 | 2048 | 12288 |
| 1 | 2 m | 289 | 8092 | 512 | 3072 |
| 2 | 4 m | 81 | 2268 | 128 | 768 |
| 3 | 8 m | 25 | 700 | 32 | 192 |
| 4 | 16 m | 9 | 252 | 8 | 48 |
| 5 | 32 m | 4 | 112 | 2 | 12 |

A level 0 patch whose four neighbours are at level 1 draws 1984 triangles: each edge drops 16.

## Generation

256 by 256 m in 64 patches of 32 m (`go test -bench . -benchmem`, three runs on 2026-12-16):

| Work | Time | Allocated |
|---|---|---|
| Generate all 64 patches | 3.6 to 3.7 ms | 2.6 MB, about 1315 allocations |
| Stamp an 8 by 8 m zone inside one patch and update | 40 to 41 µs | 53.3 KB, 43 allocations |
| Build one level 0 mesh | 139 to 147 µs | 32.8 KB, 1 allocation |

After generation the patches keep about 39.9 KB each on the heap (`runtime.MemStats` after GC, 64 patches). Most of it is the procedural cell result, one 32-byte instance per sample, plus a 5-byte height and biome copy per sample that worlds diffs to find changed patches.

## Roads

128 by 128 m in 16 patches of 32 m, measured on 2026-12-16 on the same machine with procedural `v0.1.0-alpha.2` (three runs):

| Work | Time | Allocated |
|---|---|---|
| Generate the default road network, stamping included (`BenchmarkRoadsGenerate`, seed 42) | 20 ms | 6.7 MB, about 152200 allocations |
| Stamp that network into fresh patches and update (`BenchmarkStampRoads`) | 0.47 ms | 631 KB, 246 allocations |

Seed 42 stamps 1309 cells, 293 of them road. The update regenerates the 12 patches that hold a stamp, and 13 meshes change: one more patch reads a stamped sample on its edge or in its normal ring.

## Streaming

32 m patches, measured on 2026-12-16 on the same machine, with other work running on it:

| Work | Time | Allocated |
|---|---|---|
| Move a 5 by 5 `Window` one patch, 5 new (`BenchmarkWindowMove`) | 89 to 106 µs on one worker, 44 µs on all | 38 KB, 38 to 44 allocations |
| Build one level 0 mesh from a `Window` | 21 to 31 µs | 32.8 KB, 1 allocation |

The `terrain` plugin with its defaults. The times are of a whole tick or frame of an App with a stand-in for physics and the renderer (`go test -bench . -benchmem ./terrain`), so they leave out building the physics shapes and the GPU uploads:

| Work | Time | Plugin allocations |
|---|---|---|
| Tick with the focus in the same patch | 3 to 6 µs | none |
| Tick that brings in 5 grounds | 89 to 157 µs | about 49 |
| Frame with nothing to upload | 5 to 8 µs | none |
| Follow the camera one patch: 54 uploads over 14 or 15 frames (2026-12-20) | 4.2 to 4.7 ms of work in all; 46 to 48 µs a frame, the longest 0.16 to 0.36 ms | about 723 |
| First sight: 257 patches over 65 frames | not timed | |

Most of an upload is painting the texture. Jobs on other goroutines generate the samples, build the meshes and paint the textures; a frame never waits for them and only uploads what a job made, from the frame after it started. Before that change the same step took 0.26 to 0.28 ms a frame, the longest 1.1 to 1.5 ms, and on a loaded machine its 14 frames took up to 37 ms.

At 60 frames a second and 4 uploads a frame, a camera in a straight line kept ground drawn under and beside it up to 180 m/s. At 240 m/s it outran the uploads and left holes. Raise `Config.Uploads` for faster flight.
