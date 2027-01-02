# Simulate a connection

Start with a seeded transport so failures can be reproduced. The [network test](network_test.go) configures a link, sends datagrams and compares delivery statistics.

1. Call `netcode.NewNetwork(seed, netcode.Link{})` for a perfect link. Check the returned error.
2. Create two ports with distinct `netip.AddrPort` values. Drive both with the same simulation clock.
3. Set a link delay, then introduce loss and reordering with `Network.SetLink`. Record the seed and link settings with a failing tick.
4. Compare both peers after commands arrive. The [multiplayer guide](../../docs/guides/multiplayer.md) covers sessions, replication and rollback.

Run the simulated and local UDP checks from the SDK root.

```sh
go test ./network/netcode -run '^Test(NetworkStatistics|RealUDP)$'
```
