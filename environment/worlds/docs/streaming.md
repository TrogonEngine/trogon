# Loading terrain for several owners

A `worlds.terrain_focus` keeps the player on solid ground before each physics step. For lookahead, remote cameras and missions, request terrain samples from the world's [Map](../terrain/stream.go). An owner can replace its request or release it without disturbing another owner. A request only warms CPU samples. It never adds a collider, draws a mesh or gates simulation progress.

Start with the plugin defaults, then set a limit on the work admitted per tick and the resident data.

```go
cfg := terrain.DefaultConfig()
cfg.Stream = terrain.StreamBudget{
    LoadsPerTick:   4,
    MaxPatches:     128,
    MaxSampleBytes: 8 << 20,
    MaxRequests:    4096,
}
ground := terrain.NewPlugin(cfg)
```

After installing the plugin and creating a terrain, submit requests between ticks on the app goroutine. A simulation system can also submit them with read access to the terrain component and explicit ordering before `terrain.SystemGround`. Serialize access to the map.

```go
// playerID and missionID are distinct, stable, nonzero UUIDs.
// ahead is a []procedural.Cell in patch units, nearest waypoint first.
m, ok := terrain.Of(w)
if !ok {
    return errors.New("terrain plugin unavailable")
}
goal, ok := m.PatchCell(x, z) // metres, including negative positions
if !ok {
    return errors.New("destination outside terrain")
}
if err := m.RequestPatches(playerID, terrain.PlayerPath, ahead); err != nil {
    return err
}
if err := m.RequestPatches(missionID, terrain.Mission, []procedural.Cell{goal}); err != nil {
    return err
}
```

Read `m.Patch(goal)` after a tick. A successful lookup returns immutable heights and biomes for the patch plus a one-metre ring. A retained pointer keeps those samples alive after eviction. Release the request with `m.ReleasePatches(missionID)` when the mission leaves. Requests are independent of scene entities. The caller releases the owner even if its entity has been destroyed.

## Scheduling and memory

- The union of all active collision patches loads first. Mandatory ground can exceed the target. In that case `m.Streaming().OverBudget` is true and optional loading pauses until space returns.
- The remaining places go to `PlayerPath`, then `RemoteCamera`, then `Mission`. Earlier positions in a path win, then smaller Z and X. A shared cell takes the best rank of any owner. Every occurrence counts against the input limit. Out-of-range coordinates or an oversized replacement leave the previous path in place.
- At most `LoadsPerTick` new optional cells enter per tick. `Queued` counts those waiting for a turn. `Deferred` counts additional distinct cells that would exceed the resident target. A teleport or release replaces obsolete work before the next batch. Workers finish that batch within the tick.
- One patch of size S uses `5 × (S + 3)²` bytes for height and biome samples. The smaller of the patch and byte limits sets capacity. `SampleBytes` accounts for these arrays in the map window. The draw window can retain references independently. Meshes, textures, collision shapes, request metadata, transient allocations and slices retained by callers are outside the sample budget.
- Generation and reuse counts are cumulative for the current terrain. `Loaded` and `Evicted` refer to one tick. Drawing and simulation reuse an immutable patch only when source terrain, size, seed and stamps agree. The graphics upload limit remains independent.

Use request and queue counters for diagnostics only. Reissue requests from restored gameplay state. Replacing the terrain entity or changing generation settings clears its cache. The SDK's landmark tour reissues path and mission requests as it advances and drops both on arrival.

## Measure the update

Run `go test -run '^$' -bench '^BenchmarkStream$' -benchmem ./terrain` from the worlds module. The idle case holds a player and remote view in place. The teleport case moves the camera every tick before its previous batch can drain. The benchmark reports elapsed time, allocations, loads, queue length and sample bytes. Simulation admission uses cell counts so machine speed cannot change the next tick.
