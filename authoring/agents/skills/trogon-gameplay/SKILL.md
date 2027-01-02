---
name: trogon-gameplay
description: Implement Trogon Go game rules, entity systems, player controls, physics, NPC AI, pathfinding, procedural worlds, saves, scripting, mods and plugins. Use for runtime behavior and deterministic simulation in a game built with Trogon.
---

# Trogon gameplay

Find the game's active `go.work` and the SDK selected by `go list -m -f '{{.Dir}}' github.com/trogonengine/trogon`. Paths below are relative to that SDK. In the shared workspace use `forks/trogon-go/trogon/go` as `go`. Start from the existing plugin and test harness. For the generated starter these are `cmd/newgame/template/game/game.go` and `game_test.go` in the same directory.

## Wire a rule to the right clock

1. For a new headless simulation, `trogon.NewSimulation(gamePlugin)` supplies the world store and physics. Call `Start` and check `Shutdown`. A custom host composes `core.NewApp` with the needed plugins. Register a dependency once.
2. Embed `core.BasePlugin`, provide a unique `ID` and declare capabilities. Register systems in `Build`. Create worlds and resolve startup data in `Init`. Use `app.AddSystem` for app-wide work. For each play world register `world.System` through `app.MustResource[world.Systems]().AddSystem(core.FixedUpdate, ...)`. Set `Decl` to a `core.System` and set the callback on `world.System.Run`.
3. Declare component and resource access via `Reads`, `Writes`, `ReadsRes` and `WritesRes`. Order conflicting work with `Before` or `After`. The starter moves after `world.propagate` and before `physics.SystemStep`. Read collision outcomes after the step. Only derived work outside FixedUpdate runs on edit worlds.
4. Use the app tick rate, normally 60 Hz. Parse actions with `core.ParseActionMap` and step the map once per fixed tick after UI capture. Update bindings, prompts, controller alternatives, test input and any `agent.Playable` controls together. See `foundation/core/GUIDE.md` for remapping, touch and gamepad focus loss.
5. Drive presentation from simulation results. Keep irreversible effects out of speculative replay and external I/O out of the tick. Use `core.NewRand` with reproducible seeds and stable iteration for choices.

## Manipulate world state

Use `world.StoreOf(w)` and the registered component types. Follow `world.ParseScene` and `world.Instantiate` in the starter for embedded levels. Use stable UUIDs for persisted references and `Store.At` for UUID order. A `world.Entity` handle belongs to one store and run. Reacquire component pointers after structural changes.

Queue spawn, destroy and component additions/removals inside `Store.Each` through `world.Commands(ctx, w)`. Declare `*world.CommandBuffer` in `WritesRes` and order the system before `world.flush`. Consult `foundation/core/contracts/world/systems.go` and `store.go` for access rules.

- For movement, navigation, procedural terrain and AI use [references/simulation.md](references/simulation.md).
- For persistence, scripts, mod content and external plugins use [references/extensions.md](references/extensions.md).

## Prove the change

Exercise a short route using `app.Input().Push` and `(core.ManualDriver{}).Step(app)`. Check a meaningful outcome and a counterexample, for example that the door stays shut without a key. Compare `w.StateHash()` tick by tick across two fresh runs. Include mutable rules outside the store via `AddStateHashSource` and checkpoint data when supported. Check pause/resume or restore mid-route if state persists. In the generated game, run `go test -count=1 ./game` followed by `go test ./...`. For portable replays follow the explicit rounding and `foundation/core/exact` guidance in `foundation/core/GUIDE.md`.
