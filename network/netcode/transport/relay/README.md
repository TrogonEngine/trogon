# Standard STUN and TURN

`relay.Open` requests a STUN binding and passes that same UDP socket to
the game or a TURN client. Share `endpoint.Mapped` for direct play and
`endpoint.Addr()` for a TURN allocation. Give `endpoint.UDP` to netcode and
close the endpoint when the session ends. Sending never waits for the TURN
server: while it is asked to admit a new peer, only the first datagram to that
peer is kept, and the netcode repeats the rest. The game handles signaling and
peer authentication.

```go
cfg := relay.Config{STUN: stunAddress}
if useTURN {
    cfg.NewClient = func(conn net.PacketConn) (relay.Client, error) {
        family := turn.RequestedAddressFamilyIPv4
        if conn.LocalAddr().(*net.UDPAddr).IP.To4() == nil {
            family = turn.RequestedAddressFamilyIPv6
        }
        return turn.NewClient(&turn.ClientConfig{
            RequestedAddressFamily: family,
            Conn: conn, TURNServerAddr: turnAddress,
            Username: username, Password: password, Realm: realm,
        })
    }
}
endpoint, err := relay.Open(cfg)
if err != nil {
    return err
}
defer endpoint.Close()
```

The example uses `github.com/pion/turn/v5`. The test suite uses Pion as
the local server and TURN client. Direct STUN supports IPv4 and IPv6.
The tests explicitly request IPv4 or IPv6 allocations with
`ClientConfig.RequestedAddressFamily` and exchange datagrams in both
directions with a direct client and a second allocation. Supply credentials through your game's
service and keep them out of logs.

From the SDK root, run `go test -race -count=1 ./network/netcode/transport/relay` to exercise
real loopback sockets. For an external check, set `TROGON_STUN` to the
authorized server's host and port. Set `TROGON_TURN`, `TROGON_TURN_USER`,
`TROGON_TURN_PASSWORD` and `TROGON_TURN_REALM` to exercise two relay
allocations and bidirectional datagrams. If STUN is omitted the test
uses the TURN server for discovery. The server sees the client's source IP.

```sh
go test -v -count=1 -timeout=90s -run '^TestLiveService$' ./network/netcode/transport/relay
```

The live test skips when neither endpoint is configured. Two allocations
on one runner test server interoperability. A full home-router test still
needs clients on separate networks.

## Test two machines

On each host set `TROGON_UDP_BIND` to its local IP and fixed UDP port.
Set `TROGON_UDP_PEER` to the other test host's reachable IP and port.
Use `IP:port` for IPv4 and `[IP]:port` for IPv6. For private IPv4 behind
NAT, use an existing port mapping or a routable private network. Start the
following command on both hosts within 40 seconds of each other.

```sh
go test -v -count=1 -timeout=60s -run '^TestLivePeer$' ./network/netcode/transport/relay
```

Each side sends a full-size game datagram and checks the returning bytes
and peer address. Require a pass on both machines. This test exercises
direct UDP independently of the STUN and TURN service check.
