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
| [`cmd/mcp-bridge`](cmd/mcp-bridge) | Connects an MCP client to that API |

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

To plan a game before running the host, use `go run ./agents/cmd/mcp-bridge -sdk-only` from the engine workspace. This mode exposes only `help`, ignores credential and socket settings, and never touches a running project. In a connected bridge, a temporary outage can produce a `provisional` list. A refused session gets no tools.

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
go run github.com/trogonengine/trogon/agents/cmd/mcp-bridge@latest -socket /path/agent.sock -agent builder -token-file /path/builder.token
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

## Check the sound of a game

Two methods give an agent facts about sound.

- `audio.listen` runs a scenario with its sound rendered offline. It reports for each game event whether it was heard, how late, or why not. Start with `event_verdicts`, then narrow with `from` and `to` in ticks. `rows` caps the lists and `buckets` sets the length of the timeline.
- `audio.clip` measures a WAV or Ogg Vorbis file of the asset root. It needs the `files` scope.

A project serves `audio.listen` by setting `headless.Options.ListenScenario` to a function that runs a scenario into a `mixer.Recorder`. Every headless host serves `audio.clip` when it has `-agent-asset-root`. Try both with the example game.

```sh
go run -tags agentapi ./examples/platforms host -agent-lite -agent-socket /run/user/$UID/ears.sock -token-file tokens.json -agent-asset-root mixer/testdata
```

Through the bridge, call `tools/call` with one of these requests.

```json
{"name":"audio","arguments":{"op":"listen","name":"arrivals","from":80,"to":120}}
```

```json
{"name":"audio","arguments":{"op":"clip","path":"tone.ogg"}}
```

[The mixer guide](../mixer/GETTING_STARTED.md#check-sound-without-hearing-it) explains the fields and their limits.

## See which files changed

A host with `-agent-asset-root` records every file that is added, edited or deleted there, whoever does it. Both methods need the `files` scope.

- `files.changes` lists what is different since a cursor, one row per file. Without a cursor it starts at the launch of the engine. Pass `next_cursor` to the next call. With `wait_ms`, up to 30000, the call waits for the next change.
- `files.history` lists every change with its time, newest first. `under` narrows it to a file or folder.

```json
{"name":"files","arguments":{"op":"changes","under":"scenes","wait_ms":10000}}
```

```json
{"name":"files","arguments":{"op":"history","under":"scenes/room1.scene"}}
```

The history holds the last 10,000 changes in memory and ends with the engine. It has no file contents: use Git to read or restore an older version. It does not say who made a change. A renamed file is deleted under its old path and added under the new one. Hidden files, editor backups and symbolic links are left out. If `missed` is true, older changes were dropped, so look at the files themselves.

An agent that changed or saw changed files then calls `assets.reload` or `scene.reload`.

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

Trogon is before 1.0, so a release can change an API or a file format in place. The engine modules share one [version](../VERSION) and tag. See the [release policy](https://trogonengine.github.io/docs/trogon/versions/).

No license has been chosen for this module yet.
