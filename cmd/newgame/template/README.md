# My game

Walk to every beacon with W, A, S and D.

```sh
go run .            # play
go test ./...       # replay a route without a window
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o mygame .   # one file to give away
```

- `game/` holds the rules. It never sees the window, so a test plays the same game.
- `scenes/level.scene` is the level. Edit it in Studio, from a checkout of the [editor](https://github.com/TrogonEngine/editor): `go run ./cmd/editor -project /path/to/this/project -scene scenes/level.scene`.
- `view.go` and `main.go` draw it.

`go.mod` records the SDK version and the module paths of its dependencies.
When present, `go.work` points to your local SDK checkout. Git ignores this
file. Run `go env GOWORK` to see which workspace is active.

On a fresh checkout without the workspace, run `GOWORK=off go mod tidy` to
resolve the published SDK and its checksums, then `GOWORK=off go test ./...`.
A local SDK may contain features the published version lacks. Review changes
to `go.mod` and `go.sum` before committing them.

## Mods

The game can ship as one executable. It reads an optional `mods/` folder
beside it. Until the SDK, assets and mods releases include these APIs, build with
the local integrated workspace. On Linux, try the asset and sprint examples with these commands.

```sh
go build -o mygame .
go run ./cmd/cubeplayer
./mygame mods install examples/quickstep
./mygame mods verify
./mygame -mod-menu
```

On Windows build `mygame.exe` and use `.\mygame.exe` in PowerShell.
For `go run .`, pass `-mods-dir ./mods` since Go runs a temporary binary.
A writable custom directory also works when the executable folder is read-only.

**F1** opens and closes the manager. Click a row and its action or use
Up/Down, Enter to enable or disable, Page Up/Page Down to change priority,
R to refresh, and Esc to close. The numbers show the resolved order for
the next launch. Changes save to `mods/loadout.json`. Restart to apply them.
Exit before replacing installed files.

The same controls are available from a terminal.

```sh
./mygame mods list
./mygame mods disable quickstep
./mygame mods enable quickstep
./mygame mods order cubeplayer quickstep
./mygame mods reset
./mygame -no-mods
```

`reset` clears saved choices. `-no-mods` bypasses discovery and the menu
for this launch. If the saved JSON is damaged, move it out of the mods
directory and restart. To uninstall, move the mod folder or pack out too.

### Make a mod

- [Cube Player](cmd/cubeplayer/main.go) replaces the sphere mesh under the
  player’s original GUID. Its file is `mods/cubeplayer.pak`. Direct reads
  such as the embedded level bypass the asset registry.
- [Quickstep](examples/quickstep/game.tmod) adds a Left Shift sprint and
  increases reach at each beacon. Copy the example folder, give it a new
  ID in `mod.json`, then edit `game.tmod`. A folder can also contain
  `assets.pak`. Use `mods install PATH` to copy and check a local mod.
  It refuses to overwrite an installed mod.

The game exposes `start`, `tick`, `beacon`, `talk`, `visit`, `quest`, `arrive` and `choice` in [game/mods.go](game/mods.go).
Scripts may set `speed` (0.5–15 metres per second) and `reach` (0.25–5 metres).
Both persist for the session. Scripts may read `shift` (0 or 1), `lit`
(the number of lit beacons) and `tick` (simulation tick). A handler can use
numeric assignments, arithmetic and `if`/`else`. Use `:=` for block locals and pure numeric functions for shared calculations. The game exposes `give`, `hold` and `walk_speed` actions and `subject` for matching a record ID.

### Add a quest and patch it

From a freshly built game, try these commands. The earlier examples are optional.

```sh
./mygame mods install examples/courier
./mygame mods profile save ferry
./mygame mods install examples/longroad
./mygame mods verify
./mygame mods records courier:bell
./mygame mods conflicts
./mygame
```

Walk east with **D** through the green ferry dock to the violet bell. Walk
back with **A**. The terminal logs Iara's dialogue and the quest completion.
Iara gives you a ferry token. A script adds three coins on the first delivery
and increases your reach by half a metre. The developer can present this state
through the game's own interface.

[Courier](examples/courier/records.json) defines the places, NPC, items and
route. It also places the dock, water, bridge and islands. [Long Road](examples/longroad/records.json)
moves the bell and its landing together, stretches the bridge and raises
the value of the token. Run `./mygame mods profile use ferry`
to restore the original route, then restart. Use `./mygame mods schema` to
see available records, actions and events. The relevant files are in
`mods/` beside the executable after installation. Stop the game before editing.

[The simulation test](game/mods_test.go) shows the authoring workflow,
including an out-of-order installation and a mid-quest save. Use
`Game.Journal.Save()` and `Restore(data)` in the game's own save system.
The journal includes inventory, objectives, private script variables and
a content fingerprint. The game saves player position, world state and
event outputs separately. The starter does not automatically save a game.

### Add a moving crew

With Courier installed, run the following commands. Long Road is optional.

```sh
./mygame mods install examples/crew
./mygame mods install examples/watch
./mygame mods verify
./mygame mods refs watch:post
./mygame mods records crew:ada
./mygame
```

[Ada and Rui](examples/crew/records.json) share the bridge. Ada walks in
orange. Rui waits in ivory at the bell until you reach it. The [script](examples/crew/game.tmod)
starts his shift and counts Ada's crossings. [Bridge Watch](examples/watch/records.json)
adds an inspection stop to Ada's return trip without replacing the first
leg. Disable Watch and restart to compare the routes.

In the starter an NPC's optional `model` selects a mesh and tint. Leave it
out for a sphere. Use `marker:false` to hide a location's cube.
Patrol locations must be on the starter navigation plane at Y = 0. Replace
the open grid in [patrol.go](game/patrol.go) with your own obstacle map.
The simulation creates an entity for each moving NPC and checks distance
before triggering a conversation.

To offer the lantern trade from your own UI, read
`g.Journal.Dialogue("courier:iara")`. Show the available choices. On the
simulation thread pass the selected ID to `g.Choose("courier:iara", choiceID)`.
After the quest, the trade spends a coin, grants a lantern and changes Ada's
walking speed. [TestCrew](game/patrol_test.go) runs the exchange headlessly.

Use `g.SaveMods()` and `g.RestoreMods(data)` between ticks to save patrols,
conversations, inventory, script variables, quests, speed and reach together.
Save the base world and clock separately. Restore the player and beacon
state before restoring the mod chunk. The demo keeps progress in memory.
