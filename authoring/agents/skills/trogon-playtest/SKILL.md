---
name: trogon-playtest
description: Test Trogon games headlessly, reproduce a stuck player or divergent replay, write Studio regression scenarios, and diagnose Trogon frame time, allocations, stalls or crashes. Use for gameplay QA, performance comparisons and profiling.
---

# Trogon playtesting

Identify the execution path before choosing a test. Set `GAME` to the absolute project root, `SDK` to its selected SDK checkout and `GO` to the Go executable. In the shared tree use the absolute `forks/trogon-go/trogon/go` wrapper. For frame budgets, memory, profiles and crash evidence read [references/profiling.md](references/profiling.md).

## Choose the runner

| Target | Evidence |
| --- | --- |
| Go rules in a generated game | Inspect `game/game_test.go` and `game/testdata/plays`. Run the starter checks below or the project's own route tests. |
| Saved Studio level | Run Studio's `-playtest` or `-regressions`. This uses built-in movement, primitive collisions, graphs and linked scripts. It skips custom Go rules, rendering and external terrain/collision assets. |
| Authored gameplay graph | Use `authoring/editor/cmd/logic test` and `run -trace`. The reference is `authoring/editor/docs/gameplay.md`. |
| Running game with custom actions | Use its `agentapi` integration, inspect `play.look` and execute a short route. See `authoring/agents/GUIDE.md` for recording and `authoring/agents/plays` for replay. |
| Project-specific corpus, seeded exploration or mutation | Implement `playtest.Suite` with the game's parser and simulator. Use `testing/playtest/GUIDE.md` and `examples/playtest/cave`. Check returned errors, each `Case.Failure` and separate fault status. |

For a generated game verify the route, repeatability and saved plays. Check that the expected tests actually ran.

```sh
"$GO" -C "$GAME" test -count=1 -v -run '^Test(RouteWins|RouteRepeats|Plays)$' ./game
```

## Reproduce on a saved scene

Replace the scene and choose `2d` or `3d`. Set `OUT` to a fresh temporary directory. From the SDK build a reusable CLI for repeated runs.

```sh
OUT=$(mktemp -d)
"$GO" -C "$SDK" build -o "$OUT/studio" ./authoring/editor/cmd/studio
"$OUT/studio" -project "$GAME" -scene scenes/level.scene -playtest 3d -playtest-ticks 1200 > "$OUT/report.json"
```

Read stdout JSON even on failure. Inspect `error`, `failures`, `findings`, `inputs`, `source` and `unstable`. Separate confirmed failures from review items such as falls or unreached goals within the seed budget. A scene without a built-in player can receive only idle checks. The search budget is per seed. Preserve the first failing step, tick, inputs and relevant state.

For a fixed scenario, use supported action and check names from `trogon_inspect` or the project's existing plans. This short idle plan checks continuity.

```json
{"steps":[{"action":"idle","ticks":60,"expect":"running"}],"repeat":2}
```

Save the plan to `$OUT/plan.json`. Run the same Studio command replacing `-playtest-ticks 1200` with `-playtest-scenario "$OUT/plan.json"`. Repeats continue in the same simulation. Add named JSON-pointer checks for meaningful player outcomes. See `docs/guides/studio-tools.md` for supported operations and limits.

## Keep a regression

- For Studio use `-playtest-save-failure` on a failing plan or `-playtest-record` on a passing one to keep per-tick hashes. Record without budgets. These create files under `tests/play/`. Replay via `"$OUT/studio" -project "$GAME" -scene scenes/level.scene -regressions` and verify the expected file appears. Keep these separate from `game/testdata/plays`.
- For a Go rule, drive identical inputs into fresh apps using `core.ManualDriver`. Compare the first divergent `StateHash` and also assert the expected outcome. Check seed, stable iteration, wall time, untracked plugin data, pending commands and checkpoint restoration. Reduce to the shortest reproducer and confirm the fix on that case and the wider route.
- Preserve output from other runs. Only re-record an invalidated engine fixture after confirming the intentional change under this checkout's `AGENTS.md`. Report what the test actually exercised and what still needs a window, hardware or a live player.
