# Go simulation performance

The physics and life plugins run directly in Go. Their build needs no
external compiler, generated policy tables or source rewriting.

## What the engine reuses

* **Colliders.** The world store reads typed collider, global transform and
  stable ID columns together. It checks for the optional compound once per
  table. Other stores can use ordinary component views. A compact slice
  holds entity handles, IDs, component snapshots and scan positions.
  Unchanged static primitives can reuse their slots without reading the
  separate shape, mesh and mass caches. A changed handle, ID or input bit
  invalidates the corresponding entry. The previous scan length excludes
  leftover slots after removals. The first scan after restore checks the
  saved key count even if the current world is empty.
* **Static collision tree.** Small edits refresh changed leaves and their
  ancestors. Cached centroid ranges prove that the median partitions and
  leaf order still match a fresh build. If the proof fails, rebuild with
  median selection and a bounded sort fallback. The extra storage is a
  leaf index and a scratch center per shape, plus refit metadata per node.
* **Overlap queries.** A sphere or capsule against a box can often decide
  penetration from the endpoints or a conservative lower bound. Ambiguous
  cases keep the full distance search. Contact queries still compute
  normals and contact points.
* **Rigid bodies.** A box reuses its normalized orientation and, for a
  centered mass, its collider center. After integration, the solver saves
  each point's separation for the next velocity pass. Changing a pose
  between these passes would invalidate this reuse. Sleeping piles keep
  the store revision unchanged unless a velocity needs correction.
  A static collider or a ground deck that changes wakes only the bodies
  beside where it was or is.
  Wake propagation updates the sleep flags on the sorted bounds. Bounds
  and margins stay fixed during this loop. Contact forces accumulate in
  the post-integration solve and zero restitution skips all rebound passes.
  Scalar rotation helpers keep the same float32 rounding and impulse order.
  Contact rows write directly into the solver's storage. They compute
  pre-impact speed only for contacts with restitution. Matching a point
  to the previous tick compares squared distances in each body's frame.
* **Residents.** An independent one-second walk can consume its next
  prepared cell directly. Arrivals, expired plans, longer advances and
  shared stations use the general simulation. Live residents keep the
  interpolation endpoints of their current step and an entity handle.
  Between game seconds the plugin visits only the indices of visible
  residents. Game seconds, streaming changes, restores and structural
  edits trigger a new scan. The store tracks the last spawn, destroy,
  component addition or removal separately from ordinary pose changes.
  Stores without that capability recheck handles on every revision.
  The plugin reads live transforms each frame to correct external pose
  edits. Missing roots use the usual spawn path. When everyone is hidden,
  the town still simulates offscreen.
* **Transform propagation.** A root's cached global pose doubles as its
  last local pose. Gaining a parent refreshes the separate child cache.
  The engine still checks direct edits to the live global pose and saves
  the previous pose before overwriting it.
  With incremental readers, propagation records every changed entity in
  sweep order. Otherwise it publishes the same count in one atomic update.
* **Asset baking.** Opening one sub-asset looks up its object hash without
  building a list of all the outputs. A rebake publishes a new map of
  hashes, so readers can finish with the previous one. Only `Bake` builds
  the public output list and warnings. The file watcher still uses its
  configured polling and debounce intervals.
* **Lighting.** Equal light bytes prove a match. Differences trigger exact
  field comparisons so padding cannot cause a false edit. On a stable
  view, up to eight selected lights can move within their priority groups.
  CPU clustering patches changed mask bits before shifting the cached
  records and intersections. It computes new volumes only for edited
  lights. Each view retains an index and a float32 score per visible
  light, including overflow. More edits, budget crossings, visibility
  changes, shadows and GPU clustering use full selection on an edit.
  A moving camera tests spotlight depth before computing radial distance.
  Advancing or hiding smoke wakes a cached view
  even when the camera is stationary.

## Measuring a change

Use a fixed iteration count for each before/after pair. A longer run may
cover different shifts, rest periods or contact configurations. Build both
versions with the same Go version, architecture settings and benchmark
fixtures. For example, add `-benchtime=460x` for 460 iterations of
`BenchmarkBodies/awake`. Each iteration of `BenchmarkBodies/falling`
advances 120 ticks, so use its `ms/tick` metric for individual ticks.
For a quick exploratory run from the module root use

```sh
go test -tags nullbackend -pgo=off ./core/contracts/world ./core/store ./physics/... ./worlds/life
go test -tags nullbackend -pgo=off -run '^$' -bench '^BenchmarkPropagate' -benchmem -count=3 ./core/store
go test -tags nullbackend -pgo=off -run '^$' -bench '^BenchmarkBakerManyOutputs$' -benchmem -count=3 ./assets/bake
go test -tags nullbackend -pgo=off -run '^$' -bench '^(BenchmarkColliderTick|BenchmarkOverlapBox|BenchmarkOverlapCapsule|BenchmarkBodies)$' -benchmem -count=3 ./physics
go test -tags nullbackend -pgo=off -run '^$' -bench '^(BenchmarkIdleTownFrame|BenchmarkPartialTownFrame|BenchmarkUnloadedResidents|BenchmarkResidentFrame|BenchmarkDenseColliders|BenchmarkResidentSecond|BenchmarkResidentMixed)$' -benchmem -count=3 ./worlds/life
go test -tags nullbackend -pgo=off -run '^$' -bench '^(BenchmarkReusedLighting|BenchmarkRenderIfChangedIdle)$' -benchmem -count=3 ./render
```

`PropagateRoots` moves 0, 64 or all 4,096 roots per pass.
`BakerManyOutputs` opens one of 128 sub-assets, reads all of them or
rechecks the unchanged source after warming the disk cache.
`ResidentSecond` measures a simulated second in a town of 1,024 people.
`ResidentFrame` drives a headless engine frame with world propagation and
physics installed. These residents have no individual colliders.
`PartialTownFrame` keeps 32 of 1,024 residents visible in a single cell.
`DenseColliders` uses 4,096 live items with colliders. `IdleTownFrame` adds
1,024 residents at home, each with a collider, and checks that the world
revision stays unchanged. `UnloadedResidents` advances the same number of
roaming NPCs without live roots. Lighting and idle submission benchmarks
use a null device. Measure game FPS separately on a rendered workload.
