# Persisting and extending game rules

## Save slots and checkpoints

A rollback checkpoint, a replay hash, a Studio Play mark and a player's disk save have different owners. Enumerate values needed to continue, including timers, pending events, RNG state, inventory, loaded content and stable entity IDs. Compare the next ticks after restore against uninterrupted play.

Use `foundation/core/saves` and `cmd/newgame/template/game/slot.go` for disk saves. Choose a stable `saves.Config.App` and isolate tests with `Dir: t.TempDir()`. Encode an owned snapshot between ticks, schedule disk work with `Plugin.Do` and handle completion on a later frame. Validate the load before changing the live world. Test missing, damaged and backup slots and the single-writer lock. Follow the game's save payload schema separately from the engine's scene schema. See `foundation/core/saves/README.md` and `foundation/core/online/README.md` for cloud conflicts and achievements.

## Extension point

| Desired behavior | Integration |
| --- | --- |
| Switch, lamp or moving lift | `foundation/core/gameplay` or `foundation/core/gameplay/code`. Signals reach the listener next tick. Trace with `authoring/editor/cmd/logic`. |
| Timed sequence or linked script | `foundation/core/script` and the host's driver. Try `go run ./examples/tmod`. Check interruption and restore. |
| Compiled Go gameplay | Embed `core.BasePlugin`. See `examples/platforms` for events and fixed-tick consumers. |
| Other-language service or separate process | `plugin.Process`. Follow `content/plugin/README.md` for the protocol and `examples/plugin/host` for batching. Send owned data and handle startup, timeout and shutdown. |
| Data and gameplay mods | `content/mods/GUIDE.md` and the starter's `examples/quickstep`, `examples/riverkin` and `examples/salvage`. |

Use `content/mods/runtime.NewPlugin` for gameplay mods and share its manager with assets. Register supported record kinds and game actions explicitly. Use `content/mods/records` for stable IDs and field patches. Inspect `content/mods/gameplay/quests`, `content/mods/gameplay/actors`, `content/mods/gameplay/encounters` and `content/mods/gameplay/skills` before duplicating RPG systems. Supply `assets.OpenModPack` to the CLI or menu when loading packs. Registry requests see overrides while direct file reads bypass them.

For a generated game build an executable into a temporary folder and stage mods beside it, or set its `-mods-dir` for `go run`. Use `mods list` and `mods verify`, inspect load order, restart after changes and replay with mods enabled and disabled. Keep test saves and loadouts separate from the player's installation.
