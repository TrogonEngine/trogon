# Dedicated games

## Publish a running game

Leave `Config.Listing` nil to keep discovery off. To publish games from
one host process, create a [directory](../services/directory/README.md) and give
each server its own listing.

```go
cfg.Listing = &server.Listing{
    Directory: games, Name: "Harbor", Region: "eu",
    Advertise: netip.MustParseAddrPort("127.0.0.1:0"),
}
```

Serve `games` as an HTTP handler and call `games.Advance(elapsed)` from a
single host timer shared by the games. Use a reachable IP for remote
clients. A zero port inherits the bound UDP port. Omit `Advertise` to use
a concrete listen address. Wildcard addresses cannot be listed.

`Run` registers the host key, actual player limit and match before `Ready`.
It updates occupancy on joins and departures, renews the lease every
10 seconds and removes the listing on exit. Startup errors prevent a
misconfigured listing from going live. A later expiry triggers a fresh
registration. A conflict is logged and retried while the game continues.

## Resume a dedicated match

Set `server.Config.SaveFile` to a private file in an existing directory.
Leave it empty for an in-memory match. The
[dedicated example](../../../examples/dedicated/main.go) can start a game
or resume its latest confirmed save with the same command.

```sh
go run ./examples/dedicated -players players.txt -key server.key -save match.json
```

Use the same server identity and player keys in the same order on every run.
The [lobby directory](../services/lobby/README.md) supplies a roster at launch.
On restart, keep that roster even if some players are offline. The file
stores public keys, protocol, tick rate and match identifiers alongside
the boundary tick, state hash, input commands and game data. Treat game
data as private. Use one writer per file.

## Add saves to a game

1. Create the play world, register checkpoint resources and state hash
   sources, and create the rollback session in `server.Config.Game`.
2. In `server.Config.Online`, set `Match`, `SaveSnapshot` and `LoadSnapshot`.
   Encode all simulation state that affects later ticks, including pending
   events. Keep the writer free of side effects since it can run during
   prediction and rollback. The encoded game state is limited to 4 MiB.
3. Set `SnapshotInterval` in ticks. Zero uses `HistoryTicks`, which defaults
   to 8,192. Choose at least one rollback checkpoint interval and at most
   the history length. The session rounds down to a checkpoint boundary.
   The example saves every 60 confirmed ticks.
4. Give clients the same state loader. After a restart, create fresh
   client sessions. A running client with the old session ID receives
   `online.ErrOtherGame`. Joining clients receive the restored state and
   the confirmed commands since that tick.

A missing save starts a new game. A malformed file, mismatched roster,
protocol, tick rate or match, or a failed load or state hash check stops
startup before `Ready`. Each new confirmed snapshot replaces the file
atomically, beside the server loop, so slow storage delays no tick. A
snapshot confirmed during a write is saved after it. A write failure
stops the server and returns an error.

A shutdown or crash loses the ticks after the last successful save.
The server discards pending predictions. It never saves speculative
game state or commits an extra partial interval at shutdown.

## Verify

Run from the SDK root. The second test needs local UDP sockets.

```sh
go test -count=1 -run '^Test(Resume|SaveFile)' ./network/netcode/online ./network/netcode/server
go test -count=1 -race -v -run '^TestLobbyRestart$' ./examples/dedicated
```

The [loopback test](../../../examples/dedicated/restart_test.go) matches
players, starts a dedicated server, sends commands, stops both ends
and reconnects a fresh client to the restored match.
