# Form a multiplayer roster

Run one `lobby.Directory` on a trusted host. The directory holds waiting
rooms in memory and can serve multiple games or regions. Your application
authenticates the player, calls the directory with that player's public
key and sends responses to the client. A client-supplied key alone cannot
establish identity.

## Match players

Create a directory once at startup. The limit counts rooms, including
full rooms waiting to start.

```go
directory, err := lobby.New(128)
if err != nil {
    return err
}
queue := lobby.Queue{
    Match: online.Match{Build: 12, Rules: 7, Content: 3},
    Region: "south", MinPlayers: 2, MaxPlayers: 4,
}
room, err := directory.FindOrCreate(playerKey, queue)
if err != nil {
    return err
}
```

- **Automatic matching** picks the fullest open room with exactly the
  requested queue. The oldest room wins a tie. Selection and admission
  occur in a single operation.
- **Manual browsing** uses `directory.List(queue)` and
  `directory.Join(room.ID, playerKey, queue.Match)`. To host a separate
  group, call `directory.Create(playerKey, queue)`. The browser may be
  stale by the time the player joins. Refresh on `ErrFull` or `ErrNoRoom`.
  Send only the room ID and occupancy to a public browser.
- **Limits** range from 1 to 255 human players. The dedicated server
  needs one extra slot. Check `online.MaxCommand(queue.MaxPlayers+1)`
  for the per-player command budget on a dedicated server.
- **Membership** is exclusive while waiting. A player can switch rooms
  by calling `Leave` first. The next member becomes owner if the owner
  leaves. Empty rooms close automatically.

## Keep seats current

Call `directory.Advance(elapsed)` once per host timer interval with the
time since the preceding call. A new or renewed seat expires after
`lobby.Lease` (30 seconds) of accumulated time. Renew a waiting player's
seat on receipt of a heartbeat, for example every ten seconds with
`directory.Heartbeat(room.ID, playerKey)`. Call `Leave` on disconnect
when possible. Room reads have no effect on expiry.

## Start the game

Each member, including the owner, calls
`directory.SetReady(room.ID, playerKey, true)` when ready. It renews the
seat as well. A change of membership clears all votes. Refresh the
roster with `directory.Room(room.ID)` to show each member's status.

The owner calls `directory.Start(room.ID, ownerKey, serverKey.Public())`
once the minimum player count is met and all members are ready. The
result contains the match identifiers and the complete list of keys
in slot order. The dedicated server occupies slot zero. Human players
follow in join order.

```go
roster, err := directory.Start(room.ID, ownerKey, serverKey.Public())
if err != nil {
    return err
}
return server.Run(ctx, server.Config{
    Key: serverKey, Players: roster.Keys[1:], Game: buildGame,
    Online: func(c *online.Config) { c.Match = roster.Match },
})
```

For a player-hosted game, pass `netcode.PublicKey{}` as the server key.
The owner then occupies slot zero. Each participant uses the complete
`roster.Keys`, its own slot index and `roster.Match` in `online.Config`.

On success the directory removes the room and releases every seat.
Retain the returned roster to retry startup or resume a saved game.
The application handles host address distribution and tracks active
games. The directory only stores groups waiting to play.

Run the checks from the SDK root.

```sh
go test -race -count=1 ./network/netcode/services/lobby
```

## Distribute queues

Run an independent directory and HTTP handler on each host. Configure
all hosts with the same name-to-URL mapping and a mutually authenticated
HTTP client. Only expose the handler to trusted game hosts.

```go
peers := map[string]string{
    "east": "https://east.example.org/lobby",
    "west": "https://west.example.org/lobby",
}
cluster, err := lobby.NewCluster("east", peers, directory, peerClient, authorizePeer)
if err != nil {
    return err
}
mux.Handle("/lobby", cluster)
room, err := cluster.FindOrCreate(ctx, playerKey, queue)
```

The game authenticates players before making calls. Each queue has one
owner selected by rendezvous hashing. Requests from any host reach the same
directory for admission and ready votes. Keep the queue and room ID together
for `Room`, `Heartbeat`, `SetReady`, `Leave` and `Start`. Advance the
local directory on each host, even if it receives no local players.

Any host can show a room browser with `cluster.List(ctx, queue)`. It asks
the owner of that queue and returns the same rooms as `directory.List`: open
seats only, fullest first, then oldest. Take a seat with
`cluster.Join(ctx, queue, room.ID, playerKey)`. If the owner cannot be
reached, `List` returns an error instead of an empty list. Call it once per
queue to show several regions or modes.

Membership is exclusive within an owner. A game requiring one seat across
different owners must enforce that rule at its authenticated gateway.
Drain rooms before changing the peer set. A failed owner makes its queues
unavailable and a restart loses its in-memory rooms. Other owners continue
serving their queues. The [cluster test](cluster_test.go) exercises
simultaneous arrivals, roster creation and an unreachable owner.

## Keep rooms available across server restarts

Use `NewSQLCluster` on each game server to share a pool without a fixed set of
hosts. Each server opens its own `database/sql` connection pool. Route each
authenticated request to any healthy game server. No peer HTTP handler or
`Advance` timer is needed in this mode.

```go
cluster, err := lobby.NewSQLCluster(ctx, db, "ranked", 128)
if err != nil {
    return err
}
room, err := cluster.FindOrCreate(ctx, playerKey, queue)
```

All servers use the same writable database, pool name and room limit. Keep
their clocks synchronized. The constructor creates `trogon_lobby`,
`trogon_lobby_leases` and `trogon_lobby_starts` and a row for this pool if
needed. Use a deadline
for each operation. The application supplies its database driver. Restrict
database access to trusted servers and authenticate the caller before
using a player key. The database holds membership and public keys.

The pool holds all queues in one bounded snapshot. Mutations check the
revision in SQL and retry on contention, also while another connection
has a SQLite file locked, for about five seconds. A player can hold one seat across
all queues in the pool. Each seat's 30-second lease has a row of its own,
and a heartbeat updates only that row.
Requests expire old seats even after a restart. A successful `Start`
removes the room and stores the roster in the same transaction.
`List` reads the pool on any server and leaves out expired seats.

If the reply is lost, call
`cluster.RecoverStart(ctx, queue, room.ID, owner, server)` on any server
with the original arguments. A receipt is readable for ten minutes
(`StartRetention`). A missing, mismatched, confirmed or expired receipt
returns `ErrNoRoom`. Use a fresh context if the original deadline passed.
Recovery is read-only. Deduplicate launches by pool and room ID in the
game's durable storage. Once the game has saved the roster, call
`cluster.ConfirmStart(ctx, queue, room.ID, owner, server)`. Repeating the
confirmation is safe. Later starts clean up expired receipts in the pool.
HTTP clusters return `ErrNoSharedStore` for both operations.

This mode is intended for modest pools. Heartbeats cost the same in a pool
of any size, but each arrival, departure, vote and start rewrites the
snapshot. On a SQLite file that took about 3 ms with 200 waiting players and
15 ms with 2,000, one change at a time. Use separate pools beyond that. They
reduce contention and have independent membership. Database
availability is still required. An outage returns an error and leaves the
local server without a second copy of the queue.

The default tests use independent connections to a SQLite file. To run
the same restart and contention checks against PostgreSQL, set
`TROGON_TEST_POSTGRES` to a disposable database connection string and
run `go test -race -count=1 -run '^TestPostgres' ./network/netcode/services/lobby`
from the SDK root. The tests create tables and clean up after themselves.
