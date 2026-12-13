# Process plugins

Use an executable written in Rust, C++ or another language as a Trogon service. The game registers one [Process](process.go) with the other core plugins. App startup launches the child and checks its protocol. Calls reuse the same process until shutdown. The child can keep caches and state between calls.

## Run an example

From the SDK root with Rust 2021 or C++17, build either plugin. Each chooses the first highest-scoring destination. The [Go host](examples/host/main.go) checks the result and asks Trogon navigation for a route.

```sh
export GOWORK=off CGO_ENABLED=0

rustc --edition=2021 plugin/examples/rust/main.rs -o /tmp/pick-rust
go run ./plugin/examples/host /tmp/pick-rust

c++ -std=c++17 plugin/examples/cpp/main.cpp -o /tmp/pick-cpp
go run ./plugin/examples/host /tmp/pick-cpp

go test -v ./plugin/...
```

Both print `goal=3 route=[{0 0} {3 0}]`. The tests run each example when its compiler is available. Protocol and lifecycle tests use a Go helper subprocess and always run on desktop hosts.

## Connect a game

Import `github.com/trogonengine/trogon/plugin`. Register the handle at the composition root and keep it to call the process. Other core plugins can require the capability `game.pick-goal` to depend on its initialization.

```go
picker, err := plugin.New(plugin.Config{
    ID: "game.pick-goal",
    Path: absoluteExecutablePath,
    Timeout: 500 * time.Millisecond,
    Stderr: os.Stderr,
})
if err != nil {
    return err
}
app := trogon.NewSimulation(picker)
if err := app.Start(); err != nil {
    return err
}
defer app.Shutdown()

reply, err := picker.Call(app.Context(), 2, []byte{0, 10, 4, 18, 3})
if err != nil {
    return err
}
// The example contract returns a little-endian cell index.
if len(reply) != 4 || binary.LittleEndian.Uint32(reply) >= 5 {
    return errors.New("invalid goal")
}
```

Use the [Rust module](rust/trogon.rs) or [C++ header](cpp/trogon.hpp) to implement a handler. The helpers manage startup, framing, response IDs and shutdown. Define the operation numbers, payload format and validation rules in your game. The examples use operation 2, one byte per cell and zero for an unavailable destination.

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
