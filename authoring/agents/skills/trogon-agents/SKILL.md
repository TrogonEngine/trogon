---
name: trogon-agents
description: Connect Codex or another MCP client to Trogon Studio, a running game or an agentapi host. Use to inspect and play a Trogon game, capture a view, try routes, save agent runs, expose custom game controls or preview and apply authorized scene edits.
---

# Trogon agent sessions

Check which Trogon tools are actually available. Identify the requested project, scene and session before acting. Use existing connections when possible. For local stdio commands set `SDK` to the engine checkout, `GAME` to the game root and `GO` to the selected executable. In the shared workspace use `forks/trogon-go/trogon/go` by absolute path.

## Choose the interface

| Need | Server and first call |
| --- | --- |
| Search Go features offline | From the SDK run `"$GO" run ./authoring/agents/cmd/mcp-bridge -sdk-only`. Only `help` is available. Try `{"op":"features","query":"fog"}`. |
| Test a saved scene from spawn | `"$GO" -C "$SDK" run ./authoring/editor/cmd/studio -project "$GAME" -scene scenes/level.scene -mcp 3d`. Substitute the scene and mode. Call `trogon_inspect`. |
| Drive actual Go rules or a shared Studio preview | Use `mcp-bridge -attach DIR`. Call `play` with `{"op":"look"}`. See [references/live.md](references/live.md) for launching, controls and regression capture. |
| Query or edit worlds, run simulations, inspect assets | Use a scoped general host and the bridge. Read [references/worlds.md](references/worlds.md) for discovery, transactions and verification. |

These are different catalogs. An attached player may expose only `play`. A saved scene may expose only idle as an action when player movement is implemented in Go. Switch to the real game when verifying its custom controls.

## Use a saved scene

`trogon_step` advances the private interactive attempt. Start with a short supported action and inspect the result. `trogon_reset` reloads saved data and clears that attempt. `trogon_scenario` and `trogon_explore` start from spawn independently. `trogon_batch` compares up to four independent plans. Use `trogon_regressions` for saved tests. Read `trogon_report` before using `trogon_publish` to replace the latest report in Studio's per-user cache when requested. This leaves the project unchanged.

## Local fallback without a registered client

Use [scripts/session.py](scripts/session.py) with a trusted server command as arguments. The script starts the server, performs MCP initialization, prints tool names and keeps one session across input lines. For example, run from the skill directory in an interactive terminal.

```sh
python3 scripts/session.py "$GO" -C "$SDK" run ./authoring/editor/cmd/studio -project "$GAME" -scene scenes/level.scene -mcp 3d
```

Send one line at a time. Use `list` to refresh, `schema trogon_step` to inspect a tool, then JSON `tools/call` parameters such as these when the listed actions permit them.

```jsonl
{"name":"trogon_inspect","arguments":{}}
{"name":"trogon_scenario","arguments":{"steps":[{"action":"idle","ticks":12,"expect":"running"}]}}
```

Pass `--pictures DIR` before the executable to keep PNG captures in an existing folder. End with `quit` or EOF. Release any live controls first. The script stops on RPC or tool errors. Inspect state on reconnection before repeating input or writes. Keep credentials in the host's private files, and leave persistent client registration unchanged unless requested.
