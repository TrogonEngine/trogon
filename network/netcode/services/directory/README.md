# Browse dedicated game servers

Use `directory` when players want to see running games before connecting.
The [lobby](../lobby/README.md) groups players waiting to launch. This
directory publishes a server's UDP endpoint, public key, compatibility
IDs and occupancy after launch. It keeps no player identities or private
keys.

## Advertise a game

Create one directory in a trusted host process. Register each running
game after its UDP socket opens. Give remote clients the HTTP base URL.
Only code running in the directory process can register a game, change
its player count or remove it.

```go
games, err := directory.New(128)
if err != nil {
    return err
}
reg, err := games.Register(directory.Server{
    Name: "Harbor", Region: "eu",
    Addr: advertisedUDP, Key: serverKey.Public(), Match: match,
    Players: 0, Capacity: 8,
})
if err != nil {
    return err
}
defer reg.Close()
```

- `advertisedUDP` is the `netip.AddrPort` that players should dial. Supply
  a concrete address when the game binds a wildcard interface. Each
  address and port can appear once. Use loopback for local testing.
- Names have 1–96 UTF-8 bytes and regions have up to 64. Labels reject
  control characters and surrounding whitespace.
- Occupancy counts human players. Capacity ranges from 1 to 255 and
  excludes the dedicated server. The directory holds up to 4,096 games.
- Drive `games.Advance(elapsed)` once per host timer interval, even
  while a game is idle. Call `reg.Update(connectedPlayers)` on changes
  and periodically, for example every 10 seconds. The listing expires
  after 30 seconds of elapsed time without a valid update.
- If `Update` returns `directory.ErrExpired`, register the running game
  again. An expired handle cannot remove its replacement. Close the
  registration when the game stops.

## Serve and browse

Use `games` as an `http.Handler`, or mount it on a mux with
`mux.Handle("/servers", games)`. Use an HTTPS endpoint when advertising
across hosts. Give clients the URL of the directory operated by your
game.

```go
client := directory.Client{URL: "https://games.example.org"}
servers, err := client.List(ctx, directory.Filter{
    Match: match, Region: "eu", OpenOnly: true,
})
if err != nil {
    return err
}
```

The client appends `/servers` to the URL. Its default timeout is five
seconds. Set `Client.HTTP` to supply a custom `*http.Client`. Local menus
can use `games.List(filter)` directly. Both return a snapshot ordered by
region, name and numeric address. All three match IDs must agree exactly
with the requested `online.Match`, including zero values. Omit the region
to show all regions. `OpenOnly` hides games at capacity.

A browser entry does not reserve a slot. Use the advertised address and
key with the normal [multiplayer connection](../../../../docs/guides/multiplayer.md).
The game still checks the joining player's identity and roster.

The HTTP interface accepts one read-only request shape. For example,
`GET /servers?build=12&rules=5&content=3&region=eu&open=1` returns a JSON
array. Build, rules and content are decimal strings to preserve 64-bit
values in browser clients. Keys use hexadecimal. Region and `open`
are optional. No HTTP request registers or probes a game.

Run `go test -race ./network/netcode/services/directory` from the SDK root.
