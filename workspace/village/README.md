# Pineford

A small native Trogon game for trying the optional simulation in worlds/life. Pineford is a separate consumer of the local engine, with its own Go workspace. It leaves the SDK pins, Waterworks and existing game defaults alone.

## Play

Use Go 1.27.1 from the village directory with the verified ../integrated workspace. For the standalone game and Studio builds, set GOWORK=off to use the dependencies in go.mod.

~~~sh
cd village
go run . -all
~~~

The four options default to off. Use any combination of -routines, -roam, -errands and -drops. For example, use `go run . -drops -slot tools.save` to test item persistence with no NPCs. The -all preset accepts individual overrides such as -all -roam=false.

In the packaged Linux amd64 build, run `./pineford -all` from the extracted folder. A desktop session with graphics support is required to play. For a single offscreen image, use `./pineford -all -png village.png` with a new output filename.

| Control | Action |
|---|---|
| WASD or arrows | Walk. North is up on the map. Roads connect all five landmarks. |
| E | Accept a letter from a nearby resident or deliver the active letter. |
| Q / X | Preview a letter / decline the preview. |
| Tab | Select the lantern or hammer. |
| G / F | Drop the selected item or recover an item in the same cell after it lands. |
| B | Ring the bell. Residents with routines seek home for 90 game seconds. |
| H | Warn residents within four cells. |
| T | Wait four hours. The town advances along its routes. |
| F5 / F9 | Save or reload the slot. |
| Esc | Exit without saving. |

The blue map marker is the player, mint marks residents, yellow the recipient, orange a dropped item and white a landmark. When an item is on the ground, the bag shows its displacement from you. Positive X is east and positive Z is south.

## Choose campaign settings in Studio

Run `go run ./cmd/studio` here. Open **Project settings**, choose **Pineford campaign** from the modules list, set each choice to **On**, **Off** or **Inherit** and click **Apply**. This launcher registers the page through the existing plugin API. Its empty scene is a settings workspace. The player generates Pineford when it starts.

Start the game with `go run . -project . -slot new.save`. To use an existing named setup, add `-profile Name` to the launcher and player. Use a separate slot for each campaign. An incompatible slot cannot be loaded or overwritten. The player reads project settings only with `-project`. The `-all` preset takes precedence over saved selections and explicit feature flags take precedence over both. For example, `go run . -project . -roam=false` leaves the saved project untouched.

## Run an agent without a display

Use the first command from source or the second inside the extracted Linux package. Each client starts one process over MCP stdio. With no commands there are no updates or frames. The dedicated agent omits the renderer, GPU, window backend and Studio.

~~~sh
go run -tags nullbackend . -all -slot agent.save
./pineford-agent -all -slot agent.save -agent-fps 1
~~~

The desktop player also accepts `-agent-lite`. Agent mode defaults to at most two Go scheduler threads and a soft Go memory target of 96 MiB. Set GOMAXPROCS and GOMEMLIMIT to override them. The memory target is not an operating system limit.

Call the `pineford` tool with `{"op":"state"}` first. Only the enabled operations appear in the tool schema.

* `{"op":"step","ticks":60}` advances one second of fixed updates. Each call accepts 1 to 36,000 ticks. The town clock stays off without residents. Use `wait` for four game hours.
* `north`, `south`, `east` and `west` move one cell. Try `{"op":"walk","target":"NIA"}` or target a landmark such as `hub`. A moving target can leave while you walk. With residents enabled, use `close` or `open` with a landmark target to control a road gate. Closed gates appear in red.
* Use `talk` for a quick delivery interaction. For a choice, call `offer` then `accept` or `decline`. Use `abandon` to end an active job. Saves include active jobs and the latest 32 journal entries. An unaccepted preview expires on reload.
* Use `select`, `drop` and `pickup` for items. Use `warn` for a local warning or `alarm` for the town.
* `map` draws a 160 × 160 north-up PNG on the CPU only when requested. The default cap is zero, which disables images. Set `-agent-fps` to 1 through 5 to enable them. A request over the cap returns a tool error without waiting.
* `save`, `load` and startup `-resume` require an explicit `-slot`. Clients cannot supply a path through the tool.

## Change a resident's day

Try `go run . -routines -roam -schedule scenes/schedule.json` or `./pineford -routines -roam -schedule schedule.json`. Keep the same schedule when resuming. The file does not enable any simulation options by itself.

Each row names one resident. Omitted residents retain their regular schedules. List shifts in ascending 24-hour HH:MM order. Use `home`, `hub` or `landmark/0` through `landmark/3` for destinations. Activities are work, post, mill, lunch, rest and break. A break can omit its destination. During free time, customize roaming with roam_places, roam_radius and rest_seconds. The HUD shows a destination during travel. Work gestures begin on arrival.

## A two-session check

1. Start with -all. Speak to Nia at the post and drop the lantern. Select the hammer with Tab and drop it too.
2. Follow a road out of the village, ring the bell and wait four hours. Save with F5 and exit.
3. Run `go run . -all -resume` or `./pineford -all -resume`. Find the moving recipient on the map, approach and press E. You receive one coin.
4. Return to the post, pick up just one item, save and reload. The other item stays on the ground.

The default slot is pineford.save in the current directory. Specify a different -slot for another campaign. Use the same seed and switches when loading. F5 replaces a valid compatible slot after syncing a temporary file. Invalid slots and slots from a different map or option set are refused. Only run one writer per slot.

## Tests

~~~sh
cd village
go test -count=1 ./...
go test -count=1 -tags nullbackend .
go vet -buildvcs=false ./...
python3 -B test-panel.py
cd ../integrated/worlds
go test -count=1 ./...
~~~

The panel test uses a temporary Go overlay to exercise the Studio controls for all 16 selections. It requires the integrated workspace. TestRestart runs a delivery and two-item round trip across processes. TestEngineKeysAndMidFallReload injects key presses through Trogon's fixed-step input. To exercise frame capture on a supported backend, run `PINEFORD_RENDER_TEST=1 go test -count=1 -run '^TestRenderRoundTrip$' .`.

Build and test a standalone Linux amd64 package in a fresh directory from village. The build uses the locked go.mod with GOWORK off. The check uses Linux procfs and exchanges saves between the two executables under all 16 option combinations.

~~~sh
out=$(mktemp -d)
python3 -B package.py "$out/pineford.tar.gz"
tar -xzf "$out/pineford.tar.gz" -C "$out"
python3 -B test-package.py "$out/pineford"
~~~

The game uses the engine’s Throw API with zero initial velocity for vertical drops. The engine saves the flight and resolves ground contact. It has no rigid-body stacking, interior streaming or crowds avoiding each other. The four residents, alarm response and delivery type are game content. Campaign changes take effect on the next launch. Existing games have to opt into the page.
