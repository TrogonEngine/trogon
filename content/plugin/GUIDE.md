# Process plugins

Run a separate executable as a Trogon service. The game registers one [Process](process.go) with the other core plugins. App startup launches the child and checks its protocol. Calls reuse the same process until shutdown, so the child can keep caches and state between calls.

## Start with a Go plugin

Most plugins belong in the game binary. Implement `core.Plugin` and pass it to `trogon.NewSimulation` with the rest. It shares the world, the schedule and the capability graph, and a call costs a function call.

```go
type Crowd struct{ core.BasePlugin }

func (Crowd) ID() string                  { return "game.crowd" }
func (Crowd) Provides() []core.Capability { return []core.Capability{"game.crowd"} }
func (c *Crowd) Init(app *core.App) error { return nil } // resolve dependencies here

app := trogon.NewSimulation(&Crowd{})
```

The [platforms example](../../examples/platforms) is a complete one: a fixed-tick system, an event another plugin consumes, a test without a window and a rendered frame.

Choose a process plugin for any of these reasons.

- It is written in Rust, C++ or another language and the game builds without cgo.
- It ships apart from the game, such as a studio tool or a licensed solver.
- A crash or a hang in it must not take the game down.

A process plugin pays for that with serialized calls, copied payloads and no access to the world.

## Run the example

The example is a flow-field service for crowds. Many agents walking to one goal need one flood of the level, not one search each. The plugin keeps the level and a distance field per goal, and answers a whole crowd in one call.

| Operation | Request | Reply |
| --- | --- | --- |
| 2, load | Width, height, then one byte per cell in row order. Zero is walkable. | Empty. Drops the cached fields. |
| 3, steps | Goal cell, then one cell per agent. A cell is `z * width + x`. | One byte per agent: 0 arrived, 1 +x, 2 -x, 3 +z, 4 -z, 255 no route. |
| 4, stats | Empty | Fields built, then fields reused. |

The same contract is implemented in [Go](../../examples/plugin/go/main.go), [Rust](../../examples/plugin/rust/main.rs) and [C++](../../examples/plugin/cpp/main.cpp). The [host](../../examples/plugin/host/main.go) loads a level with four agents, sends one batch per tick and moves an agent only after Trogon navigation confirms the step. From the SDK root, with Rust 2021 or C++17 for the foreign builds:

```sh
export GOWORK=off CGO_ENABLED=0

go build -o /tmp/flow-go ./examples/plugin/go
go run ./examples/plugin/host /tmp/flow-go

rustc --edition=2021 examples/plugin/rust/main.rs -o /tmp/flow-rust
go run ./examples/plugin/host /tmp/flow-rust

c++ -std=c++17 examples/plugin/cpp/main.cpp -o /tmp/flow-cpp
go run ./examples/plugin/host /tmp/flow-cpp

go test -v ./content/plugin/...
```

Each prints `ticks=13 stranded=1 fields built=1 reused=12`. Thirteen batches moved the crowd and the level was flooded once. One agent is walled in and the host confirmed that with its own search.

The tests hold all three plugins to the same replies and skip a language whose compiler is missing. Protocol and lifecycle tests use a Go helper subprocess and always run on desktop hosts.

## Wrap a native library

The [saves example](../../examples/plugin/saves/main.cpp) keeps save slots in SQLite, which a game built without cgo cannot link. Its [host](../../examples/plugin/saves/host/main.go) hides the byte protocol behind a typed `Saves` API, writes two slots, restarts the plugin and reads them back. It needs the SQLite development files.

```sh
c++ -std=c++17 examples/plugin/saves/main.cpp -lsqlite3 -o /tmp/saves
go run ./examples/plugin/saves/host /tmp/saves /tmp/saves.db
```

It prints `slots=[autosave slot-1] autosave: room=sluice tick=1200 position=[4 0 -2.5]`. Operation 2 writes a slot (name length, name, save), 3 reads one by name and 4 lists them. The database path is passed in `Config.Args`.

The service reports a missing slot only when the query finds no row. A database error, a save over 1 MiB or a slot list over 1 MiB returns a request error. The host can still read other slots on the same connection. Install the `sqlite3` command alongside the development files to run the tests that modify the database from a second connection.

For a plugin compiled into the game, see the [platforms example](../../examples/platforms).

## Connect a game

Import `github.com/trogonengine/trogon/content/plugin`. Register the handle at the composition root and keep it to call the process. Other core plugins can require the capability `game.crowd` to depend on its initialization.

```go
crowd, err := plugin.New(plugin.Config{
    ID: "game.crowd",
    Path: absoluteExecutablePath,
    Timeout: 500 * time.Millisecond,
    Stderr: os.Stderr,
})
if err != nil {
    return err
}
app := trogon.NewSimulation(crowd)
if err := app.Start(); err != nil {
    return err
}
defer app.Shutdown()

// Goal cell 26, then agents at cells 0 and 27.
steps, err := crowd.Call(app.Context(), 3, []byte{26, 0, 0, 0, 0, 0, 0, 0, 27, 0, 0, 0})
if err != nil {
    return err
}
// Never trust a reply. Check its shape here and each step before moving an agent.
if len(steps) != 2 {
    return errors.New("invalid steps")
}
```

## Write the plugin

A handler receives an operation number and the request bytes. It returns reply bytes or rejects the request with a message. Use `plugin.Serve` in Go, the [Rust module](rust/trogon.rs) or the [C++ header](cpp/trogon.hpp). Each manages startup, framing, response IDs and shutdown.

```go
func main() {
    s := &service{}
    if err := plugin.Serve(os.Stdin, os.Stdout, s.handle); err != nil {
        fmt.Fprintln(os.Stderr, err)
        os.Exit(1)
    }
}

func (s *service) handle(op uint32, payload []byte) ([]byte, error) {
    switch op {
    case 2:
        return nil, s.load(payload)
    case 3:
        return s.steps(payload)
    }
    return nil, errors.New("unknown operation")
}
```

Define the operation numbers, payload format and validation rules in your game. State lives in the handler's receiver or closure for the life of the process. Bound whatever it caches: the example keeps at most 64 fields.

Calls are synchronous and serialized per process. Bundle work into a request such as a navigation batch or level import. For interactive work, call from a plugin-owned task and apply validated results through `app.Do` at a safe point. Keep external I/O outside deterministic simulation ticks. Record accepted results as inputs for replay.

A rejected request returns a `*plugin.RemoteError` and leaves the session usable. Transport failure, a protocol violation or cancellation during I/O terminates the child. Further calls return `plugin.ErrClosed`. A context can also cancel a queued request without stopping the active call. The default timeout is two seconds per exchange, including the handshake and shutdown. Pass a context deadline to bound queue time too.

Only launch trusted executables by an absolute path chosen by the host. There is no shell or automatic discovery. By default the host passes no environment variables beyond OS requirements. Set `Config.Env` explicitly when needed. The program runs with the user's OS permissions, without a sandbox. Child processes must own and clean up their own descendants. Browser builds cannot launch executables. The SDK remains buildable with cgo disabled and requires no native toolchain until you build a foreign plugin.

## Implement another language

Use binary stdin and stdout, with stderr reserved for diagnostics. Each request and each response has a 16-byte header and immediately follows it with exactly the declared payload bytes. Flush each complete frame. All integers are unsigned 32-bit little-endian.

| Byte offset | Request | Reply |
| --- | --- | --- |
| 0 | Four ASCII bytes `TGP1` | Same magic |
| 4 | Sequence number starting at 1 | Echo the request sequence number |
| 8 | Operation | 0 for success or 1 for a rejection with a UTF-8 message |
| 12 | Request size in bytes | Reply size in bytes |

The maximum payload in either direction is 1,048,576 bytes. No unsolicited output is permitted. The first request is operation 0 (hello). The last is operation 1 (shutdown). Both have empty bodies and expect empty success replies. Exit with code zero after flushing the shutdown reply. Operations 2 and above belong to the application. A handler must check its own input shape and the host must validate outputs before changing game state.

## Isolate a Go plugin and set a memory ceiling

Use one process per failure boundary. A Go child can register the existing plugin and its dependencies in a local app, then expose selected operations through the same TGP1 protocol as the foreign plugins.

```go
// In the child executable. Keep stdout reserved for TGP1.
worker := &Crowd{}
app := trogon.NewSimulation(worker)
err := plugin.ServeApp(os.Stdin, os.Stdout, app, worker.handle)
if err != nil {
    log.Fatal(err)
}
```

`ServeApp` starts the app before accepting requests and shuts it down when the connection ends. The handler can call `app.Frame` or step a manual driver on a request. The child owns its own world. Encode the data it needs in the handler's requests and replies. See [two independent ticking plugins](isolation_test.go) for a runnable example.

```go
crowd, err := plugin.New(plugin.Config{
    ID: "game.crowd", Path: absoluteExecutablePath,
    Optional: true,             // the game can run without crowd simulation
    MaxResidentBytes: 128 << 20, // sampled resident budget of 128 MiB
    MaxMemoryBytes: 2 << 30,     // hard address space limit of 2 GiB
})
if err != nil {
    return err
}
app := trogon.NewSimulation(crowd)
```

By default a failed launch or handshake fails app startup. Set `Optional` only when the game can continue without the service. If that child crashes or exceeds its budget during startup, the host keeps the handle registered and starts the other plugins. `Call` then reports both `plugin.ErrClosed` and the startup cause. A capability indicates a registered handle. Check the call result before applying a reply. Handle a failed call locally, keep the last good game state and use `Restart()` between frames once the cause is fixed. Each restart reports its own error and enforces the same limits.

Choose each value independently per executable. Both controls are opt-in on Linux. The example values are illustrative. Measure the workload including initialization and keep room for bursts.

**Resident memory.** With `MaxResidentBytes` enabled the host reads Linux procfs after each handshake and request and every 25 ms, including while idle or stuck. If the resident high-water mark exceeds the budget, the host terminates and reaps that child. The active or next call reports `errors.Is(err, plugin.ErrMemoryLimit)`. This can overshoot between samples. Shared pages count toward each process and child processes are excluded. A requested monitor that cannot read counters fails closed.

```go
if usage, ok := crowd.Memory(); ok {
    log.Printf("crowd RSS %d bytes, peak %d bytes",
        usage.ResidentBytes, usage.PeakResidentBytes)
}
```

The most recent sample remains available after a failure. Restart clears the measurements for the new child. Disabled monitoring starts no watcher.

**Virtual address space.** On Linux with util-linux at `/usr/bin/prlimit`, the kernel enforces both soft and hard `RLIMIT_AS` before the executable starts. Set a different byte count on each Config. Zero inherits the existing limits. A nonzero request fails closed on unsupported systems or when the launcher is missing. Allow for virtual reservations, shared libraries and runtime overhead. This ceiling measures address space. Resident RAM may be much smaller. An allocation can return an error or the child can terminate. Descendants inherit limits individually and do not share a combined quota.

Handle transport errors at the call site. A child panic, crash, timeout or fatal allocation failure during a call closes only that handle. Other plugins can keep working. After a failed exchange, call `crowd.Restart()` between frames to launch the same executable with the same limits and capability. Restore service state explicitly before sending dependent work. A remote request rejection leaves the session usable. A required plugin that fails the initial handshake still fails app startup. In-process plugins that share the host's memory cannot receive independent kernel limits.

## Reload one Go worker during play

Use [Live](live.go) in a development host that owns the state it needs to preserve. Build the initial worker with `go build -o /absolute/path/to/worker .` from its main package. Keep that source tree outside the watched game package. Both packages must be buildable in the host's Go environment. Register the live handle as usual.

```go
const restore = plugin.FirstOperation + 3
crowd, err := plugin.NewLive(plugin.Config{
    ID: "game.crowd", Path: workerExecutable, Optional: true,
    Timeout: 500 * time.Millisecond,
}, workerSourceDir, restore)
if err != nil {
    return err
}
app := trogon.NewSimulation(crowd)
```

On a source save, the host builds this package in a private temporary directory while the current worker serves calls. The builder uses the host environment, toolchain and cache. The candidate uses the configured arguments, worker environment, timeout and memory limits. It must pass the TGP1 handshake. The old and new workers can briefly coexist, each with its own limits. Use only trusted local code and avoid acquiring exclusive external resources during candidate startup.

Keep an authoritative snapshot in the game, for example the last tick returned by a worker. Between frames, with other calls quiescent, offer that snapshot to a ready replacement.

```go
if crowd.Status().Ready {
    state := binary.LittleEndian.AppendUint64(nil, lastTick)
    changed, err := crowd.Apply(ctx, state)
    if err != nil {
        log.Printf("keeping current crowd: %v", err)
    } else if changed {
        log.Printf("crowd generation %d", crowd.Status().Generation)
    }
}
```

The worker's existing `ServeApp` handler needs one application operation. Validate the snapshot, restore it, then encode the actual restored state without advancing the simulation.

```go
case restore:
    if len(data) != 8 {
        return nil, errors.New("invalid crowd tick")
    }
    worker.tick = binary.LittleEndian.Uint64(data)
    return binary.LittleEndian.AppendUint64(nil, worker.tick), nil
```

Use a deterministic encoding up to `plugin.MaxPayload`. Apply waits for this one exchange, bounded by the context and configured timeout. The previous worker stays active through build, startup and restore errors. A different reply, cancellation or superseding rebuild also prevents adoption. A crash after adoption follows the ordinary restart path with the newly accepted executable. Restart starts fresh. Full game rebuilds still reset the game.

`Status()` reports progress, the last build and startup duration, generation, active limits and diagnostics. Use `Rebuild()` for changes outside the watched source tree, including dependencies or embedded data. On Linux, `SetLimits(residentBytes, virtualBytes)` stages a replacement using new limits. Apply the replacement as above. Failure leaves the prior limits in force. Stop the app normally to reap workers and remove temporary builds. [The lifecycle test](live_test.go) exercises failure, replacement, restart and shutdown.

### Measure gameplay calls

The [live Go function adapter](livego/function.go) keeps its request buffer on the simulation thread. The process host sends payloads up to 1008 bytes with their TGP1 header in one write and reuses a deadline timer for the lifetime of each child. A caller can still cancel a blocked exchange. Responses remain owned by the caller.

Run `go test -run '^$' -bench '^BenchmarkLiveRoundTrip' -benchmem ./content/plugin` from the SDK root to measure a 96-byte request and reply over real pipes. The two cases use a background context and a cancellable context like the one passed to a gameplay system. Allocation counts cover the host process. The benchmark excludes worker builds, startup and gameplay logic.

### Expose live workers to Studio

With the editor’s `preview` package, pass your registered handles to `preview.Run(app, draw, crowd)`. The live plugin inspector reads the worker PID, build status, active limits and memory samples. It can request a rebuild or stage limits. The game continues to call `Apply` with its own state at a frame boundary. Only pass handles the operator may control. Workers omitted from this list continue running privately.

### Validate a stateless service

[The Pine Crossing example](../../examples/expedition) uses a generator and a route planner. Pass the normal request operation to `NewLive`. Between frames, use `ApplyChecked` to test a replacement with real input.

```go
var next []nav.Cell
changed, err := scout.ApplyChecked(ctx, encodedBoard, func(reply []byte) error {
    var err error
    next, err = board.CheckRoute(reply)
    return err
})
if changed {
    route = next
}
```

Keep the validator short and do not call back into the same live worker while it holds the call lock. The worker timeout covers the exchange. The host owns the validation time. Publish staged results only when `changed` is true, since a newer save or cancellation can supersede a validated result. For byte-for-byte state restore, keep using `Apply`.
