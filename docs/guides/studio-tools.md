# Studio authoring and export guide

Open a project and press **Ctrl+Shift+P** to find a command by name. The list follows the current view. Stop Play before editing. For a first test, open a 3D scene and choose **Sculpt mesh terrain**.

## Build from source

Use Go 1.27.1 from the engine checkout. Studio runs `.tmod` tools directly. The optional `trogon-author` media importer has its own Go module.

```sh
mkdir -p ../bin
(cd tools/author && GOWORK=off go build -o ../../../bin/trogon-author .)
GOWORK=off CGO_ENABLED=0 go build -o ../bin/trogon-studio ./authoring/editor/cmd/studio
PATH="$PWD/../bin:$PATH" ../bin/trogon-studio
```

## Navigation mesh

1. In a 3D scene with a static floor collider choose **Navigation mesh**, then an agent radius. Click the start and the destination on the ground.
2. Green edges show walkable polygons, blue shows the path, and red connects the endpoints of an incomplete query. The status line reports distance and the query result.
3. Select a wall or closed door in the hierarchy. Reopen **Navigation mesh** and choose **Toggle selected obstacle in preview**. This temporarily omits one collider. The scene stays unchanged.
4. **Save preview mesh beside the scene** writes `<scene>.navmesh` including the current override. Read those bytes with `navigation.Mesh.UnmarshalBinary`. Rebuild after editing the scene.

Baking covers the two points plus 10 m horizontally. The maximum span between the points is 96 m on X and Z, and 32 m on Y. The preview ignores triggers, dynamic and kinematic bodies. It accepts boxes, spheres, capsules and loaded triangle colliders. A mesh collider with more than 300,000 indices exceeds the preview limit.

The read-only agent method [world.navigation](../../authoring/agents/docs/agent-api.md) uses the same baker for primitive colliders. Pass an optional entity UUID in `ignore` to test an open door. Coordinates and dimensions use metres.

```json
{"world":"edit:room","start":[-4,0,0],"goal":[4,0,0],"radius":0.4,"height":1.8}
```

## Agent playtest

Save the scene and choose **Agent playtest** from the arrow next to **Play**. Choose 2D for a side-view map or 3D for a walking character. The same agent runs headless from the engine checkout.

```sh
../bin/trogon-studio -project /path/to/game -scene scenes/main.scene -playtest 2d > report.json
../bin/trogon-studio -project /path/to/game -playtest 3d -playtest-ticks 12000 > report-3d.json
```

Omit `-scene` when the project opens one scene. The command writes JSON to stdout. It exits with status 1 for a failed test or setup error. Check `error` for an incomplete run and `failures` for the number of failure groups. A report with only review items exits successfully.

| Report | Meaning |
| --- | --- |
| `failure` | A simulation step failed, a linked script faulted, or replay confirmed the player could not move with any tested input. |
| `review` | A fall, possible dead end, missed goal or unconfirmed movement problem. A 3D fall means the player went eight units below spawn. In 2D the map floor sets the threshold. |
| `goal` | The shortest route found to a 2D goal trigger. A missed goal only describes this search. |

The agent starts from a private copy of the saved scene, including expanded prefabs. It first waits for up to 180 ticks with a player, then tries movement and jumps with seeds 1, 7 and 42. Each seed gets 7,200 ticks by default. Set `-playtest-ticks` from 1 to 36,000. Without a character, the agent uses one full budget of idle ticks to check scripted behavior. A fault during the idle test stops exploration after a replay.

Each sequence of `inputs` starts at spawn. Hold each input for its listed number of ticks. A plus sign combines buttons. The finding's `tick` is the length of that sequence. A missed goal records seeds and budget instead. An `unstable` result means the replay differed. For a script fault, `source` gives the project file and available one-based line and column. Select **Run again** after a fix to repeat the search.

Local runs use Studio's built-in movement, collision primitives, gameplay graphs and linked `.tmod` scripts. They work offline. They do not render frames, load external terrain or collision assets, or run a custom Go game program. For game-specific rules and actions, use the [running game adapter](../../authoring/agents/GUIDE.md#connect-an-agent).

### Run a continuous scenario

To catch an error that takes several minutes to appear, save this example as `soak.json`. It exercises a scripted scene such as the lift for ten minutes of game time.

```json
{
  "steps": [{"action": "idle", "ticks": 600, "expect": "running"}],
  "repeat": 60
}
```

```sh
../bin/trogon-studio -project /path/to/game -playtest 3d -playtest-scenario soak.json > report.json
```

Use the same JSON as the arguments to `trogon_scenario` over MCP. Start with `trogon_inspect` for the actions and checks supported by the scene. For a platformer, try `{"steps":[{"action":"right","ticks":20,"expect":"moved"},{"action":"idle","ticks":60,"expect":"safe"}]}`. The `safe` check covers all ticks since spawn. A fall alone is a review item.

The sequence starts at spawn once. Each cycle continues from the previous one. The optional `repeat` counts **total** cycles and defaults to one. The entire plan must fit in 256 steps and 216,000 ticks, one hour at 60 Hz. Studio validates the steps before starting. The CLI takes one JSON file up to 1 MiB and rejects combining it with `-playtest-ticks`.

The first failed check or simulation error stops the run and gives the CLI a nonzero exit status. Read `findings[].step` for the one-based step in the expanded sequence, `tick` for the exact time, and `source` for script locations. Studio retries a finding from spawn and sets `unstable` if the result differs. The report's `test` object contains all planned steps, including any that never started. You can save that object as the next scenario file.

### Check game state and keep regressions

Name a check in `checks` and use it as a step's `expect`. The check reads public state at the end of that step. Use a JSON pointer such as `/player` or `/inventory/keys/0`. Use `eq` and `ne` for JSON values or `lt`, `le`, `gt` and `ge` for numbers. A missing field fails the check.

```json
{
  "scene": "scenes/main.scene",
  "mode": "3d",
  "checks": {"playerPresent": {"at": "/player", "op": "eq", "value": "Player"}},
  "steps": [{"action": "idle", "ticks": 60, "expect": "playerPresent"}],
  "budget": {"frame_ms": 100, "heap_bytes": 268435456}
}
```

Both budgets are optional. Saved scenes measure the slowest simulation tick and sample the process Go heap on the first and last tick and every 60 ticks. A budget failure stops the run. Use a single scenario to measure performance. To compare strategies, call `trogon_batch` with `{"agents":[{"name":"wait","scenario":{"steps":[{"action":"idle","ticks":60}]}},{"name":"jump","scenario":{"steps":[{"action":"jump","ticks":20}]}}]}`. Each of up to four named agents starts at spawn in its own simulation. Results follow request order.

Place scenario JSON files or recorded `moves` files in `tests/play/`. Each file must contain exactly one of `steps` and `moves`. Optional `scene` and `mode` select the target for a plan. For plans without a mode the suite defaults to 3D. Use `-regressions -playtest 2d` for 2D.

```sh
../bin/trogon-studio -project /path/to/game -playtest 3d -playtest-scenario walk.json -playtest-save-failure
../bin/trogon-studio -project /path/to/game -playtest 3d -playtest-scenario walk.json -playtest-record
../bin/trogon-studio -project /path/to/game -regressions
```

`-playtest-save-failure` saves the inputs of a failed test and still exits with an error. Studio also offers **Save test** on a failed scenario. `-playtest-record` saves a passing plan with a state hash for each tick. Replay reports the first divergent tick. Record without budgets and keep the complete trace under the 1 MiB file limit. All saves create new files. MCP calls to the saved scene leave the project untouched.

### External MCP access

Codex and Claude Code run outside Studio. Use **Live runtime** to play the game that's already running or **Saved scene** to work on a separate copy. You can register both servers. Both speak MCP over stdin and stdout. The external client controls which observations are sent to its provider.

#### Live runtime

Use the live bridge's `play` tool to run the same steps from the game's **current** position. For example, record a reference image after step two with the following arguments.

```json
{
  "op": "scenario",
  "scenario": {"steps": [{"action": "idle", "ticks": 10}, {"action": "right", "ticks": 20, "expect": "moved"}]},
  "pictures": {"2": "walk-right"},
  "record": true
}
```

Restore the same starting state and omit `record` to compare with the reference. Picture keys count expanded steps from one. Live assertions read the game's public state. Use the saved scene for per-tick hashes. The bridge releases the controls when the sequence finishes. The player stays where the sequence left them.

Live budgets cover the actions in this run. The runtime measures host frame intervals during each action and samples the Go heap at the action boundaries and once a second. The bridge checks those peaks after each block of up to 300 ticks and stops on a violation or a missing measurement. Startup, earlier actions and the wait between calls stay out of the calculation. Open **Client activity** or **Standalone game activity** and select an action for its measurements. The overview still shows the whole session.

For a development build, put Studio and its bridge in the same directory. From the engine checkout, run these commands.

```sh
mkdir -p ../bin
GOWORK=off CGO_ENABLED=0 go build -tags agentapi -o ../bin/trogon-studio ./authoring/editor/cmd/studio
GOWORK=off CGO_ENABLED=0 go build -o ../bin/mcp-bridge ./authoring/agents/cmd/mcp-bridge
```

1. During ordinary scene Play, click **MCP → Share this Play session** beside the pause control. Play continues at its current position. To wait for the agent at spawn, use **Play → Agent playtest → Live runtime → Start paused and share**.
2. Choose **OpenAI Codex** or **Claude Code**. Copy the command into your terminal and reopen the client. The registration is called `trogon-live` and targets this project and scene. The client can discover the tool before sharing starts. Call `play` with `{"op":"look"}` to check the actual connection.
3. Ask the client to observe, try a move, report failures and release control. The toolbar shows **MCP ON** when shared and **AGENT** when a client has the controls. **Pause** takes control back immediately during agent input. **Stop sharing** disconnects clients and keeps Play open. Stopping or restarting Play ends sharing.

| Arguments to the `play` tool | Effect |
| --- | --- |
| `{"op":"look"}` | Read available actions and current state without taking control. Use `state.tick` for the Studio preview tick. The outer tick counts ticks on the bridge clock. |
| `{"op":"look","picture":true,"width":640}` | Get a PNG of the 2D or 3D game view alongside the state. Studio leaves out panels, selection handles and dialogs. |
| `{"op":"do","steps":[{"hold":["right"],"ticks":20},{"hold":["right"],"tap":["jump"],"ticks":10}],"stop":["fault","fell","goal"]}` | Drive the same player for up to 30 ticks. Check the returned state and events. The client retains control between calls. |
| `{"op":"do","steps":[{"hold":["right"],"ticks":18}],"film":6,"width":960,"stop":["fault","fell","goal"]}` | Sample every six ticks and at the end of the move. The PNG shows the frames in order. The `film` array lists their bridge ticks. |
| `{"op":"look","see":["/report"]}` | Read only the Studio playtest report from `state["/report"]`. The report uses preview ticks. |
| `{"op":"mark"}` | Take control and save the current point. Keep the returned `mark` ID. |
| `{"op":"back","mark":"m1"}` | Restore the checkpoint with that ID, including the live report. |
| `{"op":"try","plans":[{"steps":[{"hold":["right"],"ticks":12}]},{"steps":[{"hold":["right"],"tap":["jump"],"ticks":12}]}]}` | Test both routes from the current point, return a result for each in `tried` and restore the starting point. |
| `{"op":"profile","sort":"ram","limit":10}` | Rank objects in the shared Studio preview by referenced storage. |
| `{"op":"profile","group_by":"asset","sort":"owners"}` | Find resources used by the most objects. |
| `{"op":"profile","sample_ticks":60}` | Measure the next 60 normal ticks of a shared preview or game without advancing or taking control. |
| `{"op":"history"}` | Read up to 256 recent actions, connected profiles, frame timing and Go heap statistics. |
| `{"op":"visual","baseline":"spawn","record":true}` | Store a PNG reference for this bridge profile and runtime directory. |
| `{"op":"visual","baseline":"spawn"}` | Compare the game view against that reference. Omit the label to check only for a blank frame. |
| `{"op":"edit","object":"<id from look>","position":[1,2,3]}` | Move an object in local metres in the running copy. Requires live edit access. |
| `{"op":"release"}` | Give control back. A paused Studio preview stays paused. |

Studio supplies player position and facing, ground contact, 2D route outcomes and up to 64 objects with world positions, collider data and script faults. A `turn` pair in a 3D step turns right and down by 0.003 radians per unit per tick. Live moves affect the running game immediately. If the response includes `no_picture`, check `ran` and the state before sending another move. Retry the picture with `look`.

Open **MCP → Live playtest report** during sharing or **Play → Agent playtest → Live playtest report** after stopping Play. The report covers the shared interval, including local play between agent turns. It lists the first 16 findings and the last 24 groups of consecutive agent inputs. It flags omitted entries, records the tick of a 2D goal and marks falls for review. A drop of more than eight units below the player's height at the start of sharing counts as a fall in 3D. Select a script failure to open its source. Scripts already paused when sharing began have no known failure tick.

Studio keeps the latest live report in memory. **Copy report** saves the displayed snapshot to the clipboard as JSON. Starting another share replaces it. For a replay from spawn, use the saved-scene tools below.

##### Discovery, permissions and diagnostics

Use `mcp-bridge -attach auto -client codex` or `mcp-bridge -attach auto -client claude` to discover shared Studio previews and starter games on this machine. The host and bridge must share a user cache directory. Call `play` with `{"op":"runtimes"}`, then `{"op":"select","runtime_id":"<id>"}`. With one target the bridge selects it on first use. Selecting a different target closes the previous session. Use a fixed directory to bind a client to one project.

Before sharing, open **Live runtime → Client permissions**. Choose **Off**, **Observe**, **Play** (default), or **Play and edit live objects** for each profile. Stop sharing before changing them. The choices apply to the current Studio session. The starter accepts `-agent-codex edit -agent-claude read -agent-player off`. Clients without a profile use `player`. Profiles use separate local credentials issued on each share. Only share with trusted clients. Programs with access to the same user's files can read those credentials. The bridge has no project editing commands. Use the external editor to save a fix.

**MCP → Client activity** shows the connected profiles and action details. **Agent playtest → Standalone game activity** reads the most recent shared game log for this project, also available through **Agent step history → Sessions**. The log includes scene changes, abandoned routes and local timestamps. A movement lasting 90 ticks with less than a centimetre of horizontal displacement can flag a stuck player. Frame diagnostics count host frames over 1/30 second and stalls over 250 ms. Heap figures sample live Go allocations once per second and flag more than 512 MiB. GPU memory and process RSS are outside this measurement.

To compare images, pause at a reproducible view and use the same bridge profile. A channel difference greater than 12 out of 255 counts as a changed pixel. More than 1% changed pixels, different dimensions or a nearly uniform image set `review`. Confirm the cause with `look` and `picture` before treating it as a failure.

##### Checkpoints and alternate routes

Use `mark` before a risky move. After a fall, use `back` with the returned ID. To compare up to 32 alternatives, use `try` with a list of plans. Each plan can include its own `stop` events. Read the results and use `do` to play the chosen moves. Send `release` when finished.

Studio keeps the latest 16 marks in memory while sharing. Every restore resets the live simulation, camera, script variables and report to the saved preview tick. The bridge advances one tick to release held controls. The preview waits for the next input. Reloading a script invalidates earlier marks that used it. Stopping sharing discards the live mark IDs. A fatal error that closes Play ends the session.

**Keep checkpoint** and an agent's **mark** also keep the latest 16 eligible points per project and scene in the local cache. Use a saved scene with no live edits and up to 36,000 recorded ticks. After a restart, open the same scene and choose **Play → Agent playtest → Saved checkpoints**. Studio replays the inputs from spawn, checks world and script state, and pauses at the saved tick. A mismatch cancels restoration. A mark can still work in memory if persistence fails. Check `history.problem` for the reason.

Open **Agent step history** and select **Tested 2 plans** for a two-plan request. The list shows each plan’s first move, outcome and tick. Select a plan to review its steps and replay. **Sessions** also includes routes abandoned with `back`. Each route includes the steps leading up to its checkpoint. The session limit below applies to these routes, so a large trial can displace older plans. The MCP response includes all completed results.

##### Agent step history

Open **MCP → Agent step history** to watch the current session. After Play ends, open **Play → Agent playtest → Agent step history**. Choose **Sessions** to switch between runs of the same scene.

Each inspection, move step and return of control has its own row. Two consecutive moves stay separate even if they hold the same controls. Search for an action or outcome, or type a preview tick to find the step that covered it. Select a move to see the connection number, its place in the request, ticks played versus requested, changes in player position and the outcome. **Open script** jumps to a recorded error when its source is available. **Copy history** puts the selected session’s retained entries on the clipboard as JSON. A step covers the ticks after `from` through `to`, inclusive of `to`.

When sharing ends, Studio writes the history to its local user cache. It keeps up to eight nonempty sessions per project and scene, with the latest 256 entries per session. The cache excludes typed text and raw requests. The archive stays local to Studio. Clients can request the current share's recent activity through `play` with `{"op":"history"}`.

##### Replay and compare

Choose **Replay** in the history or on a step to review a snapshot of the session. Starting from a step takes you to its outcome. Playback leaves the live world and the agent’s controls alone. Space plays or pauses. Drag the time bar to seek, use Left and Right for individual samples, or click the speed button for half, normal or double speed. **Next issue** jumps to a fall or error. Select **Open script** at a script fault to inspect the recorded line.

During agent input Studio samples the game view every six preview ticks and at action boundaries. The replay retains up to 240 samples and 2 MiB of compressed pictures per session, thinning older samples when necessary. The pictures exclude editor panels. Software 3D rendering reuses pictures requested by the agent. A sample without an image shows the recorded player path when positions are available.

Pictures stay in memory by default. **Keep pictures** saves them in the local history when sharing ends, or immediately for a finished session. **Forget pictures** removes that session’s images from the cache. **Copy history** excludes pictures in either case.

To check a fix, record an uninterrupted run with **Start paused and share**. Let the agent control the game from the first tick. Stop Play, save any edits and open **Replay → Compare run**. Studio runs the recorded moves in a private copy of the current saved scene. It uses actual step durations, including early stops, and compares events, their ticks and end positions with a one-centimetre tolerance. It stops at the first simulation or script error. **Run again** reloads the saved scene and scripts. The comparison covers movement and events. Client assertions and pixel comparisons are outside its scope. The comparison accepts up to 36,000 ticks. If sharing started mid-game or agent input has gaps, use visual replay to review what was recorded.

##### Regression tests

After stopping Play, use **Agent step history → Replay → Save test** on a complete run from spawn. The project stores moves and expected outcomes under `tests/play/`. Interrupted recordings with missing ticks, live edits or an unmet client condition cannot become a test. Check these files into source control to keep them with the project.

Open **Agent playtest → Run regression tests**. Keep the results open to retest automatically when the saved scene, a .tmod script or a test changes. Click a script error to inspect its source. A run fails on a script fault, a simulation failure, a fall, a missed recorded goal or a movement discrepancy over one centimetre on an ordinary step. A previously failing step must now finish without that failure. These tests use Studio's built-in simulation.

Run `trogon-studio -project /path/to/game -scene scenes/main.scene -regressions` for JSON and a nonzero exit status on failure or an empty suite. An external saved-scene client can run `trogon_regressions` after it saves a fix.

##### Standalone games

A project using `starter.Main` can offer its actual window, controls and scene state. The starter supports pictures and film when rendering. Its live checkpoints follow scene transitions and restore built-in menu navigation, focused controls, the HUD and visual preferences. Custom widget internals and text input are excluded. Here the game itself runs the neutral tick on every restore, including the start of each plan and the final return. Standalone marks last while the game is shared. The `/report` field is specific to Studio. From the game project, run `go run -tags agentapi ./game -agent "$HOME/.cache/trogon-dev"`. Games implementing [the attach plugin](../../authoring/agents/GUIDE.md#let-an-agent-play-your-game) can use the same bridge. For a game already running with `-agent`, use its existing directory. Choose one client command.

```sh
codex mcp add trogon-live -- /path/to/mcp-bridge -attach auto -client codex
claude mcp add --transport stdio trogon-live -- /path/to/mcp-bridge -attach auto -client claude
```

The bridge reads the local token file and connects to the game's Unix socket. Keep the folder private and use a short path. Only enable access for trusted clients. A release build without `agentapi` has no runtime listener. A custom Go preview launched with `-preview` needs its own game integration. The Studio toolbar shares the built-in scene preview.

For another machine, launch the bridge through an existing SSH connection, for example `codex mcp add trogon-live -- ssh -T game-host /path/to/mcp-bridge -attach /path/to/private-directory`. Use paths on the game machine. Keep the token there. If a connection breaks, inspect again before sending more input. The bridge never retries a move automatically.

#### Saved scene

Each saved-scene MCP connection starts its own headless copy. The Studio window can be closed. The server opens no network port and accepts no project paths in tool calls.

In **Play → Agent playtest**, choose **OpenAI Codex** or **Claude Code** under **External MCP access**. **Copy command** uses the current executable, project, scene and view. Run it in a terminal on the client machine. **Copy config** gives an alternative entry for Codex TOML or Claude Code JSON. Merge that entry into your existing configuration. Choose a distinct server name if you already have one called `trogon`.

For a local connection, use the command for your client and reopen it. Substitute absolute paths. Change `2d` to `3d` for a walking character.

```sh
codex mcp add trogon -- /path/to/trogon-studio -project /path/to/game -scene scenes/main.scene -mcp 2d
claude mcp add --transport stdio trogon -- /path/to/trogon-studio -project /path/to/game -scene scenes/main.scene -mcp 2d
```

For access from another machine with an existing SSH connection, have the client start the same stdio server through SSH. Use the game host’s paths and an SSH alias that can connect noninteractively. Keep the remote command’s stdout reserved for MCP.

```sh
codex mcp add trogon -- ssh -T game-host /path/to/trogon-studio -project /path/to/game -scene scenes/main.scene -mcp 2d
claude mcp add --transport stdio trogon -- ssh -T game-host /path/to/trogon-studio -project /path/to/game -scene scenes/main.scene -mcp 2d
```

Try asking “Inspect the level, test the first gap, adjust the jump timing based on where the player lands, then publish the report. Separate failed checks from falls worth reviewing.”

| MCP tool | Behavior |
| --- | --- |
| `trogon_profile` | Rank objects in the pinned scene at the current interactive tick. Replays accepted inputs in a separate copy to measure logic. |
| `trogon_inspect` | Returns the current player state, available actions, checks, limits and bounded 2D platform and goal boxes. |
| `trogon_step` | Holds an input, for example `{"action":"right","ticks":20,"expect":"moved"}`. Returns the updated state and a cumulative report. |
| `trogon_scenario` | Runs a [continuous sequence](#run-a-continuous-scenario) from spawn in the pinned scene. Preserves interactive progress. |
| `trogon_batch` | Runs up to four independent scenarios in parallel. Leaves interactive progress and the last report unchanged. |
| `trogon_reset` | Reloads the saved scene and linked scripts, clearing the private session on success. |
| `trogon_explore` | Searches automatically from spawn. Optional `ticks` sets the budget per seed. Interactive progress is preserved. |
| `trogon_report` | Returns the last step, scenario or exploration report for this connection. |
| `trogon_regressions` | Run this scene's saved regression tests and report each result, including the failure tick and source when available. |
| `trogon_publish` | Replaces the latest report in the game host’s per-user cache for that project, scene and view. |

Each `trogon_step` call replays the accepted inputs against the same scene snapshot. Interactive play allows 64 steps and 3,600 ticks at 60 Hz before reset. A failed expectation, simulation error, fall or goal ends an interactive attempt. A failed expectation describes the requested test. A missed goal during general exploration remains a review item. See `observations` for each completed step and `findings` for replay details.

To see the published result, use **Play → Agent playtest → Open MCP report** on the game host under the same OS account, with the same scene and view. **Run again** uses the current saved scene. Only publication writes the report to disk. The project stays unchanged. For an existing running Go game with custom controls, see [the engine socket bridge](../../authoring/agents/GUIDE.md#connect-an-agent).

### Profile scene objects

The object and scene results include decimal MB alongside the original byte counts. The [Trogon Go build](../../tools/forks/go/README.md) also accepts `{"op":"profile","sort":"blocks"}` for objects. Read `go_heap_blocks.block_mb` for the whole allocator slots reached by an object. The scene counts shared slots once. The `go_heap_blocks` field is omitted when there is no slot information. The standard build rejects this sort. Use `"sort":"ram"` for referenced data on either build.

Use the **play** tool with `{"op":"profile"}` in a shared Studio preview. Use **trogon_profile** with the same arguments except `op` in a saved-scene session. Each request is limited to the scene already selected by the host. It cannot switch tabs or open a project path.

1. Request `{"sort":"ram","limit":10}`. Save `scene_ram_bytes` and the first object's `id`. Use `next_offset` as `offset` to continue. The page limit is 50. The totals always describe the entire scene.
2. Request `{"object":"<id>"}` to see the component list and up to 64 of the largest referenced resources. Use `query` to search by name, ID, component or asset. Other object sort orders are `exclusive`, `shared`, `gpu`, `triangles`, `components` and `logic`.
3. For shared Play or a standalone game, request `{"op":"profile","sample_ticks":60}` and let the game run. A paused game stays paused. Read again with `{"op":"profile","sort":"logic"}` and check `remaining_ticks`. A capture can span 1 to 600 ticks. Restoring a checkpoint or ending sharing clears the capture. The saved-scene tool measures the accepted movement history on a private replay, preserving the interactive cursor.
4. To compare only the total, pass the last positive `scene_ram_bytes` as `baseline_ram_bytes`. The signed `ram_change_bytes` shows the difference.

#### Find which objects gained RAM

1. Call `{"op":"profile","baseline_id":"capture","limit":1}`. Save the returned `baseline_id`. The reference covers the entire scene even with filtering and pagination.
2. Let the scene change. Call `{"op":"profile","baseline_id":"<returned ID>","sort":"growth"}` to rank current objects by signed RAM change. Open an object with the same ID for the baseline and an `object` filter. For a saved scene, use **trogon_profile** without `op` and advance with **trogon_step**.
3. Call `{"op":"profile","baseline_id":"<returned ID>","group_by":"asset","sort":"growth"}` to rank full resource sizes by change. `owner_change` tracks the number of users. Send `"capture"` only on the first request. For later pages use the returned ID, since another capture replaces the reference.

The scene delta `ram_change_bytes` equals the sum of all current object `exclusive_change_bytes` minus `changes.removed_exclusive_bytes` plus `changes.shared_change_bytes`. An object's `ram_change_bytes` describes the change in its full referenced data. For example, losing one of two owners of an asset leaves the remaining owner's referenced size unchanged, but increases its exclusive bytes. `changes.asset_ram_change_bytes` measures the change in the union of asset storage. New objects have `added: true`. Zero changes on rows are omitted.

Each shared host keeps one reference in memory. A new capture by any client replaces it. A standalone scene change, checkpoint restore, end of sharing or successful **trogon_reset** invalidates the previous ID. Recapture if the ID expires. Each read takes a fresh current measurement against the same reference. Send `sample_ticks` and `baseline_ram_bytes` in separate requests from `baseline_id`.

Use `{"group_by":"asset","sort":"ram"}` to list full resource sizes, IDs and owner counts. Sort assets by `ram`, `gpu`, `owners` or, with a reference, `growth`. Query objects by asset ID to find direct and indirect users. On each object, `ram_bytes` equals `exclusive_ram_bytes` plus `shared_ram_bytes`. The scene total equals the sum of exclusive bytes across all objects plus `scene_shared_ram_bytes`. Both `scene_ram_bytes` and `scene_asset_bytes` count overlapping buffers once. Asset and component subtotals are already included in the scene.

The byte count covers component slots, interned payloads and reachable asset storage. It excludes runtime tables, caches, allocator overhead and opaque data such as map contents. Check `partial_assets` and `unloaded_assets` for coverage. A resource with `partial: true` only includes measurable storage. A resource with `missing: true` has no measured data. `gpu_upload_bytes` is the source payload for mesh and mip uploads. RSS and device memory have separate scopes. A headless replay usually has no resident asset registry or GPU counters. `logic_ns` and `script_ns` are elapsed totals over `timed_ticks`. Missing call counts mean the corresponding handler was not observed.

In shared Play, `studio_process` gives current heap usage, object count, garbage collection cycles and, on Linux, RSS. The renderer may provide `device_vram_bytes` and `device_vram_budget_bytes`. The timing window starts immediately after `sample_after_tick` and can end before the current `tick`. Completed captures report `sample_seconds` and, when available, `sample_render` counts for frames, draws and instances. Linux also reports `sample_cpu_percent` for intervals of at least 100 ms. One fully busy core is 100%. These measurements include the whole Studio process. Use the [Studio profiler](../../authoring/editor/GUIDE.md#performance-profiler) to compare open scenes.

### Diagnose the running engine

In a shared 3D preview or standalone game, call `{"op":"profile","limit":1}` after a frame has rendered. The optional `ray_tracing` field reports the renderer's frame number, the current `hardware_requested` preference and the last frame's `traversal`. The value `hardware` means native ray queries ran, `compute` means the portable shader traced the rays, and `off` means neither path was active. Portable compute can run on the GPU. If you change graphics settings, wait for `ray_tracing.frame` to advance before comparing results. Saved scenes and renderers without this information omit the field.

In a shared standalone game built with `authoring/editor/starter`, request `{"op":"history"}` to read `diagnosis` or `{"op":"profile","sort":"ram"}` to include referenced byte counts for the active world. The standalone scope is `standalone_game`. It also accepts asset grouping, object details, queries and pagination. A scene change or checkpoint restore starts a fresh analysis window and discards the previous timing sample.

For a standalone recording, call `{"op":"profile","sample_ticks":60}` once, then poll `{"op":"profile","sort":"logic"}`. Wait for `remaining_ticks` to reach zero or disappear. A second start while a sample is running is rejected. Nothing advances while the clock is paused. Use the object's ID in a detail query for its current components and the most recent timings.

- `sample_after_tick` is the last completed tick at the start. `timed_ticks` counts actual ticks, including multiple ticks in a catch-up frame. The top-level `tick` belongs to the current memory measurement.
- `logic_ns` and `script_ns` are elapsed totals per object. Divide each by its call count for the average cost per call. `logic_peak_ns` and `script_peak_ns` report the single longest calls.
- After the interval ends, compare `sample_handler_ns` with `sample_tick_ns`. The first sums all measured graphs and scripts. The second measures full simulation ticks, including physics, commands and state hashing. Drawing and presentation run outside those ticks.
- `game_process` reports current heap usage, object count, GC cycles and Linux RSS. `sample_cpu_percent` measures the entire process on Linux for intervals of at least 100 ms, with 100% per busy core. `sample_seconds` is wall time and includes pauses.
- `play.history` returns `logic_sample` with up to three objects ranked by combined handler time. It includes `next_check` after completion. `sample_trigger` distinguishes `request` from an automatic `diagnosis`. A completed sample can include objects since removed from the scene. With `-diagnose`, `memory_sample` records the first memory warning of that visit, independently of the current frame diagnosis.

In shared Play or a shared starter game use the **play** tool for an engine timeline. These operations use the current host, without stepping the game, scanning scene objects or starting a CPU recording.

| Request | What it shows |
| --- | --- |
| `{"op":"profile","group_by":"system","sort":"worst","limit":5}` | The systems with the most elapsed time on the slowest active frame. |
| `{"op":"profile","group_by":"system","sort":"p95","query":"FixedUpdate"}` | Simulation systems ordered by their P95 per frame. |
| `{"op":"profile","group_by":"frame","sort":"work"}` | The slowest updates and draws, with the largest system in each frame. |
| `{"op":"profile","group_by":"frame","sort":"alloc"}` | Frames with the most Go allocation bytes for the process. |
| `{"op":"profile","group_by":"system","sort":"allocated"}` | Systems ranked by synchronous allocation bytes in the current window. Requires allocation tracking. |
| `{"op":"profile","sort":"allocated"}` | Objects ranked by graph and script allocation bytes. First request `{"op":"profile","sample_ticks":120}` and wait for the sample to finish. |

Read `go_runtime` under `game_process` or `studio_process` for a live host.
System and frame pages carry it at the top level. It reports the Go version,
goroutines, GOMAXPROCS, heap goal, cumulative GC assist CPU seconds, and
upper bounds for the process-wide scheduler and GC pause p99 in nanoseconds.
Empty and unbounded buckets are omitted. A Trogon runtime can also report
`locked_wakeups` with the selected mode and cumulative direct and fallback
counts. `idle_swept_spans` and `idle_freed_pages` count sweep work done
during frame slack. These totals span scene changes.

Check `go_runtime.allocation_tracking` before requesting `allocated`.
Build the host with the Trogon Go fork and `-tags=trogonruntime` to enable
it. Systems report `allocs` and `alloc_bytes`. Objects report
`handler_allocs` and `handler_alloc_bytes` over the sampled ticks.
Zero counts are omitted. These measure requested heap bytes on the executing
goroutine. Child goroutines, stack storage and allocator padding are excluded.
An enclosing system includes its handlers, so adding both totals double counts.

System sorting supports `total`, `p95`, `p99`, `peak` (maximum per-frame total) and `worst` (time in the host's slowest frame). Use `peak_call_ns` for the longest individual call. Studio and starter profiling use exact process counters by default. If `diagnosis.exact_allocs` is absent, the frame allocation counters are approximate. Frame sorting supports `latest`, `work`, `period` and `alloc`. Query by system, plugin or stage. Frame queries match the leading system and frame number. The window moves between reads, so compare `diagnosis.first_frame` and `last_frame` when paginating. Omit sample, object and baseline parameters. Pinned scene replay has no host timeline.

Studio includes the editor's engine diagnosis by default. Use `-diagnose=false` to turn off the in-memory recorder. Compare `over_budget_frames`, `frames`, `worst_frame_stage`, `worst_work_ns` and `next_check`. Frame data covers the host's recent history. Object memory describes the scene at the time of the request. A large object in that snapshot may be unrelated to an earlier spike. For standalone local diagnosis without an MCP connection, see [engine diagnostics](../../foundation/diagnostics/GUIDE.md#diagnose-a-scene-inside-a-running-game).

If `diagnosis.drop_frames` is positive, compare `largest_drop.frame` with `largest_drop.previous_frame`. Check `drop_signal` and `signal_frames` for recurring patterns. A single `largest_drop.signal` can differ from the pattern behind `next_check`. The slowest frame in the full history can be unrelated. See [simulation time loss](../../foundation/diagnostics/GUIDE.md#investigate-simulation-time-loss) for the interval definitions.

### Inspect game startup

In a shared standalone game, both `{"op":"history"}` and `{"op":"profile","limit":1}` include `startup` once a frame packet or a first presentation is available. The record always names the launch scene. The active scene and its rolling `diagnosis` can change independently.

- Check `status` if the game is running without an image. `waiting_for_view` means no view in the latest packet targets the window. Check the active camera. `waiting_for_present` means a window view exists and presentation is still pending. Both omit `first_present_ns`.
- Compare `first_present_ns` and `scene_present_ns` from the same launch. A menu can appear at `first_image` while the renderer prepares the scene behind it. The second field appears at `complete` when the renderer draws the launch scene without omissions. Changing scenes or restoring a checkpoint early ends the measurement with `interrupted`.
- Use `largest_stage` and `next_check` to investigate the first image. The timings in `project_setup_ns`, `window_setup_ns`, `app_start_ns`, `screen_prepare_ns` and `screen_submit_ns` are parts of `first_present_ns`. The optional screen timings measure CPU work preparing and submitting a startup screen. `startup_screen` is true when the window drew it before simulation.
- The residual stage `other` includes presentation waits, event delivery and any simulation before the first image. The window observes presentation on the next update. This does not measure monitor scanout.

## Build game

Use **Build game** in the Studio menu with a trusted project containing a Go game program. Choose a destination outside the project. Exports get a new directory, preserving earlier builds.

| Target | Requirements and output |
| --- | --- |
| Web | A program that builds for `GOOS=js GOARCH=wasm` without cgo. The directory contains `index.html`, `game.wasm`, the matching Go runtime, a manifest and a read-only asset mount. Serve it over HTTPS or localhost. The 3D starter needs WebGPU. |
| Android | Trogon Go, the cgo-free platform launcher, POSIX shell, Java, Android SDK build tools and platform. Set `ANDROID_HOME`. The launcher targets arm64 and Android API 29 or later. |
| iOS Simulator | Trogon Go, macOS, Xcode, the cgo-free platform launcher and an Apple silicon simulator. Produces an arm64 application bundle. |
| iOS device | Also set `APP_ID`, `IDENTITY` and `PROFILE` for the device. The default ad hoc identity is for the simulator. |

Mobile builds use the project's resolved `github.com/trogonengine/platform` module. Set `APP_ID` to a unique application ID before installing alongside other builds. Verify asset paths, touch, graphics and sound on the device. The browser mount supports reading files and directories. Use a separate persistence mechanism for browser saves. New starter games disable desktop mods by default on these targets.

For a local Web test run `python3 -m http.server 8000 --bind 127.0.0.1` inside the exported folder and visit [localhost](http://127.0.0.1:8000/).

If the game starts but the canvas stays blank, try [copy presentation](http://127.0.0.1:8000/?present=copy). The `?present=copy` option reads WebGPU frames back into a second display canvas. The game canvas retains input focus. This mode requires WebGPU and adds a GPU readback and CPU copy, so start with the default mode on hardware that displays the game directly.

**Project engine** changes `go.work` for subsequent game builds. Choose the engine version pinned in `go.mod`, a local checkout or a new copy in `engine-sdk`. Pin a version before selecting the managed option. Embedding requires a checkout outside the game and refuses an existing destination. Hidden paths and workspace files are skipped. Linked SDK files are rejected. Back up local SDK changes before switching projects.

## Desktop crash reports

**Desktop crash reports** writes `crash-report.txt` at the project root. A blank setting disables reporting. New starter games look for this file beside the executable on Linux, Windows and macOS. Existing games can adopt [the starter setup](../../cmd/newgame/template/report.go) and defer `reports.ReportPanic()` in the game entry point.

Choose a GitHub `owner/repository` or an HTTPS endpoint without credentials, a query or a fragment. After a crash, the next launch saves a local `summary.json` in the crash bundle and offers it for review. It includes the OS, architecture and up to ten source basenames and line numbers. Declining makes no request. Approving opens a GitHub issue draft or posts the summary to the endpoint. Opening a draft shares the text with GitHub. Players publish the issue themselves. Linux uses Zenity or KDialog. Without a dialog the summary stays local.

## Art and motion

Studio saves working files under the project's hidden `.author` directory. Game builds skip that directory. The terrain, mask and motion tools have their own undo history. Use **Ctrl+Z** to undo, **Ctrl+Y** or **Ctrl+Shift+Z** to redo and **Ctrl+S** to save and close. Closing an edited document offers to save it, keep editing or discard changes. Keep the source documents in version control if other artists need to edit them. Imported assets use the current asset browser folder.

- **Sculpt mesh terrain** stores an ordered list of additions and cuts in `terrain.json`. Click a surface or type a centre and three radii. On the initial block, choose the cut brush and enter `0 -2 0 1 1 6` to tunnel through it. Rotate, change cell resolution or remove the last brush. Undo and redo include changes to resolution. Saving imports the GLB. The volume is a 16 m cube. Its projected UVs can overlap on vertical faces.
- **Paint material mask** needs a selected, loaded model with UV0 in the unit square. Drag on its preview, change brush size and strength, switch to the eraser or drag horizontally with **Move light boundary**. A drag counts as one edit, including after reopening. Brush samples follow the visible mesh and skip empty space. UV interpolation stays within each triangle. Save to import a 512×512 grayscale mask and a 256×1 light ramp. Set those textures on the material manually. Each mesh has one stroke document. Instances and overlapping UVs share paint.
- **GPU effects** supports folder assignment, folder solo and mute in the preview, track locks and nested copies. Folder paths and locks are stored in the effect graph. Templates shared with other clips remain shared. Use `effects.Graph.Nest` for independent copies of another asset. The preview requires Vulkan.
- **Synthesize speech** imports a WAV generated locally by eSpeak NG. Try `[en] Welcome`. Go programs can call `bake.Speech` for PCM. Install the executable on any machine that synthesizes speech.

### Terrain layers

In a stopped 3D scene, choose **Add object → Terrain** or select one visible, unlocked terrain. Open **Terrain layers** from the inspector or command palette. These edits live on the generated terrain in the scene. **Sculpt mesh terrain** works on a separate mesh document.

Pick a brush and click the surface. One point makes a circle. Additional points extend the same stroke along a smooth curve. The orange outline shows the radius at the last point. To enter exact values, open **Control points** and type comma-separated triples of X, Z and height, such as `-12 0 80, 0 3 120, 12 0 80` for a road. Use whole metres for X, Z and radius and whole centimetres for height.

| Brush | Height and settings |
| --- | --- |
| Draw road | Leave **Road height** blank to sample the surface at each click or enter an absolute grade. |
| Draw river | Set a negative **Bed height** below the water level at zero. |
| Raise or lower | Set a signed **Height change**. For example, `-75` lowers the centre by 75 cm. |
| Paint biome | Choose grass, forest, rock, path or water. Use zero height. |
| Plant or clear | Set **Prop name** and **Spacing**. Leave the name blank to clear matching grid sites. Use zero height. |

Use **Biome mask** on any brush to cycle through the ground types. Choose **Exclude this biome** to protect that ground instead. Masks are evaluated in layer order. For example, paint a forest, then plant trees with **Only forest**. Moving the paint layer below the trees changes which sites qualify.

The planting preview marks nearby sites in green when the plugin has a mesh and orange when the asset needs one. The game draws registered props. **Site density** controls the percentage of eligible sites used by a planting or clearing stroke. Raising it fills more sites without rearranging the others. To clear every site in a brush, select **All biomes**, set spacing to 1 m and density to 100%.

Choose **Back to layers** to add a stroke or select an existing one. Later layers act on the result of earlier ones. Try **Disable layer** or **Move earlier** to compare. **Ctrl+Z** and **Ctrl+Y** undo and redo draft changes. **Cancel** discards the draft. **Apply to scene** records the whole draft as one scene edit. Save with **Ctrl+S**.

Choose **Save brush preset** to keep the current settings in your personal Studio folder. Give each preset a unique name. It remembers the radius, biome mask, next point height and any painting or planting settings. Control points and disabled state stay with the original layer. In any project, open **Terrain layers → Brush presets** and choose a name to start a fresh stroke. The scene stays unchanged until you draw and apply the draft.

**Terrain streaming** takes three distances in metres. For example, `16 96 24` uses 16 m patches, draws ground up to 96 m from the camera and keeps collision within 24 m of a focus. Choose a power of two from 2 to 128 for the patch size. Drawing can extend 32 patches and collision 8. A zero distance turns that feature off.

Use **Terrain profiles → Save current profile** to reuse those distances in another project. Choose a saved profile to preview it. It leaves your seed, roads, collision layer and strokes intact. Profiles and strokes share the draft undo history. **Apply to scene** records them together.

Road and river brushes change the ground and its collision. Existing generated routes keep their paths. See [Landscape layers](../../environment/worlds/docs/edits.md#landscape-layers) for limits and game configuration.

#### Review a terrain proposal with an MCP client

In a development build of Studio (`-tags agentapi`), aim the camera at the area to edit and open **Terrain layers → Share terrain**. Put `mcp-bridge` alongside Studio or on your path. Choose **Copy Codex config** or **Copy Claude config** and connect a trusted local client. Remove the temporary entry after the session.

`mcp-bridge -terrain DIR` exposes only the `terrain` tool. Call it with `{"op":"inspect"}` for the unsaved layers, their revision and up to 9 × 9 samples of height and biome around the camera focus, spaced 8 m apart. Supply the current revision, a name and 1 to 16 changes in total. The tool processes `edits` in order, then appends any new `layers`.

Layer numbers start at 1, as in Studio. Each `index` uses the stack left by the previous edit. A move's `to` is its final position. A replacement supplies a complete `layer` and keeps its enabled state. Use `enable`, `disable` or `delete` with just an index. For example, to bring the second layer forward and replace the first layer of the original stack, send the following proposal.

```json
{
  "op": "propose",
  "revision": "REPLACE_WITH_CURRENT_REVISION",
  "name": "Grade road after sculpting",
  "edits": [
    {"action": "move", "index": 2, "to": 1},
    {"action": "replace", "index": 2, "layer": {
      "mode": "road", "radius": 3,
      "points": [{"x": -8, "z": 0, "height_cm": 120}, {"x": 8, "z": 0, "height_cm": 120}]
    }}
  ]
}
```

To append a new layer, use `layers`. For new or replacement layers, set `mask` to a biome name to work only on that ground, or include `"exclude": true` to protect it. Planting layers accept `density` from 1 to 100 percent. An invalid proposal leaves the draft unchanged and sharing stays open for a correction.

```json
{
  "op": "propose",
  "revision": "REPLACE_WITH_CURRENT_REVISION",
  "name": "Creek crossing",
  "layers": [{
    "mode": "river",
    "radius": 3,
    "points": [
      {"x": -12, "z": 0, "height_cm": -150},
      {"x": 12, "z": 1, "height_cm": -200}
    ]
  }]
}
```

Sharing ends after one valid proposal or when you leave. Select a point to centre the view. Switch between **Preview proposal** and **Show original**. **Discard and return** keeps your earlier work. **Keep in draft** adds the proposal as one undoable draft change. Only **Apply to scene** changes the document.

### Snap mesh vertices

Frame two loaded rigid meshes in the 3D view. Select the object or group you want to move and choose **Snap mesh vertices** from the snapping menu or command palette.

1. Click an orange vertex on the selection or one of its children.
2. Click a green vertex on another object. Studio previews the translation in world space. Children keep their local transforms.
3. Choose **Apply in one undo step**, **Pick again** or **Cancel**. Esc also cancels.

Studio draws a sample of the markers on dense meshes. Clicking checks all vertices within 12 screen points, including those behind faces. For overlapping points at the same screen distance, the nearer point wins. Hidden objects, terrain, morph targets and baked motion are excluded.

### Animate a scene object

Select one unlocked object in the 3D view and run **Animate object**. The first key holds its current local position. Move along the timeline, choose **Set key** and enter a position such as `[2, 1, 0]`. Drag a square on the path to reposition its key. **Drag plane** switches between the camera plane and XZ, XY or YZ. A whole drag takes one undo step.

Press **Space** to play or pause and use the arrow keys to step. **Onion skins** shows earlier poses in blue and later poses in orange. The preview uses oriented bounds for unloaded meshes and meshes over 1024 triangles.

Use **Choose field** to add a track for an authored component property, including a custom Go field. Values use the same JSON syntax as scenes. Floating-point and vector tracks interpolate. Rotation uses spherical interpolation. Integers, switches, references, text and lists change at the key. **Easing** cycles through linear, smooth and hold. **Apply frame to object** commits all sampled fields as one scene edit. Scrubbing alone leaves the scene untouched.

Save a clip as `travel`, select another object with the same components, then choose **Animate object → Open animation** and enter `travel`. The file `animations/travel.clip` contains the field names and keys.

At a key on a floating-point, vector or rotation track, choose **Edit easing curve** to shape the next interval. Drag the orange and green handles, or start with a preset. Time goes from left to right. Progress stays within the two key values. **Apply** commits one edit. **Cancel** drops the curve changes.

Use **Ctrl+C** on a key or **Ctrl+Shift+C** on a track. Open another clip if needed, select a compatible field, move the playhead and press **Ctrl+V**. Paste aligns the first key to the playhead, converts the intervals to the destination frame rate and extends the clip if needed. Only keys at matching frames are replaced. If two pasted keys would land on the same frame, Studio keeps the destination unchanged.

Choose **Keep variation** before trying another motion. Keep up to 12 named versions in the open editor. **Compare variations** overlays the saved pose in green at the same time in seconds. **Restore this track** copies the matching field at the same frame rate. **Restore entire variation** brings back the other tracks, targets, timing and cues too. Either is one undo step. Closing the editor or opening another clip clears the variations. Use **Save a copy** to keep a take on disk.

Choose **Play once on start** or **Loop on start** to attach that clip to the selected object. Save the scene. Studio Play and starter games now sample the clip from the first simulation tick. A one-shot clip writes its last key once and releases the fields. Each object has its own clock, including when several objects use the same file. Choose **Edit attached animation** to reopen it or **Detach animation** to remove just that object's link. Both attaching and detaching support scene undo.

Turn **Ping-pong** on before attaching to play to the last frame and back to the first. A one-shot returns to its starting pose before releasing control. Looping changes direction without repeating either endpoint. The setting belongs to the scene object.

#### Animate several objects together

One clip can hold a main set of tracks and up to 63 named targets. For example, animate a gate under **Main**, then choose **Animation target → New target** and enter `lamp`. Each target has its own field tracks and cues. They share the frame rate and length. Start with a position track that both objects have, then edit each target on the appropriate object.

1. Save the clip. Open it on the gate, choose **Main** and attach it.
2. Open the same clip on the lamp. Choose **Animation target → lamp**, then **Choose field** to add the lamp's intensity. Remove the initial position track if the lamp should stay where it is. Save and reopen to attach **lamp**.
3. Give both objects the same loop and ping-pong settings for synchronized playback. Studio remembers the target on each scene object. Other scenes can reuse the file with different objects.

#### Review an unsaved animation with an MCP client

In a development build of Studio (`-tags agentapi`), open **Animate object → Share animation**. Install `mcp-bridge` alongside Studio or on your path. Use **Copy Codex config** or **Copy Claude config** to connect a trusted local client while this panel stays open. Each session has a fresh private directory. Remove the temporary client entry when you finish.

The command `mcp-bridge -animation DIR` exposes only the `animation` tool. Call it with `{"op":"inspect"}` to read the selected target's tracks, cues, timing and revision. To propose a change to a position track, copy the returned revision and use zero-based track and frame numbers.

```json
{"op":"propose","revision":"REPLACE_WITH_CURRENT_REVISION","name":"Gentle lift","keys":[{"track":0,"frame":15,"value":[0,1,0]}]}
```

A proposal can insert, replace or delete up to 256 keys on existing tracks. Use `"delete":true` without a value to remove a key. Replacing a value keeps its easing. Sharing ends when Studio receives a proposal or you leave the panel.

Review the changes and choose **Compare with current animation**. Studio checks component types and ranges before showing the new variation. Choose **Restore this track** or **Restore entire variation** to apply it. Undo restores your previous edits. Save separately to write the clip.

#### Send cues to Go gameplay

Move to a frame, open **Gameplay cues**, choose **Add cue** and name it, for example `gate_open`. Select it again to edit the frame, JSON arguments or **Also on return**. The traces list events for a single pass and a loop. Select a trace entry to inspect that pose. Scrubbing never runs game code.

In a Go rule registered after the animation plugin, declare `ReadsRes: core.Types(core.T[*entity.Player]())` on the system and read the events for the current tick. The event carries the receiving object's UUID, frame, name, optional JSON text and return direction.

```go
for _, cue := range w.MustResource[*entity.Player]().Events() {
    if cue.Name == "gate_open" {
        openGate(cue.Entity)
    }
}
```

A step that skips several frames delivers every crossed cue in order for that object. Frame zero fires on startup and once per loop. In ping-pong mode the far endpoint fires once. The return to zero ends a single pass or starts a new loop.

Keep the clip and all its target components available when the scene loads. Automatic playback cannot change parent links or replace its own animation or script file. The build checks clip files, key timing and the presence of target components. The game validates custom Go fields against its registered schemas when loading the scene.

Custom games using `project.ReadSaved` can register `entity.Plugin{}` alongside `gameplay.Plugin{}` before their game rules. The starter already includes both.

For manual playback without a scene link, import `github.com/trogonengine/trogon/actors/animation/entity`. Read and bind the clip once, then submit it before each simulation step with the absolute elapsed time.

```go
clip, err := entity.Read(files, "animations/travel.clip")
if err != nil { return err }
track, err := clip.Bind(store.Types())
if err != nil { return err }
_, err = track.Submit(playWorld, objectID, elapsed, true)
return err
```

### Motion graphics

Open **Motion graphics** to edit `motion.json`. A new composition starts with a two-second title. Press **Space** to play or pause the loop. Click or drag along the track to scrub. Drag a white marker to move a key. Occupied frames reject the move. A single undo reverses the entire drag. Use **Left** and **Right** to step frame by frame or hold **Shift** to jump between keys.

1. Select **Next layer** or add a text, box, polygon path or project PNG layer. Scroll below the playback controls for layer commands.
2. Drag in the preview to place a key. **Set a transform key** accepts X, Y, scale, rotation in degrees and opacity. Use **Change easing** at a key to select linear, smooth, ease in, ease out or hold for the interval that follows. Move a key to an empty frame or delete it. Each layer keeps at least one key.
3. Duplicate, reorder, hide or lock layers. Hidden layers are skipped in the preview and export. Change the title, text size or colour in the layer controls. Colours accept six or eight hexadecimal digits in RGB or RGBA order.
4. **Canvas settings** takes width, height, frames per second and total frames. For example, enter `1280 720 24 96` for four seconds. Existing positions stay in pixels. Move or remove any keys beyond the new end first.
5. Use **Save and export** to render to a dated `.author/render-*` folder. PNG stills and sequences retain transparency. Video needs FFmpeg with VP9 for transparent WebM or H.264 for MP4 on black. Both are silent.

#### Play a composition in a game

Select the title and set **Layer parameter** to `headline`. Go to the frame where it appears and set **Event at this frame** to `reveal`. Green marks below the timeline show events. **Next event** jumps between them. Each frame can have one event. Clear its name to remove it.

Choose **Publish for game** and enter `intro`. Studio writes `motion/intro.motion` into the project. Keep image layers in folders included in the game, such as `assets/`. **Open game composition** loads a published file by name. To update an existing file, open it before editing. **Ctrl+S** saves the private working copy in `.author/`.

Use the [motion package](../../presentation/motion) in your Go game. Load once from a project filesystem and make a player for each instance.

```go
clip, err := motion.Load(files, "motion/intro.motion")
if err != nil { return err }
title := clip.Player()
if err := title.SetText("headline", "Round two"); err != nil { return err }
board, err := title.NewSurface(renderer, "arena sign")
if err != nil { return err }
material.Textures.Emissive = board.Texture
```

Create the mesh material with that texture and a nonzero emissive colour. Between render frames, advance the player once and share it across both displays.

```go
events, err := title.Advance(elapsed)
if err != nil { return err }
for _, event := range events {
    if event.Name == "reveal" { showScore() }
}
title.Draw(hud, image.Pt(24, 32))
if err := board.Update(); err != nil { return err }
```

Use a freshly drawn HUD each frame. Destroy the mesh material before calling `board.Close()`. For HUD playback alone, omit the surface. Set `Loop` or `Paused` on the player to control playback. `Seek` skips events. `Restart` includes events at frame zero on the next advance. Named layers accept `SetVisible`, `SetTransform` and `Reset`. Text and shape layers also support `SetColor`.

## UI and character checks

**Pin UI scenario** in UI Design saves the current screen size, sample data, inputs, final focus, action list and reference PNG in `<name>.screen.scenario.json`. Try `focus=use accept wait=250` or `click=40,120`. Navigation supports next, previous, back and all four directions. **Replay UI scenario** reports pixel, focus and action differences after saving an edit. Pinning again replaces that screen's baseline. Go tests can call `uiscreen.CheckScenario` directly.

In Character view, choose an imported channel in **Body keys** and press **V** for **Review motion**. The command **Review animation loop and motion recipes** can also open the first imported channel. The review compares endpoint values and velocities. Rotations use radians. **Save loop check** stores tolerances and speech cue timing. A cue that moves by more than one authored frame, changes viseme or changes the cue count is flagged. The lowest sampled joint origin is measured against model-space Y = 0, including parent transforms. This gives a joint height estimate. Mesh contact requires a separate collision test. Anticipation and overshoot insert editable keys on continuous channels.

## Project scripts and importers

### Move an object during Play

Choose **New project → Scripted lift** and press **F5**. The platform carries two crates one metre up and back. Select **Lift** in the hierarchy to find `scripts/lift.tmod` in the Inspector. The [scene](../../authoring/editor/workspace/project/template/lift/scenes/main.scene) and [controller](../../authoring/editor/workspace/project/template/lift/scripts/lift.tmod) work in Studio Play and in the included Go program.

To add motion to your own scene, select one or more objects and choose **Add component → Entity script (.tmod)**. The same command appears under **Ctrl+Shift+P**. Choose **Create and attach** to start with a lift, or select a file from `scripts/`. The local position belongs to the selected entity. A child inherits movement from its parent, so attach the controller to the parent to move a whole assembly.

Save the scene with **Ctrl+S**. The component stores a project-relative path. Each object gets independent variables, even when several objects use the same file. Undo and **Detach script** preserve the file. Use plain filenames directly under `scripts/`. Files must be regular files of at most 16 KiB.

Open **Problems** with **Ctrl+Shift+M**. In edit mode Studio checks the linked files again about once a second. Try changing `y` to an unknown field in the lift script and saving it. Click the error to select the object, or use **Open script in editor** on the right of the row. The message shows the handler, line and column. Correct the spelling and save again to clear the error.

During the built-in Play preview, select one scripted object, click its filename in the Inspector, edit the source and choose **Reload this instance**. Matching private variables keep their current values. A failed reload preserves the previous program and position. A failed update pauses that instance. Fix the script and reload to resume it. Restart Play to load the file for every instance. Stop discards the simulation and keeps source edits on disk.

Before building the game, Studio checks the staged copies of saved scenes with a `.scene.meta` file. It resolves prefab instances and their overrides and compiles each linked script once. A missing controller, an invalid script or a scripted object without a transform stops the build. Unlinked drafts can stay in `scripts/`. The check runs no handlers, so use Play to test initialization and movement.

For the Go preview or an exported game, save the scene and start the game again. The included `game/` program uses `starter.Main()`. Choose that folder in **Project settings → Maps & startup** when building the sample. A custom Go host can use the [script plugin](../../content/mods/scripting/README.md#move-an-entity). The player loads scripts referenced by the scene when it opens.

### Record and replay placements

Open **Go placement tools** in the command search and choose **Start recording placements**. Add objects to the scene, move them and edit their components. Return to **Go placement tools → Save recorded placements**. Enter a name such as `stairs`. Studio creates `tools/placements/stairs/main.go`. **New Go tool** creates an editable row of four markers.

The recording captures the final state of new scene objects. It omits objects you deleted and changes to existing objects. Prefab members cannot be recorded individually. Links between recorded objects point to the new copies each time you run the tool. Links to existing objects keep their original IDs.

**Run only Go tools you trust.** Preview, input changes and input descriptions execute the program with your permissions. Studio builds the selected tool in a temporary folder and runs it in a separate process. The program can access your files and network. The one-second execution limit catches accidental loops.

Choose **Edit stairs** to inspect the source, then **Run and preview stairs** to review the proposed objects. Use **Stop** or **Esc** to cancel a build. **Apply** adds the objects in one undo step. Preview again if the scene or any of the tool's Go files change. The `tools/placements` folder stays out of game builds and the game startup picker.

#### Write a tool

Use a `main` package with a `main.go` entry point. Put helper functions in additional Go files in the same folder. Studio uses the Go compiler selected by `TROGON_GO` or the default Studio toolchain. The build includes the Go standard library and the placement API. It ignores project module files and test files. Keep each tool within 32 Go files and 1 MiB of source. Reserve standard output for `tool.Run` and send diagnostics to standard error.

```go
package main

import (
    "fmt"

    "github.com/trogonengine/trogon/authoring/editor/design/placement/tool"
)

func main() {
    tool.Run(func(p *tool.Builder) {
        count := p.Int("count", 6, 1, 32)
        spacing := p.Number("spacing", 1, 0.1, 5)
        label := p.Text("label", "Step")
        if p.Bool("reverse", false) {
            spacing = -spacing
        }
        for i := range count {
            step := p.Place(fmt.Sprintf("%s %d", label, i+1), float64(i)*spacing, float64(i)*0.25, 0)
            step.Components = `{"world.transform":{"scale":[1,0.25,2]}}`
        }
    })
}
```

Declare up to 64 uniquely named controls with `Int`, `Number`, `Text` and `Bool`. Numbers take a default, minimum and maximum. Edit a field under **Tool inputs** to rebuild the preview. **Reset inputs** restores the defaults.

Each run can propose up to 1,024 objects. `Place` sets a name and local position. Assign `Key` and `Components` to the returned object as needed. Use `p.Spawn(key, componentJSON)` to supply the entire component map in scene format. A field such as `{"$ref":"base"}` links to the object with the key `base`.

#### Preview from the CLI or MCP

From the SDK root, run `go run ./cmd/placement -project /path/to/project -world edit:main stairs` to print a `cmd.batch` request with `dry_run` enabled. Pass `-describe` before the tool name to list inputs and defaults or `-inputs '{"count":8,"spacing":1.5}'` to override them.

Start a connected MCP bridge with `-placements /path/to/project` to allow the client to run named Go tools from that trusted project. Call `cmd` with `op` set to `placement`, the target `world` and `placement` set to `stairs`. Use `"describe":true` to list inputs or `"inputs":{"count":8,"spacing":1.5}` to override them. The engine validates the dry run and returns a separate batch for review. Apply that batch only after reviewing it.

### Transform a selection

1. In a 3D scene, stop Play and select objects in the order you want to move them.
2. Press **Ctrl+Shift+P** and choose **Transform tools (.tmod)**. Try **Line up on X**, **Build stairs**, **Snap to grid**, **Scale objects** or **Fan out rotations**.
3. Click a parameter to change the preview. Choose **Apply in one undo step** to commit the whole selection or press **Esc** to cancel.

Choose **Copy original to tools/** to save the built-in source with its original defaults. Studio preserves existing files. Open the copy under **Project tools** and edit it in a text editor. During preview, Studio checks for changes every half second. A valid edit reloads the defaults. An error keeps the last good preview visible and blocks Apply. Reopen the preview if the selection or scene changes.

### Write a tool

Save this as `tools/rise.tmod` and choose **Refresh project tools**. The first object stays at its current height.

```go
var rise = 0.2

func move() {
    y = firstY + (index - 1) * rise
}
```

Studio calls `move` once per selected root in pick order. Selected descendants follow their parents. Coordinates are local to each parent. Top-level numeric variables become adjustable parameters and reset to their chosen values for each root.

| Values | Meaning |
|---|---|
| `x`, `y`, `z` | Local position |
| `sx`, `sy`, `sz` | Local scale |
| `yaw` | Additional rotation around local Y in degrees, starting at zero |
| `index`, `count` | One-based index and total number of roots, read-only |
| `firstX`, `firstY`, `firstZ` | First root's original position, read-only |

Studio excludes `tools/*.tmod` from game exports. Keep [gameplay scripts](../../content/mods/scripting/README.md) elsewhere, for example in `scripts/` or beside a mod's `mod.json`. See the [five tools](../../authoring/editor/examples/distribute/tools) and the [Go command example](../../authoring/editor/examples/distribute/README.md).

### Import media

With `trogon-author` on PATH, the asset linker prefers its Go readers for SVG, MP3 and FLAC. Set `TROGON_STATIC_MESHES=1` to use the helper for simple OBJ and binary FBX geometry. It triangulates polygon fans in local coordinates. Keep Blender for material, UV, skin, animation or hierarchy conversion. Use the helper directly as `trogon-author INPUT OUTPUT` with a new output file.

## Reimport a model

1. In Assets, open the model's **Import settings** and choose **Model parts**. Do this before replacing a Blender export for the first time. Choose **Use matches**, then **Import again** to store the part list in the model's `.meta` file.
2. Replace the GLB or glTF. If the recorded parts changed, baking stops until you review the new export. Reopen **Model parts**. Studio matches persistent IDs and unique names. Check unnamed and duplicate parts by hand, as an index alone cannot reveal a swap.
3. Select an incoming mesh, material or image to give it a previous identity. Assigning one that is in use swaps the matches. Review missing parts before accepting removals. **Use matches** stages the choices. **Import again** validates the model and writes the sidecar.

The review covers exported meshes, materials and images. Keep the existing character reimport tool for animation and rig references. Version the source and sidecar together.

### Go asset references

Use **Asset metadata** on a tracked asset to set an exported Go name and comma-separated tags. For a mesh or material inside a model, set **Go name** under **Model parts** and finish the import. Choose **Save and generate Go references** from **Asset metadata** to rebuild `assetrefs/assets_gen.go` for the project. Repeat after renaming or removing references.

In a starter game, import `mygame/assetrefs`. A part named `CabinDoor` gives you `assetrefs.CabinDoor().UUID()` for the mesh field. Use `assetrefs.ByTag("scenery")` to get the source asset GUIDs with that tag.

## Material response

Select one mesh and choose **Material response**. Drag across the colour strip to preview the change. Choose **Input** to cycle between a normalized value, a signal channel, an interaction and the object's graph flag. **Save response** adds the settings to the scene in one undo step. In the Inspector, choose a material and set its switch threshold to change the whole surface as well as the tint.

For example, set the input to **Signal**, channel 3 and a fade of 12 ticks. A graph that sends 3 starts the flash on the following fixed tick. Go can call `gameplay.TriggerSignal(st, id, 3)` on just that object. For a continuous effect, drive `gameplay.material_response.value` from 0 to 1 with a game rule or animation. A game running its own simulation calls `gameplay.Runner.Step` before propagation. The gameplay plugin and Studio Play already do this.

The response owns the mesh colour and material while active. Return the input to zero or call `response.Reset(mesh)` before replacing the underlying material or removing the component in a running game.

## Inspect streamed geometry

In **Project settings → Ray tracing and streaming**, enable **Geometry streaming**. Open a 3D scene and choose **Inspect geometry streaming**. Cycle **Colour by** through page, level and detail. **Freeze detail** keeps the current selection while the camera moves. **Compare original** shows ordinary meshes and clears the freeze. **Reset view** restores the normal streamed view.

Choose **Selected mesh** for a mesh override or **Folder rule** for an asset directory such as `buildings/doors`. Use `.` for the entire asset tree. A mesh override wins, followed by the closest matching folder. Use a mesh override when the runtime cannot resolve a source path.

Choose **Use ordinary meshes** to exclude the selection from streaming. Otherwise zero values use the defaults of 2048 triangles, 64 KiB pages, 1.5 pixels of error and all available detail slots. Lower the pixel error for finer detail. **Save rule** stores the rule in the project settings.

## Control particle cost

In an `effects.Look`, set `resolution` to `full`, `half`, `quarter` or `adaptive`. Set `lighting` independently to `full`, `directional`, `ambient` or `adaptive`. Both default to full. For example, smoke can use `"resolution": "half"` and `"lighting": "ambient"`. Go callers set the corresponding fields on `gfx.ParticleLook`.

Adaptive quality estimates projected sprite coverage for each view and look. At one screen of coverage it halves each dimension, and at four screens it uses quarter resolution. Adaptive lighting switches to directional at half a screen and ambient at two screens. Simulation continues at its normal rate.

Reduced resolution uses scene depth to composite billboards and GPU sprites along opaque edges. MSAA, optical blending and views without suitable depth keep full resolution. Ribbons, Gaussian splats and mesh emitters also stay full size.

## Query a rendered scene

Use the shared workspace with the updated GPU fork and build with `-tags trogon_rayquery`. Enable `HardwareRayQueries` in the renderer configuration and set `frame.Environment.RayTracing = true`. After rendering, check `renderer.RayPipelineActive()`. This requires a live native triangle scene and support for a dedicated Vulkan or DXR pipeline.

Call from the render thread between frames. A batch waits for GPU completion. Group picks together and avoid calling once per pixel.

```go
hits, err := renderer.TraceRays([]gfx.TraceRay{
    {Origin: mgl32.Vec3{0, 1, 0}, Direction: mgl32.Vec3{0, 0, -1}, Max: 100},
})
if err != nil { return err }
if hits[0].Hit {
    picked := frame.Instances[hits[0].Instance]
    fmt.Println(picked.Mesh, hits[0].Primitive, hits[0].T)
}
```

Each hit identifies the original frame instance and a triangle within its ray geometry. The point is `Origin + T * Direction`. Directions must be nonzero and all values finite, with `0 <= Min < Max`. A miss has `Hit == false` and `Instance == -1`. Without an active pipeline the call returns `gfx.ErrUnsupported`. Normal rendering keeps its existing inline, compute and raster paths.

## Runtime surfaces and devices

[Projection](../../graphics/render/resources/virtualtexture/projection.go) stores sRGB and the highest covered world Y in an XZ square. Submit triangles with a shading callback. Use `p.Read` as a virtual texture source with `Tile * Pages` equal to the projection resolution. Pass `p.Sample` to [terrain.BlendProjected](../../environment/worlds/terrain/layers.go) to blend a prop near that surface. The [integration test](../../projected_surface_test.go) shows a writer and a receiver. This implementation rasterizes on the CPU. Rebuild resident pages and resample affected props after changing writers.

`window.Plugin.Pen()` returns the latest stylus pressure, position, tilt, twist and button state where the backend supplies pen events. `window.Power()` reads Windows system power, macOS pmset or Linux/Android power supply files where accessible. Check `Known` and treat percentage −1 as unavailable. Poll outside the frame loop.

## Verification scope

Automated tests exercise the new authoring packages, Studio file creation and import, agent navigation, consent, SDK switching, UI replay, asset conversion and export staging. The Android staging test substitutes a local script. Native builds, store signing, physical pens, battery hardware and live crash submissions require separate validation. In headless Chromium on Mesa, the default WebGPU surface rendered the scene but appeared blank in page screenshots. With `?present=copy`, the packaged 3D starter displayed the scene and responded to keyboard movement after a resize. This test used software rendering. Validate presentation and performance on the target hardware.
