# Dedicated server loopback soak

Run from the SDK module. The default test uses one server and three client processes for 240 ticks at 60 Hz.

```sh
CGO_ENABLED=0 go test -count=1 -run '^TestDedicatedUDPProcesses$' -v ./network/netcode/server
```

For a longer run, choose 2–8 players and a simulation duration from 4 seconds to 24 hours. Allow the Go test timeout to cover the full run and startup. For example, ten minutes exercises repeated wraps of the server's default 8,192-tick history.

```sh
TROGON_SOAK_PLAYERS=8 TROGON_SOAK_DURATION=10m CGO_ENABLED=0 \
  go test -count=1 -timeout=11m -run '^TestDedicatedUDPProcesses$' -v ./network/netcode/server
```

Each client sends changing commands through an independent UDP socket bound to `127.0.0.1` on an ephemeral port. Outgoing client packets experience 3% seeded loss and 4 ms of simulated delay per slot number. OS scheduling and actual packet arrival times can vary by run. Pipes carry public launch information and the final client summary. Every client and the server run the same rollback simulation.

The test requires a continuous sequence of confirmed state hashes every eight ticks. The host and clients compare a streaming digest over the entire sequence. Each player needs at least one confirmed input per two ticks on average and one in the final second. Logs report rollbacks, replayed ticks, client receive queue drops and sampled Go heap usage. Heap samples occur every 120 ticks and at the end. They include garbage pending collection.

The test skips in short mode and where local UDP is forbidden. It exercises real process and socket boundaries on one machine. It leaves physical inter-machine links, full game workloads and device-specific memory behavior for separate checks.
