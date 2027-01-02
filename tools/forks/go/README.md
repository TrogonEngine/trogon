# Profile Go heap blocks in Studio and games

Ordinary builds measure the distinct byte ranges used by a scene. The optional
`trogonheap` build tag also counts whole allocator slots containing those ranges.
It requires the Trogon Go runtime extension for Go 1.27.1. The extension reads
span metadata on demand while the original references are live. It leaves
allocation paths and the sampling rate unchanged.

## Build with the shared fork

From the engine repository, run

```sh
tools/forks/go/studio.sh
```

The script uses the shared `../forks/trogon-go/trogon/go` launcher and builds
the current checkout. Set `TROGON_GO` to select another location. The optional
first argument selects the output directory. It defaults to `dist/profile`.
The script builds the Studio, starter player and MCP bridge with
`-tags=agentapi,trogonheap` and runs a standalone calibration and focused tests.
Use the same tags and compiler for a custom game that needs these MCP queries.

```sh
dist/profile/trogon-studio -project /path/to/game
```

To return to the ordinary profiler, build the project with the standard
toolchain and omit `trogonheap`. All decimal MB fields keep byte precision.

## Reproduce the runtime extension

The [runtime patch](patches/0001-profile-heap-blocks.patch) includes the two
runtime files from the shared fork. It applies to Go 1.27.1 at
`862c888e612ac346c7c4d99c9392bdfd265f33b0`. A shared fork that already provides
`runtime.TrogonBlockFor` needs no changes. For an independent verification,
start in the engine repository with a **new** source directory, a compatible
bootstrap Go installation and Bash on Linux amd64.

```sh
engine=$PWD
src=$(mktemp -d)
git clone --branch go1.27.1 --depth 1 https://github.com/golang/go.git "$src/go"
test "$(git -C "$src/go" rev-parse HEAD)" = 862c888e612ac346c7c4d99c9392bdfd265f33b0
git -C "$src/go" apply "$engine/tools/forks/go/patches/0001-profile-heap-blocks.patch"
export GOCACHE="$src/cache"
(cd "$src/go/src" && ./make.bash)
"$src/go/bin/go" -C "$src/go/src" test -count=1 -run '^TestTrogonHeap$' runtime
TROGON_GO="$src/go/bin/go" tools/forks/go/studio.sh
```

Use an isolated cache for a locally modified runtime. Keep the system Go
installation untouched. The patch contains only the profiler extension.
The shared fork's optional scheduler and SIMD changes are independent of
this measurement.

## Check the results

* The calibration compares the sum of 256 distinct heap blocks with the
  process allocation delta for each of five buffer sizes. It checks interior
  pointers, tiny values and static data. See `measurements.json`.
* In **Performance profiler**, sort by **Go blocks**. Inspect the breakdown
  in an object or in **Overview**. On a shared player, use the MCP **play**
  tool with `{"op":"profile","sort":"blocks","limit":10}`.
* Compare `block_bytes` with `ram_bytes` on a row. A single component may
  reference a whole pooled column. A subslice can keep a larger buffer alive.
  Two objects may point into different regions of the same block. The scene
  counts each block once. Component, shared and possibly packed counts overlap.
* `unresolved_refs` counts references for which the runtime could not identify
  a heap slot, such as a static string. Slot identities stay inside one
  capture. Physical residency, memory freed on deletion and total GPU memory
  cannot be inferred from the block total.

Run the same scene scan with both builds to compare profiler overhead.

```sh
go test ./authoring/editor/internal/runtimeplay -run '^$' -bench '^BenchmarkProfile$' -benchmem
../forks/trogon-go/trogon/go test -tags=trogonheap ./authoring/editor/internal/runtimeplay -run '^$' -bench '^BenchmarkProfile$' -benchmem
```
