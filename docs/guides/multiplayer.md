# Multiplayer in a Go game

Run the [two-player race](../../examples/multiplayer/main.go) from the SDK checkout.

```sh
CGO_ENABLED=0 go run ./examples/multiplayer
CGO_ENABLED=0 go test -short ./examples/multiplayer
```

Two apps run at 60 ticks per simulated second. Their link takes 50 ms each way and drops 5% of datagrams. After two seconds the link drops every datagram for 2.5 seconds. The guest times out and falls behind the host’s 128-tick history. It reconnects, restores the last confirmed snapshot and replays the remaining commands. Both players must confirm the same state at tick 480. The test repeats the run with fresh keys. No sockets, window or GPU are needed.

## Choose who simulates

| | Everyone, `network/netcode/rollback` | The server alone, `network/netcode/replicate` |
| --- | --- | --- |
| Suits | Small matches: fighting, racing, co-op | Large worlds and many players |
| Travels | The commands of all players | What changed near each player |
| Simulation | Must give the same bits on every computer | Need not |
| A changed game program | Can show the whole world | Gets only what its player may see |
| Your own entity | Predicted for you | Predicted with your own function |

The rest of this guide is about the first, except for [the next section](#let-the-server-own-the-world).

## Let the server own the world

[`replicate`](../../network/netcode/replicate/doc.go) copies part of a server's world to each player. The [example](../../network/netcode/replicate/example_test.go) is a complete program with a server, a player and a lossy link.

```go
// On both sides, with the same list:
layout, err := replicate.NewLayout(app.MustResource[*world.Types](),
	replicate.Component{Name: "world.transform"},
	replicate.Component{Name: "game.health"},
	replicate.Component{Name: "game.cards", OwnerOnly: true})

// On the server:
server, err := replicate.NewServer(replicate.ServerConfig{Store: store, Layout: layout, Radius: 80})
err = server.Track(crate, replicate.Options{})             // only tracked entities travel
player := server.Add(peer)                                 // on netcode.EventConnected
err = server.Track(body, replicate.Options{Owner: player})

// In each tick of the server:
endpoint.Poll(now)
server.Receive()
for _, c := range server.Clients() {
	if _, command, ok := c.NextCommand(); ok {
		move(c, command) // check it first: it comes from the player's program
	}
	c.SetView(eyes(c))
}
// ... simulate, and every third tick:
err = server.Send(tick)
endpoint.Flush(now)
```

The player's side has a `View`. Call `Receive` after the endpoint's `Poll`, `Step` once a tick, and `Send` before `Flush`. Send one command a tick, with a counter of its own:

```go
// After a long silence of the server SendCommand returns an error. The numbers
// must have no gap, so the next command gets the number of the one refused.
if session.Connected() && session.SendCommand(next, command) == nil {
	next++
}
```

Say in a command which keys the player holds, not only what was pressed in that tick. When commands wait at the server, such as after a short gap in the connection, `NextCommand` skips one now and then until they are on time again.

- **Distance.** `Radius` is how far a player sees. `Always` in the options shows an entity to everyone, and `Visible` in the server's settings can hide one, such as behind a wall or of the other team.
- **Parents.** If entities stand on others, such as a crew on a ship, put `world.parent` in the layout and track the parents too. A player who sees the sailor then also gets the ship, even beyond `Radius`. When `Visible` hides the ship, it hides the crew as well.
- **Traffic.** `BytesPerSend` limits what one player gets, 4 KB a send by default. When that is not enough, the player's own entities go first, with up to half of it, then near ones, and the others follow. Give an entity that the player predicts a higher `Priority` if the player owns many.
- **Movement.** Others are shown two sends late, so that they move evenly. If `BytesPerSend` makes an entity wait for longer than that, it moves in steps: raise the limit, or `Delay` in the view's settings. The player's own entity moves at once with a `Predictor`: take the server's answers in `OnOwn` and pass them to `Correct` together with `View.Applied`.
- **Scene.** For entities that the players load with their scene, set `Scene`. Players who come later then also learn what was destroyed and which components were removed.
- **Limits.** 64 components, and 1,091 bytes for each. A changed component travels whole, so keep what changes often apart from what is large.
- **When the session ends**, call `View.Clear` and make a new `View` for the next one.

One send of 5,000 moving entities to 64 players who see about 100 each takes 2.3 ms on an Intel i7-12700. That is the server's work without encryption and without the simulation. No run over the Internet is recorded yet.

### Let the engine run the server

`server.RunWorld` is the loop above for a dedicated server: no window, GPU, audio or player at the machine. It brings players in and out, passes voices on, saves the world and can list the game in a [directory](../../network/netcode/services/directory/README.md).

```go
err := server.RunWorld(ctx, server.WorldConfig{
	Listen: ":7777", MaxPlayers: 64, Key: serverKey, Protocol: "valley/1",
	Authorize: func(key netcode.PublicKey) bool { return !banned[key] },
	SaveFile:  "valley.save",
	Game: func() (server.WorldGame, error) {
		return server.WorldGame{
			App: app, World: play, Layout: layout, Radius: 80,
			Start:   start,   // fill the world, unless it was loaded, and track what travels
			Join:    join,    // give the player an entity
			Leave:   leave,   // take it away, or let it stand
			Command: command, // check and apply a player's command, and call SetView
			Hears:   hears,   // who hears whom
		}, nil
	},
})
```

- **Players** need not be known before. `Authorize` decides by the public key of each.
- **Saves.** `SaveFile` keeps the components of all entities. The server reads it at startup, saves once a minute in the background and writes the final state when `ctx` ends. A crash loses changes made after the last save. State outside components is omitted. A damaged save or a protocol mismatch stops startup and leaves the file intact. If a component contains a value that cannot be loaded, such as a NaN or an unknown enum value, the server keeps the last good save and reports the entity and component.
- **Going on.** After a restart `Start` gets `loaded` set. Look the entities up by their `StableID` and track them again.

The lobby works with `rollback` only.

## Let the players talk

[`voice`](../../network/netcode/services/voice/codec.go) carries speech beside the game on the same session.

```go
// The player who speaks. gogpu is audio/mixer/gogpu.
microphone, err := gogpu.OpenMicrophone(voice.Rate, "")

// In each frame, with a buffer for a tenth of a second or more:
n, err := microphone.Read(samples)
encoder.Push(samples[:n], func(piece []byte) { _ = server.SendVoice(piece) })

// The server decides who hears whom, such as a team or everyone near.
for b, ok := from.RecvVoice(); ok; b, ok = from.RecvVoice() {
	if voice.Check(b) == nil {
		voice.SetTalker(b, number) // never believe the player's program
		for _, to := range listeners {
			_ = to.SendVoice(b)
		}
	}
}

// The player who listens, with one voice.Talker for each other player.
_ = talkers[voice.TalkerOf(piece)].Push(piece)
clip := &audio.Clip{Stream: talker} // a sound like any other, also with a place in the world
```

- Recording works on Linux so far. Elsewhere `OpenMicrophone` returns `ErrNoMicrophone`. Open the microphone only when the player has asked to speak, and show that it is on.
- An `Encoder` sends nothing while the player is silent. For a key to talk, set `Gate` to -1, push only while the key is down, and call `Stop` when it comes up.
- Make a new `Encoder` for each session. A `Talker` can stay when a player comes back, or when another gets the same number.
- To mute someone, do not push their pieces. `Talker.Talking` is for a sign on the screen.
- Speech takes about 11 kB a second for each player who is heard.
- Echo and noise are not removed. Players with loudspeakers should use a key.

## Let players join from a browser

A browser cannot send UDP. [`websocket`](../../network/netcode/transport/websocket/doc.go) carries the same sessions over WebSocket, so players in a browser and others meet on one server.

```go
// The server. RunWorld and Run both take a Transport.
cfg.Transport = func(udp netcode.Transport) (netcode.Transport, error) {
	ws = websocket.NewServer(udp, websocket.Config{})
	mux.Handle("/play", ws) // beside the page of the game
	return ws, nil
}
err := server.RunWorld(ctx, cfg)
_ = ws.Close() // after RunWorld has told the players

// The player's program. In a browser "/play" is enough.
connection, err := websocket.Dial("wss://example.com/play")
endpoint, err := netcode.NewEndpoint(connection, config)
peer, err := endpoint.Dial(0, websocket.ServerAddr(), serverKey)
```

- **Certificate.** A page that came over https may open only `wss` addresses, so that server needs a certificate. The session is encrypted without one too.
- **Pages.** Only a page from the same host may connect. Name others in `Origins`.
- **Places.** `MaxConns` limits the connections, 256 by default. One that has no session after ten seconds is closed, and sooner when all places are taken. So open a connection only to dial at once.
- **Delay.** WebSocket runs over TCP. When something is lost, all that follows waits about one round trip. Prefer UDP for players who have it.
- **Limits.** Players in browsers need a server: they cannot join a game that another player hosts, unless that program serves HTTP. `Client` does not connect again by itself.

## Check a live connection between processes

[The loopback test](../../examples/multiplayer/process_test.go) starts a second process and binds both UDP sockets to `127.0.0.1` on ports chosen by the OS. The parent passes a fresh invitation through the guest's standard input. All game traffic then travels over UDP.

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
| `github.com/trogonengine/trogon/network/netcode` | Authenticated connections, encrypted packets, UDP and seeded in-memory links |
| `github.com/trogonengine/trogon/network/netcode/rollback` | Commands, prediction, checkpoints, replay and state hashes |
| `github.com/trogonengine/trogon/network/netcode/online` | Host and guests, catch-up, reconnection and the app tick driver |
| `github.com/trogonengine/trogon/network/netcode/services/lobby` | Open rooms, matchmaking, ready votes and slot assignment |
| `github.com/trogonengine/trogon/network/netcode/replicate` | A world that the server owns, and the part of it that each player sees |
| `github.com/trogonengine/trogon/network/netcode/services/voice` | Speech of the players: coding, silence, late and lost pieces |
| `github.com/trogonengine/trogon/network/netcode/services/directory` | Browse running games by match, region and free slots over HTTP |
| `github.com/trogonengine/trogon/network/netcode/transport/websocket` | Sessions over WebSocket, for players in a browser |
| `github.com/trogonengine/trogon/network/netcode/server` | A dedicated server: no window, GPU, audio or local player |
| `github.com/trogonengine/trogon/network/netcode/transport/traverse` | Address discovery, hole punching and a relay through your own introducer |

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

1. Give every player the same initial world, simulation seed, tick rate and command format. Read `Session.Command(player)` in fixed updates. Validate each command, including an empty one when input is absent. Keep each player's input within `online.MaxCommand(players)` bytes: 525 for 2 players, 129 for 8, 64 for 16 and 31 for 32. Zero means that player count is unsupported. Every player's command for a tick travels in the host's one message of at most `netcode.MaxCommand` (1,056) bytes. On a link that loses packets the host sends ticks over a few hundred bytes twice, so a host with 16 guests and full commands sends about 2 MB/s.
2. Include all mutable simulation state in checkpoints and state hashes. See how the race registers its distance array with `SetCheckpointResource` and `AddStateHashSource`. Guard irreversible effects such as sound playback with `Session.Replaying()`.
3. Call `rollback.New` with the app, its world, player count and local index. Give each player a unique key pair. All peers use the same ordered public keys with the host at index zero. Preserve private keys across reconnects and keep them secret.
4. Create one `netcode.Endpoint` per player with a shared protocol name. Have the host authorize only known guests. For real sockets use `netcode.ListenUDP` in place of the simulated port. Supply the reachable host address to each guest. The [walk](../../examples/README.md#walk-together) demonstrates invitations and real UDP.
5. Pass the session, endpoint and roster to `online.New`. Install `Game.Driver` with `App.SetTickDriver`. Supply monotonic elapsed time and a function that samples local input. The driver polls and flushes the endpoint. Keep driving ticks during a disconnection so the guest can retry.
6. Compare confirmed hashes from `OnHash`. A session hashes every `rollback.Config.HashEvery` ticks, 60 by default, so a difference shows up to that many ticks late. Use `errors.As` with `*online.DivergedError` to identify the first mismatched hash checked. If `errors.Is(err, online.ErrOtherGame)`, the host started a different game. Create a fresh world and session. Close the endpoint and the UDP socket when finished.

To reach players behind NATs, see [Cross NATs](#cross-nats). For transport limits and the security model see [the package documentation](../../network/netcode/doc.go).

## Bound host memory and support late joins

Set `online.Config.HistoryTicks` on the host to retain between 128 and 1,048,576 ticks of confirmed input. Zero selects 8,192 ticks, about 136 seconds at 60 Hz. Once the ring fills, each new tick replaces the oldest. Each slot stores up to 1,055 bytes of command data, plus slice and allocation overhead: at most 8.6 MB for the default history. Budget separately for rollback checkpoints, transport buffers and the copy of the requested command range held by each pending join.

A guest within the window receives only the missing commands. To allow longer gaps, provide `SaveSnapshot` on the host and `LoadSnapshot` on each guest. See the [race example](../../examples/multiplayer/main.go) for a 16-byte game state. With `Migrate`, provide both on every player: guests also keep the last snapshot, so a new host can send it at once. Without both callbacks an expired join returns `online.ErrHistoryExpired` on the guest. Restarting the guest alone cannot recover discarded history.

- Encode all mutable simulation state, including pending commands and events that affect subsequent ticks. The writer may run on predicted ticks and during rollback. Keep it free of side effects. Encoded state must fit in `online.MaxSnapshotBytes` (4 MiB).
- The host captures on rollback checkpoint boundaries at the largest multiple of `Every` within the history window. Only confirmed captures go to guests. The transfer includes the boundary tick, its state hash, the last commands for prediction and subsequent confirmed commands.
- The guest clears pending work and sets the clock to the snapshot tick before calling the loader. Validate all input, update registered resources in place and leave no references to the borrowed buffer. A rejected load or mismatched state hash restores the guest’s prior local checkpoint. The guest’s `OnHash` resumes at the snapshot boundary, skipping the intervening ticks.
- Loading entities with `world.LoadWorld` brings every `world.global_transform` up to date, while on the host it can still be one tick behind. Run systems that read it after `world.propagate`, or put the values they use in the snapshot.
- `world.AppendWorld` writes -0 as +0, and the state hash treats the two as equal. A guest that joins this way can hold +0 where the host holds -0. Don't let the simulation tell them apart, for example with `atan2` of a stored velocity: add 0 to the value first.
- Choose a window large enough for the snapshot and backlog to arrive on the slowest supported link. A peer that falls behind the ring during transfer must reconnect.

Run `go test -count=1 -v -run 'History|Snapshot|PendingWelcome' ./network/netcode/online` to check memory retention, late join, reconnection and failed restores.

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

## Find a game

Use the [in-memory lobby directory](../../network/netcode/services/lobby/README.md) in a host process to group players by region, player limits and `online.Match`. `List` returns open rooms and `Join` checks the selected room again under the same lock used for admission. For automatic matchmaking, call `FindOrCreate` with the authenticated player's public key. It selects the fullest eligible room, breaking ties by creation order.

After everyone calls `SetReady`, the first member can call `Start` to take the roster. A dedicated server takes slot zero. Give `roster.Keys[1:]` to `server.Config.Players` and set `online.Config.Match` to `roster.Match`. For a player host, pass a zero server key to `Start`. In either case, players use the complete `roster.Keys` in `online.Config`.

## Run a dedicated server

This section is about games that use `rollback`. For a world that the server owns, see [`server.RunWorld`](#let-the-engine-run-the-server).

`server.Run` hosts a game without a window, GPU, audio or a player at the machine. The server holds slot 0 and never gives a command: the game reads an empty one for it, and the players are slots 1 and up. It decides the ticks, keeps the history and welcomes late or returning players like a player host. After a stall it makes up for at most 0.1 seconds.

```go
err := server.Run(ctx, server.Config{
	Listen: ":7777", TickRate: 60, MaxPlayers: 8,
	Key: serverKey, Protocol: "tally/1", Players: playerKeys,
	Game: func(slots int) (*core.App, *rollback.Session, error) { /* the game, as player 0 of slots */ },
	Online: func(c *online.Config) { c.Match = match },
})
```

Run returns when `ctx` ends. It closes every session first, so the players learn at once that the server left instead of waiting for a timeout. A guest whose state goes another way is dropped and logged; the server keeps running. The [dedicated example](../../examples/dedicated/main.go) is a complete binary with flags for the address, tick rate, player limit, key file and roster. It lets players in at any time, because it always gives `SaveSnapshot` to the session. Their programs need the matching `LoadSnapshot`. It prints `ready ADDRESS KEY` and stops on SIGINT or SIGTERM:

```sh
CGO_ENABLED=0 go build ./examples/dedicated
./dedicated -players players.txt -key server.key -listen :7777
CGO_ENABLED=0 go test -count=1 -v ./examples/dedicated
```

The binary is static and links no graphics or audio library. By default a restart creates a new game and returning players get `online.ErrOtherGame`. See [server snapshots](../../network/netcode/server/README.md) to resume a saved match with the same roster.

### Browse running games

The dedicated example can publish a [read-only directory](../../network/netcode/services/directory/README.md). Try a local game with these commands in separate terminals.

```sh
./dedicated -players players.txt -key server.key -listen 127.0.0.1:7777 -directory 127.0.0.1:8080 -name Tally -region local
curl 'http://127.0.0.1:8080/servers?build=1&rules=1&content=1&region=local&open=1'
```

The first line still gives the UDP address and server key. With `-directory`, a second line gives the HTTP address. For a wildcard UDP bind, set `-advertise` to the address clients can reach. Port zero uses the actual UDP port. Put the HTTP endpoint behind HTTPS for remote clients.

Clients can use `directory.Client.List` with their exact `online.Match`. Check the chosen server's public key against the lobby roster before passing the listed UDP address to `online.Config.Host`. A free slot still requires an authorized player key. The listing contains no player identities.

## Go on when the host leaves

Give every player the same `online.Config.Migrate` to let the guests choose a new host when the host quits, crashes or loses its connection. Every endpoint then has to authorize the other players, and `Address` has to tell where each player can be reached.

```go
cfg.Migrate = &online.Migration{
	Address: func(p int) (netip.AddrPort, bool) { return addresses[p], addresses[p].IsValid() },
}
```

A guest without host dials the players in order, from the old host on, for `Wait` (1 s) each. The first player that has played and is reached becomes the candidate. It holds the guests that reach it until a quorum, by default more than half of the roster, is together. A guest that confirmed ticks the candidate lacks hands them over first, so no confirmed tick is decided again. A candidate that was away for longer than the others keep ticks gets a snapshot first; without snapshots its `Tick` fails with `online.ErrHistoryExpired` and the others go on. A guest whose last confirmed state hash differs from the candidate's, or that followed the old host after another had replaced it, is refused with `online.ErrForked`. Then the candidate is promoted with `Session.Promote`. It decides from the next tick on and welcomes the others as after a reconnection. The match keeps its identity. Later players and returning players find the new host the same way.

Of two candidates, the lower player index wins. A network split continues only on the side with a quorum. A host that loses its quorum stops after one `Wait` per player with `online.ErrNoQuorum`. It and the guests that stayed with it decided ticks the others never saw. When they return, the new host refuses them with `online.ErrForked`; with a new world they can join again.

Player 0 leads a new match when it starts, so a former host that comes back needs `rollback.Config.Guest`. With it player 0 asks the others in turn and joins the match one of them leads. It waits as long as nobody plays: start without `Guest` for a new match.

```go
s, err := rollback.New(rollback.Config{App: app, World: w, Players: len(keys), Local: local, Guest: returning})
```

With the endpoint's `Timeout` at 2 s, a crashed host is replaced after about 3.8 s (median; 90th percentile 4.5 s at 100 ms and 5% loss, 6 s at 15% loss). A host that closes its endpoint saves the timeout: the dedicated server's shutdown hands over in about a second. Meanwhile guests predict up to `MaxAhead` and then wait.

```sh
CGO_ENABLED=0 go test -count=1 -v -run 'Host|Quorum|Partition|HandOver|MigrationSeeds' ./network/netcode/online
CGO_ENABLED=0 go test -count=1 -v ./network/netcode/server
```

## Cross NATs

Package `traverse` lets players behind home routers reach each other through an introducer you run. The introducer uses its own protocol. For standard STUN and TURN, see [relay](../../network/netcode/transport/relay/README.md). The introducer can share the dedicated server's socket (`server.Config.Transport`, or `-introducer-secret` in the example), or run on its own.

1. The operator keeps a secret of 16 bytes or more and issues a `traverse.Token` for a room, for instance with each invitation (`traverse.IssueToken`, or `dedicated -introducer-secret secret.key -issue-token lobby`). A room name has at most 16 bytes.
2. Each player wraps its socket: `traverse.NewClient(udp, traverse.ClientConfig{Server: introducer, Token: token, Key: myKey})` and gives the client to `netcode.NewEndpoint` as its transport.
3. Once registered, `Client.Public` is the address the player's NAT shows. `Client.Peer(key)` is where to dial another member of the room, also for `online.Config.Host` and `Migration.Address`.
4. The first datagram to a member asks the introducer to introduce both. Both send probes to each other's public address. When a probe or datagram arrives directly, the route is `Direct`. After `PunchTimeout` (2 s) without one, datagrams go through the introducer's relay. The relay is only available when the server enables it with `ServerConfig.Relay`. `Client.Route` tells which path is in use. After 10 seconds without a datagram from a member, the next one sent to it opens the way again. If the relay carried the datagrams before, it does so until the way is direct.

The server checks that a registration comes from its address with a cookie. Its answers to unverified addresses are never larger than their requests. Control datagrams are rate-limited by address and relayed bytes by member. Rooms and members are bounded, and silent members expire. It relays only between members of one room. Game datagrams stay encrypted end to end by the netcode. The control datagrams are not encrypted: an observer can see and reuse a token until it expires.

The tests use `traverse.NAT`, an in-memory NAT. It drops unsolicited datagrams and maps each host to one port (cone) or each destination to another (symmetric). Two cone NATs punch through. A symmetric NAT falls back to the relay. In the end-to-end test, a host and two guests play behind NATs, one of them over the relay, with matching state hashes.

```sh
CGO_ENABLED=0 go test -count=1 -v ./network/netcode/transport/traverse
```

### Multiple hosts and network checks

Use [lobby.Cluster](../../network/netcode/services/lobby/README.md#distribute-queues) for
matchmaking and a room browser across independent hosts. For shared seats
and recovery after a game server restart, use [a SQL pool](../../network/netcode/services/lobby/README.md#keep-rooms-available-across-server-restarts).
If a server commits `Start` and loses the reply, another server can call
`RecoverStart` with the original arguments within ten minutes. Save the
roster once per pool and room ID before calling `ConfirmStart`.
The server browser still lists
running games separately. The [relay checks](../../network/netcode/transport/relay/README.md)
exercise UDP, STUN and TURN on IPv4 and IPv6 with a local server. The optional live test accepts deployment endpoints.

### Not done yet

- Tests between machines on real networks and home routers. The default test suite uses loopback and the in-memory NAT.
- Dual-stack NAT and firewall scenarios across separate networks.
- Hairpinning behind one NAT, local addresses for players on one LAN, and port prediction for symmetric NATs.
- Encryption and authentication of the control channel beyond tokens and keeping the relay away from game traffic it could slow down.
- Aggregating registrations from independent host processes. Remote browsers can read a directory, and trusted code in its process owns all registrations.
- Faster detection of a crashed host than the endpoint's timeout, and keeping the commands players gave during a migration.
