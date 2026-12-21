# Multiplayer in a Go game

Run the [two-player race](../examples/multiplayer/main.go) from the SDK checkout.

```sh
CGO_ENABLED=0 go run ./examples/multiplayer
CGO_ENABLED=0 go test -short ./examples/multiplayer
```

Two apps run at 60 ticks per simulated second. Their link takes 50 ms each way and drops 5% of datagrams. After two seconds the link drops every datagram for 2.5 seconds. The guest times out and falls behind the host’s 128-tick history. It reconnects, restores the last confirmed snapshot and replays the remaining commands. Both players must confirm the same state at tick 480. The test repeats the run with fresh keys. No sockets, window or GPU are needed.

## Check a live connection between processes

[The loopback test](../examples/multiplayer/process_test.go) starts a second process and binds both UDP sockets to `127.0.0.1` on ports chosen by the OS. The parent passes a fresh invitation through the guest's standard input. All game traffic then travels over UDP.

```sh
CGO_ENABLED=0 go test -count=1 -v -run '^TestUDPProcesses$' ./examples/multiplayer
```

The default test uses the host architecture for both processes. To check a native Linux amd64 host against an emulated Linux arm64 guest, set `TROGON_QEMU_AARCH64` to your QEMU user-mode executable. The test cross-compiles the guest into a temporary directory and verifies the architecture it reports.

```sh
TROGON_QEMU_AARCH64=qemu-aarch64-static CGO_ENABLED=0 \
  go test -count=1 -v -run '^TestUDPProcesses$' ./examples/multiplayer
```

Each sender adds 50 ms of delay and 5% loss. A second after joining, the host blocks traffic both ways for 2.5 seconds. The test requires both processes to observe a timeout and reconnect, the guest to resume moving on the host, and all 8 confirmed hashes from tick 60 through 480 to match. Real packet arrival times affect which commands reach the host before their deadlines. Compare the two players in each session. The final hash can change between runs.

This check ran on Linux amd64 with QEMU 10.2.2 emulating arm64. Physical arm64 hardware and routing between machines require separate checks. Use `-count=1` to bypass Go's test cache. Short mode skips the live session. If loopback UDP is forbidden, the native test reports a skip and an explicit QEMU run fails.

## Use the packages from your own module

| Import | Responsibility |
| --- | --- |
| `github.com/trogonengine/trogon/netcode` | Authenticated connections, encrypted packets, UDP and seeded in-memory links |
| `github.com/trogonengine/trogon/netcode/rollback` | Commands, prediction, checkpoints, replay and state hashes |
| `github.com/trogonengine/trogon/netcode/online` | Host and guests, catch-up, reconnection and the app tick driver |

To try the local SDK before publishing, start at the SDK root and run the example in a temporary Go workspace.

```sh
sdk="$PWD"
tmp=$(mktemp -d)
cp examples/multiplayer/*.go "$tmp"
(
  cd "$tmp" || exit 1
  export GOWORK=off CGO_ENABLED=0
  go mod init example.org/race
  go work init . "$sdk"
  export GOWORK="$tmp/go.work"
  go test -short .
  go run .
)
```

## Connect a game

1. Give every player the same initial world, simulation seed, tick rate and command format. Read `Session.Command(player)` in fixed updates. Validate each command, including an empty one when input is absent. Keep each player's input within `online.MaxCommand(players)` bytes. Zero means that player count is unsupported.
2. Include all mutable simulation state in checkpoints and state hashes. See how the race registers its distance array with `SetCheckpointResource` and `AddStateHashSource`. Guard irreversible effects such as sound playback with `Session.Replaying()`.
3. Call `rollback.New` with the app, its world, player count and local index. Give each player a unique key pair. All peers use the same ordered public keys with the host at index zero. Preserve private keys across reconnects and keep them secret.
4. Create one `netcode.Endpoint` per player with a shared protocol name. Have the host authorize only known guests. For real sockets use `netcode.ListenUDP` in place of the simulated port. Supply the reachable host address to each guest. The [walk](../GETTING_STARTED.md#walk-together) demonstrates invitations and real UDP.
5. Pass the session, endpoint and roster to `online.New`. Install `Game.Driver` with `App.SetTickDriver`. Supply monotonic elapsed time and a function that samples local input. The driver polls and flushes the endpoint. Keep driving ticks during a disconnection so the guest can retry.
6. Compare confirmed hashes from `OnHash`. A session hashes every `rollback.Config.HashEvery` ticks, 60 by default, so a difference shows up to that many ticks late. Use `errors.As` with `*online.DivergedError` to identify the first mismatched hash checked. If `errors.Is(err, online.ErrOtherGame)`, the host started a different game. Create a fresh world and session. Close the endpoint and the UDP socket when finished.

There is no relay, address discovery or NAT traversal. For transport limits and the security model see [the package documentation](../netcode/doc.go).

## Bound host memory and support late joins

Set `online.Config.HistoryTicks` on the host to retain between 128 and 1,048,576 ticks of confirmed input. Zero selects 8,192 ticks, about 136 seconds at 60 Hz. Once the ring fills, each new tick replaces the oldest. Each slot stores up to 254 bytes of command data, plus slice and allocation overhead. Budget separately for rollback checkpoints, transport buffers and the copy of the requested command range held by each pending join.

A guest within the window receives only the missing commands. To allow longer gaps, provide `SaveSnapshot` on the host and `LoadSnapshot` on each guest. See the [race example](../examples/multiplayer/main.go) for a 16-byte game state. Without both callbacks an expired join returns `online.ErrHistoryExpired` on the guest. Restarting the guest alone cannot recover discarded history.

- Encode all mutable simulation state, including pending commands and events that affect subsequent ticks. The writer may run on predicted ticks and during rollback. Keep it free of side effects. Encoded state must fit in `online.MaxSnapshotBytes` (4 MiB).
- The host captures on rollback checkpoint boundaries at the largest multiple of `Every` within the history window. Only confirmed captures go to guests. The transfer includes the boundary tick, its state hash, the last commands for prediction and subsequent confirmed commands.
- The guest clears pending work and sets the clock to the snapshot tick before calling the loader. Validate all input, update registered resources in place and leave no references to the borrowed buffer. A rejected load or mismatched state hash restores the guest’s prior local checkpoint. The guest’s `OnHash` resumes at the snapshot boundary, skipping the intervening ticks.
- Choose a window large enough for the snapshot and backlog to arrive on the slowest supported link. A peer that falls behind the ring during transfer must reconnect.

Run `go test -count=1 -v -run 'History|Snapshot|PendingWelcome' ./netcode/online` to check memory retention, late join, reconnection and failed restores.

## Check a match before play

Give all participants the same `online.Match{Build: 1, Rules: 60, Content: 1}` in `online.Config.Match`. Choose stable public identifiers for the simulation, rules and map. The race uses the same IDs in both processes. A difference returns `online.ErrMatchMismatch` before the guest starts simulating or receives a snapshot. All-zero IDs also compare equal, so supply meaningful identifiers in production. Both peers must use the updated handshake.

The host can supply `AllowJoin` to check the current roster slot at each join and reconnect. Returning false gives that guest `online.ErrJoinDenied`. Revoking a slot affects subsequent connections. Endpoint authorization still controls access to the transport. Match IDs are public and cannot establish identity.

## Publish a score or sound once

Queue irreversible work inside the fixed update on both the original pass and any replay. Capture the tick and entity by value. The driver discards a mispredicted event and runs the corrected callback when the tick is confirmed.

```go
tick, runner := session.Tick(), playerID
session.OnConfirmed(func() { recordFinish(tick, runner) })
```

Keep callbacks short and independent of simulation state. A successful snapshot restore discards pending effects and does not play sounds from the skipped interval. Use `Replaying()` for presentation work that can tolerate incorrect predictions.
