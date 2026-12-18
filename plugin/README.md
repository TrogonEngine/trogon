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

The [platforms example](../examples/platforms) is a complete one: a fixed-tick system, an event another plugin consumes, a test without a window and a rendered frame.

Choose a process plugin when the code cannot be compiled in:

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

The same contract is implemented in [Go](examples/go/main.go), [Rust](examples/rust/main.rs) and [C++](examples/cpp/main.cpp). The [host](examples/host/main.go) loads a level with four agents, sends one batch per tick and moves an agent only after Trogon navigation confirms the step. From the SDK root, with Rust 2021 or C++17 for the foreign builds:

```sh
export GOWORK=off CGO_ENABLED=0

go build -o /tmp/flow-go ./plugin/examples/go
go run ./plugin/examples/host /tmp/flow-go

rustc --edition=2021 plugin/examples/rust/main.rs -o /tmp/flow-rust
go run ./plugin/examples/host /tmp/flow-rust

c++ -std=c++17 plugin/examples/cpp/main.cpp -o /tmp/flow-cpp
go run ./plugin/examples/host /tmp/flow-cpp

go test -v ./plugin/...
```

Each prints `ticks=13 stranded=1 fields built=1 reused=12`. Thirteen batches moved the crowd and the level was flooded once. One agent is walled in and the host confirmed that with its own search.

The tests hold all three plugins to the same replies and skip a language whose compiler is missing. Protocol and lifecycle tests use a Go helper subprocess and always run on desktop hosts.

## Wrap a native library

The [saves example](examples/saves/main.cpp) keeps save slots in SQLite, which a game built without cgo cannot link. Its [host](examples/saves/host/main.go) hides the byte protocol behind a typed `Saves` API, writes two slots, restarts the plugin and reads them back. It needs the SQLite development files.

```sh
c++ -std=c++17 plugin/examples/saves/main.cpp -lsqlite3 -o /tmp/saves
go run ./plugin/examples/saves/host /tmp/saves /tmp/saves.db
```

It prints `slots=[autosave slot-1] autosave: room=sluice tick=1200 position=[4 0 -2.5]`. Operation 2 writes a slot (name length, name, save), 3 reads one by name and 4 lists them. The database path is passed in `Config.Args`.

The service reports a missing slot only when the query finds no row. A database error, a save over 1 MiB or a slot list over 1 MiB returns a request error. The host can still read other slots on the same connection. Install the `sqlite3` command alongside the development files to run the tests that modify the database from a second connection.

For a plugin compiled into the game, see the [platforms example](../examples/platforms).

## Connect a game

Import `github.com/trogonengine/trogon/plugin`. Register the handle at the composition root and keep it to call the process. Other core plugins can require the capability `game.crowd` to depend on its initialization.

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
