# Get started with Trogon Agents

Let Codex or Claude Code propose scene edits, explain playtest failures and suggest tests. A person reviews each proposal, and every applied change can be undone.

[Documentation](https://trogonengine.github.io/docs/agents/) · [All modules](https://trogonengine.github.io/docs/modules/) · [Changelog](https://trogonengine.github.io/docs/changelogs/agents/)

## Install

```sh
go get github.com/trogonengine/trogon@latest
```

Needs Go 1.27 or later.

## Packages

| Package | What it does |
| --- | --- |
| [`proposal`](proposal) | Sends a scoped request through the Codex or Claude Code CLI and turns the answer into alternatives to review. Each CLI handles its own credentials. |
| [`review`](review) | Lets several authors propose edits to one scene. A stale proposal is refused until it is compared again. Undo works per author, and every step goes to an audit trail. |
| [`graphedit`](graphedit) | Compares an edit to a procedural graph across fixed seeds before you approve it |
| [`agentapi`](agentapi) | The API that a running engine or editor serves on a local socket. Needs `-tags agentapi`. |
| [`attach`](attach) | Lets agents play a game you are developing, in its window or without one. Needs `-tags agentapi`. |
| [`plays`](plays) | Plays the runs that agents saved again, in a test. |
| [`cmd/mcp-bridge`](cmd/mcp-bridge) | Connects an MCP client to that API |

## Playtest a saved Studio scene

From the engine checkout, give the agent a project directory and one saved scene. For a platformer, run the following command.

```sh
go run ./authoring/editor/cmd/studio -project /path/to/game -scene scenes/main.scene -playtest 2d > report.json
```

Choose `-playtest 3d` for a walking character. [Studio's local playtester](../../docs/guides/studio-tools.md#agent-playtest) reports failures, replay inputs, script locations and routes to review. It needs no provider or running editor. For a game that implements its own controls in Go, use `attach` and the [play methods](docs/agent-api.md) on the running game.

### External playtesting over MCP

The Studio binary doubles as a playtest server. Codex, Claude Code or another MCP client starts it over stdio, so it works with the editor window closed. In **Play → Agent playtest**, choose your client under **External MCP access** to copy its registration command or configuration. See the [local and SSH setup](../../docs/guides/studio-tools.md#external-mcp-access).

Ask the client to inspect the scene, try controls and adapt to observations. Have it call `trogon_publish` to make its report available in Studio. For a running Studio scene, use **MCP → Share this Play session** in a development build. The [live connection](../../docs/guides/studio-tools.md#live-runtime) uses the same bridge as a standalone game.

## Discover features from MCP

The bridge advertises feature discovery in the initialization response, the `help` tool and `help.guide`. Call `help` with these arguments.

| Goal | Arguments |
| --- | --- |
| See session tools, scene recipes, components and SDK topics | `{"op":"features"}` |
| List scene edits the bridge can preview | `{"op":"features","kind":"recipe"}` |
| Find sunlight through fog | `{"op":"features","query":"god rays"}` |
| Find physical water motion | `{"op":"features","query":"buoyancy","kind":"sdk"}` |
| Check the registered light fields and ranges | `{"op":"features","kind":"component","query":"light"}` |
| Get a dry-run example for creating an entity | `{"op":"features","kind":"tool","query":"spawn"}` |
| Browse the SDK in small pages | `{"op":"features","kind":"sdk","limit":5,"offset":0}` |

Follow `next_offset` with the same query and kind. Pages default to eight matches and can include up to twenty. A live search refreshes the host guide. When the host offers `schema.components`, the bridge consults it for component searches and to decide which recipes to show in the tool list, guide and search results. It treats schema text as data. Project fields and available operations can change between sessions.

- **tool** entries describe operations on the connected host. Check the actual world and scope before use. Replace placeholders and generate a fresh UUID for each new entity.
- **component** entries show registered names and field schemas, including bounds, units and persistence where provided.
- **recipe** entries include an example tool call. The host must offer `cmd.batch` and the required authored component fields. The sun and fog recipe also needs `entity.find`.
- **sdk** entries are implementation recipes from the bridge build. The `go_doc` command looks up the local Go symbol. Use the project checkout to confirm the installed API. An SDK entry alone grants no editor or runtime operation.

To plan a game before running the host, use `go run ./authoring/agents/cmd/mcp-bridge -sdk-only` from the engine workspace. This mode exposes only `help`, ignores credential and socket settings, and never touches a running project. In a connected bridge, a temporary outage can produce a `provisional` list. A refused session gets no tools.

### Preview a lighting edit

Use `world` with `{"op":"list"}` to choose an existing world. Replace `edit:lighting` in the example with that world. Send one of these requests to MCP `tools/call`.

```json
{"name":"cmd","arguments":{"op":"preview","world":"edit:lighting","recipe":"god-rays"}}
```

```json
{"name":"cmd","arguments":{"op":"preview","world":"edit:lighting","recipe":"warm-lamp","position":[3,2.8,-1]}}
```

```json
{"name":"cmd","arguments":{"op":"preview","world":"edit:lighting","recipe":"palm-uplight","position":[1,0.12,-4]}}
```

- **God rays** use a shadow-casting sun and volumetric fog. The bridge creates missing entities and preserves existing transforms, colours, positive density and nonzero shaft strengths. It stops if there are duplicate suns or fog volumes. Look towards the light through gaps between objects to see shafts. Use a host built with the updated `gfx.fog` schema and scene renderer.
- **Local lights** add a light source at a world position in metres, with Y pointing up. Place the warm point light inside a fixture or the green spotlight beside a tree. Each new preview proposes a new light. Neither recipe adds geometry.

The bridge asks the engine to dry-run the batch. Review `preview.diff`, then send the returned `apply` object unchanged to `tools/call` if you want the edit. The request includes its own retry key and checks the revisions of existing entities. Preview again if the scene changes. An `unchanged` result needs no action. If the host offers `viewport.capture`, use it after applying to check the result.

## Connect an agent

The API is left out of normal builds. Build the host with `-tags agentapi`, then point an MCP client at the bridge:

```sh
go run github.com/trogonengine/trogon/authoring/agents/cmd/mcp-bridge@latest -socket /path/agent.sock -agent builder -token-file /path/builder.token
```

When working from a checkout, run `go run ./cmd/mcp-bridge` from the agents module with the same flags. The `@latest` command uses a published module and skips local changes.

The bridge reads the engine’s `help.guide` on each `tools/list`. The host filters operations by session scope and read-only mode. It checks the actual target on every call. When the engine is offline the bridge offers a provisional list. A rejected token gets no tools.

The bridge rechecks unfamiliar operations before rejecting them. When a tool call reveals a catalog change, the bridge sends `notifications/tools/list_changed` so the client can request a fresh list. It does no background polling. After an engine or permission change, call `help` with `{"op":"guide"}` to check immediately. Refresh the tool list manually if the client ignores notifications.

Start with the `help` tool and `{"op":"guide"}` to see your scopes and limits. If you have read access, call `world` with `{"op":"list"}` to find targets. Each operation lists its arguments in parentheses. A `?` marks optional fields. The bridge forwards new operations advertised by the engine even before a bridge build includes their typed argument hints.

The token stays in its file and never appears on the command line. With the API an agent can:

- find entities by name, component or bounds, and [select them](docs/agent-api.md) by UUID, pixel or rectangle
- see what the person selected, then move, rotate or scale its own selection as one undo step
- read frame statistics and the last hitch
- reload scenes and assets that changed on disk, but never over unsaved changes
- run `sim.farm` as a job that it polls and cancels

In the host, `Plugin.Presence` says what to highlight and `Plugin.Pause` stops a session. The [method reference](docs/agent-api.md) is generated from the code.

## Let an agent play your game

An agent can play the real game through its own controls: it reads what a player sees as JSON, holds and taps actions by name, and asks for a picture when that is not enough. A game made with `cmd/newgame` is ready for this. Run it with a window to watch, or add `-no-window` to run only the rules, as fast as they go.

```sh
go run -tags agentapi . -agent /tmp/mygame
```

For an existing game, keep it running and use its current `-agent` directory. The same workflow works with the Studio starter templates built with `go run -tags agentapi ./game -agent /tmp/mygame`. Register the bridge from the engine checkout to give the client the `play` tool. It offers `look`, `do`, `release` and three operations for games that implement checkpoints (`mark`, `back` and `try`).

```sh
go build -o ./bin/mcp-bridge ./authoring/agents/cmd/mcp-bridge
codex mcp add trogon-live -- "$PWD/bin/mcp-bridge" -attach /tmp/mygame
claude mcp add --transport stdio trogon-live -- "$PWD/bin/mcp-bridge" -attach /tmp/mygame
```

Studio and starter games can register for local discovery. Use `-attach auto -client codex` or `-attach auto -client claude` on the bridge. Ask the client to call `play` with `{"op":"runtimes"}`, select a `runtime_id` using `op: select` and call `history` for recent actions and performance. See [client permissions, live edits and screenshot comparisons](../../docs/guides/studio-tools.md#discovery-permissions-and-diagnostics). For temporary credentials and a local transport test with both installed clients, run `xvfb-run -a python3 authoring/agents/cmd/mcp-bridge/testdata/client_smoke.py /path/to/trogon-tools` on Linux. That directory must contain the bridge, the FirstPerson project and its agent-enabled `first-person-live` binary. The test uses the Codex app-server and a local model fixture for Claude Code.

For a general engine host configured with the full catalog, including saved runs on games that support them, give your agent this MCP server.

```sh
go run github.com/trogonengine/trogon/authoring/agents/cmd/mcp-bridge@latest -socket /tmp/mygame/agent.sock -agent player -token-file /tmp/mygame/tokens.json
```

General attach hosts keep their token across restarts. Studio and starter profiles receive fresh credentials when sharing starts. The bridge reads them when it connects.

- `play.look` says what the game is about, which actions it has, its state and what happened since the last call. `"picture": true` adds a PNG, or `no_picture` says why it is missing.
- `play.do` plays steps. Each holds or taps actions for exact ticks, or until a value of the state meets a test. `stop` names events that end the call at once. If the answer has `no_picture`, the steps were played all the same: do not send them again.
- `play.mark` keeps the state and `play.back` returns to it, to try something risky again. Going back plays one tick that lets go of what was held at the mark.
- `play.try` plays up to 32 plans from the same place, says how each ended and comes back.
- `play.save` writes the run as a test into the project. What `play.back` took back is not in it.
- `play.release` gives the controls back. The end of the session does too. Until then the game waits, so `sim.step` and `sim.run_until` in a workspace of the same host answer `busy`, and so do other agents' `sim.inject_input`, `sim.reset` and `sim.restore` of a world that runs with the game.

```json
{"name":"play","arguments":{"op":"do","steps":[{"hold":["move.right"],"ticks":600,"until":{"at":"/player/x","op":"ge","value":3.5}},{"tap":["use"]}],"stop":["damage"]}}
```

A step can also use `move` and `look` for the sticks of a controller, `turn` for the mouse, `point` with the action `mouse.left` for a click, `scroll` and `text`, and `away` for a moment behind another window. `film: 10` gives one picture with a moment every 10 ticks, so that the agent can judge a movement. `see: ["/player/hp"]` limits the answer to parts of the state.

An agent can also look for better numbers. Offer them as `Knobs`, and a step sets them with `tune`. This asks how long the way takes at three speeds:

```json
{"name":"play","arguments":{"op":"try","see":["/won"],"plans":[
  {"steps":[{"tune":{"speed":3},"hold":["move.right"],"ticks":600,"until":{"at":"/player/x","op":"ge","value":3.5}}]},
  {"steps":[{"tune":{"speed":4},"hold":["move.right"],"ticks":600,"until":{"at":"/player/x","op":"ge","value":3.5}}]},
  {"steps":[{"tune":{"speed":6},"hold":["move.right"],"ticks":600,"until":{"at":"/player/x","op":"ge","value":3.5}}]}]}}
```

It changes the running game only. The agent, or you, then writes the best value into the project.

A saved run is a list of steps and what must be true at the end. A step with `until` still waits for its place, so the run survives small changes such as another walking speed. The test needs no agent and no build tag. A game made with `cmd/newgame` plays all runs in `game/testdata/plays` with `go test ./game`. In your own game, use [`authoring/agents/plays`](plays):

```go
run, err := plays.Load("testdata/plays/win.json")
// app is your game without a window, after app.Start().
err = run.Play(app)
```

Only a run from the start of the game can be saved, and only if no person pressed anything. How a person moved the mouse to look around is part of the run; where the pointer was is not. Set `Plays` in `attach.Config` to the folder for it.

While an agent plays, the game waits between its calls and ignores the keyboard, mouse and controllers of the person. One agent plays at a time, and others may look.

To offer your own game, set an `agent.Playable` as a resource of the App and add the plugin of [`attach`](attach).

```go
app.SetResource(&agent.Playable{
	About:    "Walk to every beacon to light it. x and z are metres.",
	Controls: g.Controls,            // the game's core.ActionMap
	See:      func() any { return g.see() }, // what a player can know, as JSON, zeros too
	Events:   &g.log,                // g.log.Add(tick, "hit", "wall")
	Mark:     g.mark,                // optional: save the state, return how to restore it
	Knobs: []agent.PlayKnob{{Name: "speed", About: "metres per second", Min: 1, Max: 9, // optional
		Get: func() float64 { return g.speed }, Set: func(v float64) { g.speed = v }}},
})
```

Let `See` tell only what the player can see, or the agent plays a different game from yours. A release built without the tag has none of the server in it, and `-agent` then says so.

## Check the sound of a game

Two methods give an agent facts about sound.

- `audio.listen` runs a scenario with its sound rendered offline. It reports for each game event whether it was heard, how late, or why not. Start with `event_verdicts`, then narrow with `from` and `to` in ticks. `rows` caps the lists and `buckets` sets the length of the timeline.
- `audio.clip` measures a WAV or Ogg Vorbis file of the asset root. It needs the `files` scope.

A project serves `audio.listen` by setting `headless.Options.ListenScenario` to a function that runs a scenario into a `mixer.Recorder`. Every headless host serves `audio.clip` when it has `-agent-asset-root`. Try both with the example game.

```sh
go run -tags agentapi ./examples/platforms host -agent-lite -agent-socket /run/user/$UID/ears.sock -token-file tokens.json -agent-asset-root audio/mixer/testdata
```

Through the bridge, call `tools/call` with one of these requests.

```json
{"name":"audio","arguments":{"op":"listen","name":"arrivals","from":80,"to":120}}
```

```json
{"name":"audio","arguments":{"op":"clip","path":"tone.ogg"}}
```

[The mixer guide](../../audio/mixer/GUIDE.md#check-sound-without-hearing-it) explains the fields and their limits.

## See which files changed, and roll them back

A host with `-agent-asset-root` records every file that is added, edited or deleted there, whoever does it. The methods need the `files` scope.

- `files.changes` lists what is different since a cursor, one row per file. Without a cursor it starts at the launch of the engine. Pass `next_cursor` to the next call. With `wait_ms`, up to 30000, the call waits for the next change.
- `files.history` lists every change with its time and `version`, newest first. `under` narrows it to a file or folder.
- `files.read` shows a text file as it was at a version.
- `files.restore` rolls a file, a folder or everything back to a version. With `before` it goes to the state just before that change, which undoes the change and all later ones there.

Without more options the history is kept in memory and has no contents. For rollback, give the host a folder to keep older versions in.

```sh
go run -tags agentapi ./cmd/headless -agent-lite -agent-socket /run/user/$UID/trogon.sock -token-file tokens.json -agent-asset-root ../mygame -agent-file-history ../mygame/.trogon/history
```

Look at the plan first, then restore.

```json
{"name":"files","arguments":{"op":"history","under":"scenes/room1.scene"}}
```

```json
{"name":"files","arguments":{"op":"restore","under":"scenes/room1.scene","version":"k3v9x2m4q7ab.12","before":true,"dry_run":true}}
```

A restore is recorded like any other change. Its answer has an `undo` version, and restoring that brings the files back to how they were. It refuses to start if an older version is missing or damaged, or if the current contents could not be kept. A file comes back with the `.meta` file that holds its ID. Loaded assets and open scenes do not follow by themselves: call `assets.reload` or `scene.reload`.

The history folder starts as a copy of the watched files and grows with each change.

- It keeps the last 10,000 changes and up to 4 GiB, and drops the oldest first. If `missed` is true, changes were dropped, so look at the files themselves.
- Files over 256 MiB are recorded without contents.
- It survives a restart. What changed while no engine ran is recorded at the next start as one change per file.
- One engine can use it at a time, for one asset root. Inside the asset root it needs a hidden folder. It leaves itself out of Git.

Two saves within milliseconds can count as one. The history does not say who made a change. A renamed file is deleted under its old path and added under the new one. Hidden files, editor backups and symbolic links are left out. It is a safety net beside Git, not a replacement.

## Session cleanup

The MCP bridge manages its own session. On normal exit it sends `session.close` to cancel jobs, release leases and schedule workspace deletion. After a broken connection the bridge opens a fresh session on the next call. Check the world state before retrying a write.

Direct API clients should call `session.close` when finished. After a dropped connection they have 60 seconds to call `session.resume` with their single-use resume token.

A workspace expires after two hours without a call naming it. The next maintenance sweep discards idle workspaces together. Each session keeps at most `MaxWorkspaces` recent expiry notices. Explicitly discard a fork with `workspace.discard` when you no longer need it.

## Test

```sh
GOWORK=off CGO_ENABLED=0 go test -short ./...
GOWORK=off CGO_ENABLED=0 go test -tags agentapi -short ./...
```

## Releases and license

Trogon is before 1.0, so a release can change an API or a file format in place. The engine modules share one [version](../../VERSION) and tag. See the [release policy](https://trogonengine.github.io/docs/trogon/versions/).

[GPL v3](../../LICENSE).
