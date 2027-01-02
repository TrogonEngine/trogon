# Playing the running game

For an existing share use its private directory. For a new local test, keep the Unix socket path short. Use the same absolute `SESSION` path in both processes. This example is for a game generated with `cmd/newgame`.

```sh
SESSION=$(mktemp -d)
"$GO" -C "$GAME" run -tags agentapi . -agent "$SESSION" -no-window
```

Start the bridge as the MCP server, for example through the skill's terminal helper.

```sh
python3 scripts/session.py "$GO" -C "$SDK" run ./authoring/agents/cmd/mcp-bridge -attach "$SESSION"
```

Omit `-no-window` for pictures on a desktop. Studio starter projects often use `./game` as main and different flags. Check the program before launching. For Studio, build `./authoring/editor/cmd/studio` with `-tags agentapi` and `./authoring/agents/cmd/mcp-bridge` as a sibling `mcp-bridge` executable. In built-in Play use **MCP → Share this Play session**. A custom preview program needs its own integration. When using discovery, `-attach auto -client codex` lists shared runtimes via `play` operation `runtimes`. Select the intended `runtime_id` using `select`. Respect the granted client profile.

## Interact

1. Send `{"name":"play","arguments":{"op":"look"}}`. Read `about`, `actions`, tick rate, current state and events. For Studio use `state.tick` for the preview tick. Request `picture:true` when pixels matter.
2. Only take control when the task calls for playing. Input can suspend human controls. Use bounded steps, for example `{"name":"play","arguments":{"op":"do","steps":[{"hold":["move.right"],"ticks":12}],"see":["/player/x"]}}` if that action and pointer exist. Use `tap` for an edge, `until` for a condition and `stop` for a meaningful event. Check `ran`, held controls, events and state. A missing picture can accompany successful movement. Retry only the image via `look`.
3. If available, use `mark` before a risky step, `back` with its returned ID to restore, or `try` for up to 32 plans from one state. Restore includes a neutral tick. Play the selected plan with `do`. A `scenario` on a live game starts at its current position and leaves it at the endpoint. A live `edit` affects the running copy.
4. For an authorized regression on a host advertising `play.save`, start from spawn with no human input. Save with a concrete expectation, e.g. `{"op":"save","name":"win","expect":[{"at":"/won","op":"eq","value":true}]}`. The restricted attach catalog can omit this operation. The generated game runs `game/testdata/plays` with `"$GO" -C "$GAME" test -count=1 ./game` without the development tag.
5. Send `{"name":"play","arguments":{"op":"release"}}` whenever done driving. End only processes you started for this test. Report the exact route, outcome, and any state left changed.

## Expose a custom game

Use `cmd/newgame/template/game/agents.go` and `cmd/newgame/template/main.go`. Provide `*agent.Playable` from `foundation/core/contracts/agent` with the game's action map, player-visible `See` data including meaningful zeros, and events. Include all private simulation state in optional checkpoint hooks. Register `authoring/agents/attach.New` with the chosen directory and optional `Plays`. Test both tagged development and untagged shipping builds. Consult `authoring/agents/GUIDE.md` and `authoring/editor/starter/README.md` for checkpoint lifetimes.
