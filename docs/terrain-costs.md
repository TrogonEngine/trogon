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
| Flatten an 8 by 8 m zone inside one patch and update | 0.64 ms | 39.6 KB, 32 allocations |
| Build one level 0 mesh | 132 to 147 µs | 32.8 KB, 1 allocation |

After generation the patches keep about 39.9 KB each on the heap (`runtime.MemStats` after GC, 64 patches). Most of it is the procedural cell result, one 32-byte instance per sample, plus a 5-byte height and biome copy per sample that worlds diffs to find changed patches.
