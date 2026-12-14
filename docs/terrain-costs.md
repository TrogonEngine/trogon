# Terrain patch costs

Measured on 2026-12-13 with an Intel i7-12700 (20 threads), Go 1.27.1 linux/amd64, `GOWORK=off CGO_ENABLED=0`, procedural at `a75a2aa`.

## Draw and GPU memory

Not captured. Worlds has no render path, so draw counts and GPU memory on the RTX 3070 Ti are still open. The layout is meant for one draw per visible patch: each patch has its own vertex buffer, and patches with the same level and seams share one index buffer.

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

256 by 256 m in 64 patches of 32 m (`go test -bench . -benchmem`, three runs):

| Work | Time | Allocated |
|---|---|---|
| Generate all 64 patches | 6.7 to 6.9 ms | 2.6 MB, about 1225 allocations |
| Stamp an 8 by 8 m zone inside one patch and update | 0.61 to 0.66 ms | 52.9 KB, 42 allocations |
| Build one level 0 mesh | 132 to 147 µs | 32.8 KB, 1 allocation |

After generation the patches keep about 39.9 KB each on the heap (`runtime.MemStats` after GC, 64 patches). Most of it is the procedural cell result, one 32-byte instance per sample, plus a 5-byte height and biome copy per sample that worlds diffs to find changed patches.

## Roads

128 by 128 m in 16 patches of 32 m, measured on 2026-12-14 on the same machine with procedural `v0.1.0-alpha.2` (three runs):

| Work | Time | Allocated |
|---|---|---|
| Generate the default road network, stamping included (`BenchmarkRoadsGenerate`, seed 42) | 21 to 25 ms | 6.6 MB, about 152200 allocations |
| Stamp that network into fresh patches and update (`BenchmarkStampRoads`) | 1.3 ms | 627 KB, 234 allocations |

Seed 42 stamps 1309 cells, 293 of them road. The update regenerates the 12 patches that hold a stamp, and 13 meshes change: one more patch reads a stamped sample on its edge or in its normal ring.
