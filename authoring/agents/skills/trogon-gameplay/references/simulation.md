# Moving through a Trogon world

Use SDK-relative paths. Run examples from the module root.

## Bodies and controllers

- Choose `simulation/physics/flat` for 2D spaces, contacts and characters. For authored platform levels inspect `authoring/editor/design/map2d` and `authoring/editor/docs/2d.md`. Test collision sides, one-way surfaces, jump/landing, triggers and a blocked exit.
- Use `simulation/physics/rigid` for 3D bodies, `simulation/physics/GUIDE.md` for controller and terrain integration and `simulation/physics/example_ground_test.go` for a reproducible slope. World units are metres, seconds and kilograms. Use layers and masks appropriate to the query, including whether triggers count.
- Read root body state and apply forces before stepping. Consume contact events afterward. For a vehicle keep wheel state across ticks. For cloth keep pins and prior positions across bounded substeps. Use `simulation/physics/marine` for hull forces. Sample all bodies before stepping a shared ripple grid. See `simulation/physics/README.md` and `simulation/physics/example_dock_test.go`.
- Test a path with the same geometry used by the simulation. A drawn floor alone supplies no collision. Keep visual interpolation out of the authoritative pose.

## Navigation and decisions

For a planar map start with `navigation.Grid`. `WithDoor` and the other `With` methods return a new grid. Recheck the current segment after a door closes. Inspect `Path.Partial` and `Failure` before treating an endpoint as reached. Follow `Hops` for links requiring actions. Use `NewLevelPlan` for overlapping surfaces, `BakeMesh` and `MeshQuery.Find` for walkable geometry, `Crowd.Step` for local avoidance. Re-bake affected tiles after moving colliders. Match agent clearance, height and radius to physics. See `simulation/navigation/GUIDE.md`.

Use `foundation/core/gameplay` signals for reactive objects and `simulation/ai/behave` for interruptible decisions. Compile one tree with registered conditions and actions, create per-actor state with a seed and stable ID, then update senses, decisions and motion each fixed tick. Save relevant blackboard, memory and movement state. `examples/guard/simulation.go` combines `simulation/ai/sense`, `simulation/ai/act` and a JSON tree. Run `go run ./examples/guard -board` and `go test ./examples/guard` to inspect transitions and replay across saves.

## Terrain and generation

Use `procedural.Compile` and `Graph.Walk` for fields, `CompileLayout` and `Plan.Run` for placements. `go run ./cmd/worlds -seed 42 -roads` previews a seeded layout. Start from `worlds.DefaultConfig()`. A region excludes its maximum edges. Cell heights and stamps use centimetres while meshes and runtime height queries use metres. `Patches.Stamp` takes the complete set of edits. Rebuild returned neighbours as well as edited patches.

For streaming see `environment/worlds/GUIDE.md`. Register `environment/worlds/terrain.NewPlugin` with one `worlds.terrain` entity and a `worlds.terrain_focus` on each player. Physics follows focus entities while drawing follows the camera. Verify deterministic routes with different worker counts, checkpoint restores and patch boundaries. `go test -count=1 -run '^TestTour$/^seed_42$' ./cmd/internal/tour` exercises the SDK example. For persistent NPC schedules and unloaded areas inspect `environment/worlds/life/README.md`.
