---
name: trogon-multiplayer
description: Design or debug Trogon multiplayer with rollback, authoritative replication, input prediction, reconnects, lobbies, dedicated servers, voice chat or Steam integration. Use for Trogon netcode and online game behavior.
---

# Trogon multiplayer

Resolve the project's selected Trogon module and read `docs/guides/multiplayer.md` there. Run SDK commands from that module, using the absolute `forks/trogon-go/trogon/go` wrapper as `go` in the shared workspace. Preserve the game's existing authority model where it fits.

## Choose what travels

- **Shared deterministic matches** use `network/netcode/rollback` plus `network/netcode/online`. Each peer simulates the same world using commands from all players. Start with `examples/multiplayer/main.go`.
- **Server-owned worlds** use `network/netcode/replicate`. Players receive filtered entity changes, with optional local prediction. See `network/netcode/replicate/example_test.go` and `network/netcode/server.RunWorld`.
- `foundation/core/online` serves cloud saves and achievements. `network/steam/README.md` covers Steam integration. Check supported build tags and use local tests before attempting any platform-dependent sessions.

## Rollback

1. Match seed, tick rate, initial state, roster order, command encoding and `online.Match` build, rules and content IDs. Size commands using `online.MaxCommand(players)`. Validate even empty inputs in fixed updates. Keep invitation values private.
2. Register mutable simulation data for both checkpoints and state hashing. Initialize `rollback.New` and `online.New`. Install `Game.Driver` through `App.SetTickDriver`. It polls and flushes the endpoint. Continue driving during outages.
3. Schedule irreversible sounds and score updates via `Session.OnConfirmed`, capturing tick and IDs by value. Queue on original and replayed ticks. Keep speculative presentation separate.
4. Test reconnects inside and beyond `HistoryTicks`. For late restores implement both snapshot callbacks. Include pending state and update registered resources in place. Compare confirmed hashes at common ticks. Investigate the interval since the preceding good comparison on divergence.

## Replication

Use identical `replicate.NewLayout` definitions at both ends. Mark private components `OwnerOnly`. Track replicated entities and set ownership deliberately. On the server, `Poll`, `Receive`, validate each player's `NextCommand`, update their view, simulate, send at the selected cadence and `Flush`. On clients send held input states with contiguous sequence numbers. Increment only after acceptance. Test visibility changes, ownership, removals and prediction corrections.

For matchmaking use `network/netcode/services/lobby` and `network/netcode/services/directory`. The host is slot zero. For persistent matches read `network/netcode/server/README.md` and `examples/dedicated`. Keep one writer per save and preserve roster order on resume. `network/netcode/transport/websocket` supports browser clients and `network/netcode/services/voice` handles voice streams. Check the applicable guide section when using either.

## Verify locally

```sh
go run ./examples/multiplayer
go test -count=1 -short ./examples/multiplayer ./network/netcode/rollback ./network/netcode/online ./network/netcode/replicate
```

The example simulates loss and a long outage in memory. Verify both peers confirm tick 480 with matching hashes. Run a corresponding fault case against the actual game. For real UDP testing, start `go run ./cmd/together -host 127.0.0.1:7777 -headless -ticks 3600` and use the printed invitation with `-join` and the same tick budget on a second local process. Compare output hashes and close both endpoints. Keep public listing, remote deployment and Steam publication separate from local testing.
