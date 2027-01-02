# Go simulation performance

The physics and life plugins run directly in Go. Their build needs no
external compiler, generated policy tables or source rewriting.

## Temporary storage and scene lifetime

`ctx.FrameSlice[T](n)` and `app.FrameSlice[T](n)` return a zeroed slice with
length and capacity `n`. A slice reserved during update can be read during
render and redraw until the next update. Draw storage expires at the next
draw or update. Parallel systems get separate reservations. Synchronize
consumers before the boundary and copy data queued for later GPU upload.
The first use of a type can allocate. Each frame half retains at most 1 MiB
of reusable pages per type and releases the pages on shutdown.

Use `world.SceneSlice[T](n)` for data shared over many frames in the same
world. Restart and destruction drop the arena's references. Ordinary Go
references held elsewhere will keep the underlying pages alive. Avoid
reserving new scene slices for temporary work in a loop.

The scene, snapshot and state-copy loaders give the Ark store the whole
component layout before assigning fields. This creates each row directly in
its final archetype. The binary reader still validates the entire input
before creating the first row.

### GC during frame slack

Build with the shared Trogon Go fork and `-tags=trogonruntime` to enable
allocation accounting and idle sweeping. After frame work, the limiter
reserves its timer margin. If at least 400 µs remain, the runtime can help
an existing sweep for up to one eighth of that slack, one thirty-second of
the frame, or 250 µs, whichever is smallest. The runtime stops after 32
spans at most. The deadline is checked between spans, so a single span
can overrun it. Go still controls collection triggers and concurrent marking.
Use the [MCP profile](studio-tools.md) to check how many spans and pages
were processed. Profiling adds two counters per goroutine and work on each
heap allocation. Measure release performance with profiling disabled, too.

For CPU training and replacing individual gameplay functions during Play,
see [Go previews in Studio](../../authoring/editor/docs/live-go.md).

## What the engine reuses

* **Physics membership.** Each physics space remembers the rigid body
  count and the character and joint handles in stable ID order. A spawn,
  destruction, component addition or removal forces a new scan. Restoring
  a checkpoint discards these lists. Stores without structural change
  tracking scan every tick. The solver reads live values each step and
  builds a separate active joint list, so a repaired joint can rejoin.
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
  A full rebuild skips wake-up bounds when the previous tick had no
  rigid bodies. Otherwise, a few changed IDs use binary searches and a
  dense edit walks the sorted lists together. The first sleeping body
  that needs those bounds triggers construction of the wake-up tree.
* **Overlap queries.** A sphere or capsule against a box can often decide
  penetration from the endpoints or a conservative lower bound. Ambiguous
  cases keep the full distance search. Contact queries still compute
  normals and contact points. If the start of a segment is already
  closest on all three axes, it wins every distance tie. The opposite
  endpoint still goes through the search because it loses ties.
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
  Each active slot stores its gravity increment and damping factors for
  the four substeps. Torque still uses the current inverse inertia.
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
  the town still simulates offscreen. Height interpolation locates the
  terrain cell once and reads the three vertices of the selected triangle.
* **Component access.** The store indexes the first 256 schema IDs
  directly and searches the sorted list for larger IDs. It clears the
  handle on destruction and checks the generation when a slot is reused.
  When a batch adds at most one entity per 16 existing entities, the
  store finds insertion points by binary search and shifts whole runs
  of entries in stable ID order. Larger batches use a linear merge.
* **Studio 3D play.** When scripts run, Studio copies the current values
  of transforms, parents and physics components to the simulation every
  tick. Once both stores agree on component membership, Studio can reuse
  the matching entity handles and component IDs. A structural edit in
  either store, a new world or a checkpoint restore forces a fresh match.
  The list holds no pointers into component storage.
* **Replay and saves.** For up to 64 registered component types, the
  reader filters each entity with a single 64-bit mask. Larger schemas
  use the full type set or individual lookups. The Ark store hashes
  live rows in stable ID order. Its slot table records which component
  types contribute to the simulation hash. Intersecting that mask with
  each row's types gives the exact columns to read in component ID order.
  Registering a new type refreshes the table. When a store implements
  `world.ListedReader`, saves, scene captures and checkpoints use the
  same row and column indices as the membership check. A structural
  edit or new type registration invalidates those indices. The reader
  holds no pointers between calls. Other stores use resolved accessors
  or `Get`. Snapshot writes reserve one byte for the
  component length. Only payloads of 128 bytes or more need to move
  to make room for a longer length. The encoded data stays the same.
* **Rollback.** An in-memory checkpoint copies each local transform as a
  single value because all three fields are authored. This preserves the
  sign of zero. Other components still use the selected fields from
  their schema. A single pass in stable ID order records entity revisions
  and the exact global poses visible to the next tick. Restoring drains
  the old store from the end, avoiding a search for each removed entity.
  `BenchmarkRollbackTick` measures a tick with changing membership and
  the following checkpoint together.
* **Transform propagation.** A root's cached global pose doubles as its
  last local pose. Gaining a parent refreshes the separate child cache.
  A world built entirely from roots needs no child pose buffer. Once a
  second sweep sees the same structure, the store keeps pointers to
  the live transform and parent columns. Any structural edit clears
  them before Ark can move a row. Checking parent links keeps the
  pointers valid. On AMD64 the store compares all 40 pose bytes using
  integer and SSE2 instructions, preserving signed zeros and NaN
  payloads. Other architectures, instrumented builds and the `purego`
  tag use the same bit comparisons in Go.
  If a leaf moves to the end of the sweep, its pointers follow it.
  A teleport or reparent resets interpolation on descendants even
  when a pose stays put. This reset alone does not force composition.
  A whole branch can stay in place if its new parent precedes it.
  When the branch changes depth, one pass updates all descendants before
  the next depth read or propagation. Reversing the order of branches or
  breaking a cycle forces a rebuild. A rebuild can reuse a parent link
  when its stable ID matches and the full handle, including generation,
  is still present. A full depth sort discards all pose bindings.
  Interpolation stores the previous pose and reuses the sweep's current
  pose, saving 40 bytes per interpolation slot on AMD64. If an entity
  lacks a global transform component, the sweep saves its old pose
  temporarily before composing the next one.
  When a parent only translates, an unchanged child adds its saved
  rotated and scaled offset to the new position. Saving the offset before
  adding the previous position avoids losing small displacements far
  from the origin. Rotation, scale and local edits still compose in full.
  The engine still checks direct edits to the live global pose and saves
  the previous pose before overwriting it.
  With incremental readers, propagation records every changed entity in
  sweep order. Otherwise it publishes the same count in one atomic update.
  On AMD64 the shared Go fork's `-d=trogonauto=1` can load float bits
  directly into integer registers for exact pose comparisons.
* **Instance buffers.** The renderer checks the matrix, color and all
  five remaining words of the GPU record before packing it again. A
  failed upload still invalidates the mirror. Projected terrain textures
  decode sRGB channels through a 256-entry table shared by all vertices.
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

## Frame scheduling

Use `app.PostCritical(fn)` for short, independent work that needs to reach
the next update promptly. For instance, a UI can post a request to cancel
a preview before other pending work runs. Keep dependent operations in
the same queue class. `Post` and `Do` run in ordinary FIFO order, and
critical jobs run in their own FIFO order. Both share a capacity and a
time budget. With both classes pending, an ordinary job gets a turn after
eight critical jobs, even across frames. Work posted during a drain waits
until the next safe point. Check the returned error for a full or closed
queue.

For a game with a positive `window.Config.MaxFPS`, try each setting
separately and compare frame times under the same load. All are opt-in.

| Setting | Effect |
| --- | --- |
| `TROGON_FRAME_BUDGET=1` | Uses half the spare time measured before the last limiter wait for the next safe point. The budget allows at least 50 µs on an overrun and caps work at one eighth of the frame or 2 ms, whichever is smaller. Removing the cap restores the usual 2 ms. A job that has started always finishes. |
| `TROGON_PRECISE_TIMER=1` | On native targets with multiple Go processors, polls the clock without yielding for the last 50 µs at most. This trades CPU time for less risk of a late wake. |
| `TROGON_PCORES=1` | On hybrid Linux machines exposing `/sys/devices/cpu_core/cpus`, narrows the calling thread's allowed CPUs during update and draw, then restores the prior mask. Missing topology, an empty intersection or a denied affinity change leaves the normal scheduling policy in place. Works without a frame cap. |
| `GODEBUG=trogonlocked=2` | With the Trogon Go fork, wakes a parked thread-locked goroutine directly when an idle Go processor is available. Leaves the last idle processor for competing runnable work. Mode 1 omits this check and mode 0 disables the shortcut. Works without a frame cap. |

Custom frame drivers can call `app.OnFrameSlack(limit.Target(), limit.Slack())`
immediately before `limit.Wait()` and pass `(0, 0)` when removing the cap.
The estimate excludes measured sleep error and the final polling interval.
An uncapped loop needs no extra timer.

For direct handoffs, read the fork's `runtime/metrics` counters
`/sched/trogon/locked/direct:events` and
`/sched/trogon/locked/fallback:events` before and after a run.
Their deltas count successful transfers and attempts routed to the ordinary
queue. Both remain zero in mode 0. Check the active policy with
`/sched/trogon/locked/mode:mode`.

## Measuring a change

Use a fixed iteration count for each before/after pair. A longer run may
cover different shifts, rest periods or contact configurations. Build both
versions with the same Go version, architecture settings and benchmark
fixtures. For example, add `-benchtime=460x` for 460 iterations of
`BenchmarkBodies/awake`. Each iteration of `BenchmarkBodies/falling`
advances 120 ticks, so use its `ms/tick` metric for individual ticks.
For a quick exploratory run from the module root use

```sh
go test -tags nullbackend -pgo=off ./foundation/core/contracts/world ./foundation/core/store ./simulation/physics/... ./environment/worlds/life
go test -tags nullbackend -pgo=off -run '^$' -bench '^BenchmarkPropagate' -benchmem -count=3 ./foundation/core/store
go test -tags nullbackend -pgo=off -run '^$' -bench '^(BenchmarkMovingParents|BenchmarkFlushChurn|BenchmarkGameTick|BenchmarkRebuild10k|BenchmarkReparentSubtree10k|BenchmarkReorderSubtrees10k)$' -benchtime=500x -benchmem ./foundation/core/store
go test -tags nullbackend -pgo=off -run '^$' -bench '^BenchmarkSimPush$' -benchmem ./authoring/editor/studio
go test -tags nullbackend -pgo=off -run '^$' -bench '^BenchmarkBakerManyOutputs$' -benchmem -count=3 ./content/assets/bake
go test -tags nullbackend -pgo=off -run '^$' -bench '^(BenchmarkPlayerTick|BenchmarkCharacterCrowd|BenchmarkColliderTick|BenchmarkOverlapBox|BenchmarkOverlapCapsule|BenchmarkBodies)$' -benchmem -count=3 ./simulation/physics
go test -tags nullbackend -pgo=off -run '^$' -bench '^BenchmarkActiveChurn$' -benchtime=300x -benchmem ./simulation/physics
go test -tags nullbackend -pgo=off -run '^$' -bench '^BenchmarkBlendProjected$' -benchmem ./environment/worlds/terrain
go test -tags nullbackend -pgo=off -run '^$' -bench '^(BenchmarkPropFrame|BenchmarkPrepareForest)$' -benchmem ./graphics/render
go test -tags nullbackend -pgo=off -run '^$' -bench '^(BenchmarkIdleTownFrame|BenchmarkPartialTownFrame|BenchmarkUnloadedResidents|BenchmarkResidentFrame|BenchmarkDenseColliders|BenchmarkResidentSecond|BenchmarkResidentMixed)$' -benchmem -count=3 ./environment/worlds/life
go test -tags nullbackend -pgo=off -run '^$' -bench '^(BenchmarkReusedLighting|BenchmarkRenderIfChangedIdle)$' -benchmem -count=3 ./graphics/render
```

`PropagateRoots` moves 0, 64 or all 4,096 roots per pass.
`Rebuild10k` checks all parent links with no edits. `ReparentSubtree10k`
moves a branch between two roots. `ReorderSubtrees10k` reverses which
branch contains the other and forces a depth sort each pass.
`PlayerTick` moves one character back and forth across a floor.
`SimPush` copies a 1,024-object play scene with one changing player pose.
`MovingParents` moves 256 parents with 15 children each. The second
case also changes every parent's orientation. Use `FlushChurn` and
`GameTick` to measure scenes where rows move between tables each tick.
`ActiveChurn` changes the horizontal velocities of 100 of 500 awake
bodies every tick, with a fixed seed and walls keeping the pile together.
`BlendProjected` colors 16,384 vertices. `PropFrame` and `PrepareForest`
measure CPU preparation and uploads to a null device.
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
