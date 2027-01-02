# My game

Walk to every beacon with **W A S D** or the left stick of a controller.

```sh
go run .            # play
go test ./...       # replay a route without a window
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o mygame .   # one file to give away
```

- `game/` holds the rules. It never sees the window, so a test plays the same game.
- `game/controls.go` binds the keys and the buttons. **E**, **F**, **Q** and **Shift** are the bottom, left and top face buttons and the right trigger.
- `look.go` has the materials, the sun, the sky and the ground.
- `scenes/level.scene` is the level. Edit it in Studio, from a checkout of [Trogon](https://github.com/TrogonEngine/trogon): `go run ./authoring/editor/cmd/studio -project /path/to/this/project -scene scenes/level.scene`.
- `view.go` and `main.go` draw it.

`go.mod` records the SDK version and those of its dependencies.
When present, `go.work` points to your local SDK checkout. Git ignores this
file. Run `go env GOWORK` to see which workspace is active.

On a fresh checkout without the workspace, run `GOWORK=off go mod tidy` to
resolve the published SDK and its checksums, then `GOWORK=off go test ./...`.
A local SDK may contain features the published version lacks. Review changes
to `go.mod` and `go.sum` before committing them.

## Saves

```sh
./mygame -save river     # start or continue "river" and save it on exit
./mygame saves           # list the saves
./mygame -save auto      # continue from the last autosave after a crash
```

Any name of a-z, 0-9 and `-` works. While such a game runs it also saves to
`auto` once a minute, beside the frame loop. If the last save is damaged, add
`-backup` to continue from the one before it. `-saves-dir DIR` replaces the
player's folder. Without `-save`, progress lasts for one session.

[game/slot.go](game/slot.go) says what a save holds and names the player's
folder after the module path. Choose that name before the first release and
raise `Schema` whenever the contents change. The starter saves no picture: pass
one in `saves.Meta`. The [guide](https://github.com/TrogonEngine/trogon/blob/main/foundation/core/saves/README.md)
explains slots for a menu, and [cloud saves and achievements](https://github.com/TrogonEngine/trogon/blob/main/foundation/core/online/README.md)
come on top.

## Let an agent play

```sh
go run -tags agentapi . -agent /tmp/mygame              # in the window, for you to watch
go run -tags agentapi . -agent /tmp/mygame -no-window   # the rules alone, at full speed
```

Any MCP client can then look, play and go back to a mark. The
[guide](https://github.com/TrogonEngine/trogon/blob/main/authoring/agents/GUIDE.md#let-an-agent-play-your-game)
shows how to connect it. [game/agents.go](game/agents.go) says what the agent
sees: keep it to what your player can see. The agent can save
a good run in `game/testdata/plays`, and `go test ./game` then plays it again
each time. Without the tag none of this is in the program.

## Release for Linux and Windows

Edit `release.json`, commit the game and run this from the SDK checkout.

```sh
python3 -B packaging/game.py build /path/to/this/project /path/to/new-directory --version v0.1.0
```

It writes a ZIP for each system, a `.deb` and a Windows installer. The
[release guide](https://github.com/TrogonEngine/trogon/blob/main/packaging/README.md)
also has a GitHub workflow that publishes them when you push a tag.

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
For `go run .`, pass `-mods-dir ./content/mods` since Go runs a temporary binary.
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
`Game.Journal.Save()` and `Restore(data)` for the journal's part of a save.
The journal includes inventory, objectives, private script variables and
a content fingerprint. The game saves player position, world state and
event outputs separately, see [Saves](#saves).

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
Patrols can travel between Y = 0 and Y = 3 through door records.
[The navigation map](game/patrol.go) reads barriers from the active catalog.
The simulation creates an entity for each moving NPC and checks distance
before triggering a conversation.

To offer the lantern trade from your own UI, read
`g.Journal.Dialogue("courier:iara")`. Show the available choices. On the
simulation thread pass the selected ID to `g.Choose("courier:iara", choiceID)`.
After the quest, the trade spends a coin, grants a lantern and changes Ada's
walking speed. [TestCrew](game/patrol_test.go) runs the exchange headlessly.

Use `g.SaveMods()` and `g.RestoreMods(data)` between ticks to save patrols,
combat, inventory, gear, dialogue, quests, timers, animation, speed and reach together.
The mod chunk includes the gameplay clock, pending spell requests, mana,
effects, merchant stock and perk progress. Restore player position and
beacon state before the mod chunk. See [the slot implementation](game/slot.go).

### Defend the signal tower

Install Courier and Long Road first. Crew and Watch are optional.

```sh
./mygame mods install examples/signal
./mygame mods enable-tree signal
./mygame mods verify
./mygame mods refs signal:stairs
./mygame
```

Walk east with D. At the green dock, press E to climb to the lookout
and E again at the landing to return. The red raider comes on duty one
game minute after midnight. The clock advances one game minute per
real second. Friendly and hostile factions choose targets automatically.
Combat requires line of sight on the same floor. Defeat the raider to
raise the orange flag. Continue east to the violet bell, then return to
the dock with A to complete the original quest.

[Signal records](examples/signal/records.json) define a new floor connection,
an upper barrier, factions, shifts, a crafting recipe and a flag animation.
[The script](examples/signal/game.tmod) crafts and equips a boarding hook,
uses water after the first hit and starts a timer when the raider falls.
A timer event plays the flag clip. The game exposes the events in
[ModAPI](game/mods.go). Attack, alert, chase and lost use the acting
character as the subject. Damage and death use the victim. Read `amount`
for damage dealt. The actor ID of the player is `@game:player`.

[The integration test](game/encounters_test.go) plays the route, checks
collision and cross-floor combat, and restores a mid-battle save.
Change the sample `BuildID` to identify your own simulation and map before
sharing a setup. Use these commands to try a separate, verified installation.

```sh
./mygame mods lock > signal.json
./mygame mods bundle signal.tmods
./mygame mods unpack signal.tmods second-install
./mygame -mods-dir second-install mods check signal.json
./mygame -mods-dir second-install
```

### Runes of the Ferryman

With Courier, Long Road and Signal installed, run the following commands.
Crew and Watch add extra patrols.

```sh
./mygame mods install examples/runes
./mygame mods enable-tree runes
./mygame mods verify
./mygame -save river
```

Press **Q** to cast River ward. A small cube circles the player on an
animated joint. Walk east with **D** through the green dock. Iara teaches
Reed mail. Cold current fires when you first spot an enemy. Reach the
violet bell and return with **A**. Turning in the quest teaches High tide
and spends two of the three coins on willow tea. The terminal shows each
action. Change [the script](examples/runes/game.tmod) or [the records](examples/runes/records.json)
to create a different trade, perk or spell.

- `focus` fires when Q is pressed. `cast` requests a spell. The starter
  selects the current enemy, the caster, or the first wounded ally in
  stable ID order within sight and range. It processes up to 16 requests
  per tick. `casted` fires on success with the spell ID. Requests from
  combat results wait until the next tick. `healing` reports actual HP gained.
- `gain` awards skill XP and `learn` spends points. `buy` and `sell` take
  an offer ID and a quantity. Scripts here can trade remotely. Add your
  own proximity checks if a shop should only work at its counter.
- `appearance` selects the player's body mesh, color and attachments.
  `motion` drives both rigid attachments and weighted character meshes.
- Run with the same `-save river` to continue. Use a separate save for each
  loadout. The game does not start with an invalid save or one made with
  other content, or if it cannot write to the folder. A player who is
  defeated is not saved: the last save from before that stays.
  See [the restart test](game/runes_test.go).

### Riverkin

Generate [the river keeper](examples/riverkin/README.md) in the game
directory. It works alone or after Runes. When both are active, Riverkin
replaces the orbiting charm and keeps the spells. Start a separate save
for the changed mod list.

```sh
go run ./cmd/riverkin
./mygame mods install examples/riverkin
./mygame mods verify
./mygame -follow -save mage
```

Use **W A S D** or the left stick to walk. Stop and watch the hood sway. Tap **Q**, or the
top face button, for the casting gesture. The gesture can play even without a spell or enough
mana. Only the game decides whether a spell succeeds. The optional
`-follow` camera moves with the character.

Edit [the player record](examples/riverkin/records.json) to change
`motion`, `walk_motion` and `cast_motion`. All three use the same rig.
The starter blends between clips over 0.12 seconds. When a save loads,
the character resumes its base motion at the saved simulation time.
An in-progress gesture or blend is cosmetic and is not saved.

[The asset validator](game/mods.go) checks the selected appearance
against the winning mesh, model and materials before each mod mounts.
[The view](view_skin.go) applies the current pose after scene extraction
and uploads the mesh again if the renderer is rebuilt.

### Salvage

Install [Salvage](examples/salvage/README.md) after Courier, Long Road,
Signal and Runes. Riverkin is optional. Start a fresh save.

```sh
./mygame mods install examples/salvage
./mygame mods enable-tree salvage
./mygame mods verify
./mygame -follow -save salvage
```

Walk right to the green dock seal. Defeat the prowler for the Tide key,
ring the violet bell and return to Iara. Stand on the seal and press **F**.
The chest opens, the ring equips and the terminal shows the bonus items.
For a different roll, start a new save with `-loot-seed 912`. Keep the
same seed when resuming. The default is zero.

Use [the records](examples/salvage/records.json) to add loot to another
quest or enemy. The following rules belong to [the starter](game/treasure.go).

- A `container` uses the radius of its `location`. Set `key` to require
  an item the player keeps, `completed` to require a quest, or both.
  Set `restock` in seconds for a refill after the box is emptied.
- Set `loot` on an NPC with a faction. Press **F** within the player's
  reach to search the defeated NPC. Set `auto_loot` to true to collect
  the drop immediately. If the inventory is full, make room and press
  **F** near the body. Each press collects at most one source, starting
  with the closest reachable one on the same floor.
- The player's `loot_skill` supplies the level at death or first opening.
  Omitting it selects level zero. A saved chest keeps its actual contents.
  A pending drop keeps the original level and uses the NPC ID and seed
  to reproduce the roll.
- [The script](examples/salvage/game.tmod) receives `dropped` for an NPC
  and `looted` for a chest after a successful nonempty transfer. Use
  `subject` for the source ID, `level` for the original roll level and
  `quantity` for the total units received. Games can use `Game.Containers`
  to implement their own inventory UI and interaction rules.

### Optional release commands

The default build handles local mods. Build with
`go build -tags moddownloads -o mygame .` to include the additional
`mods keygen`, `mods sign` and `mods fetch` commands. Fetch requires a
trusted publisher public key, a minimum release number, a direct HTTPS
release URL and a new destination. It never runs at game startup.
