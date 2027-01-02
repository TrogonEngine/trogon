# Trogon product plan

**Let a model propose the change. Make the game demonstrate what changed.**

A level designer wants players to walk up stairs without opening a shortcut. A plausible change to the character controller can break the puzzle. Trogon's editor lets that designer test the limit, inspect the route that broke, compare a suggested edit against the original and keep one undoable change.

The first audience is a small team building systemic 3D games with an AI coding assistant. The first product measure is time from a failed playtest to a verified fix. Count a fix only when the failed goal passes and the protected goals still hold. Track regressions and cost alongside speed.

## What the editor puts first

The agent workspace opens beside the 3D view and inspector. The top bar holds a scene goal. The left dock selects a CLI and runs local tests. The lower dock shows the event log, measured results and changes. A projected label identifies the selected mesh when space allows. The inspector describes the scope of an edit. Both providers use the same structured proposal and approval path. Only one job runs at a time. The editor presents actual task events and never simulates additional agents.

## What works locally

| Question | What the editor does | How to verify |
| --- | --- | --- |
| Did my level change break a route? | Run the scenario folder with the open level and unsaved rooms. Focus the first failure. | Skip the final interaction in a copy of the slice scenario. The pumps fail at step 32, tick 729. |
| Which values satisfy my rules? | Test 20–55 cm in both directions from checkpoints. Check hashes every tick. Select a height to inspect three outcomes. | The unedited level passes at 29–38 cm. The 39 cm side approach climbs the ledge. |
| Can a model explain this? | Send one result to Codex or Claude Code on request. Keep the measured result and the analysis separate. | Copy evidence to inspect the same data. Reject oversized or empty answers. |
| Could a scene change help? | Send one name and transform plus a prompt. Optionally attach the selected result. Preview one of up to three alternatives. | Inspect the actual field differences. Toggle the original. A pasted plan also works offline. |
| What would this suggestion break? | Run the suite or height sweep on the original and disposable proposal before applying. | Raising the Sluice tall step by 0.10 m expands the tested range to 29–48 cm. Other routes still need their own tests. |
| Can I reject it? | Escape discards the preview. Apply checks the target and revision, then records a single undoable batch. | Change the target during a request. Approval must fail. After a successful approval, close the panel and undo. |

The engine owns [repeatable probes](https://github.com/TrogonEngine/trogon/tree/main/testing/playtest/experiment), [model requests and validation](https://github.com/TrogonEngine/trogon/tree/main/authoring/agents/proposal), [document snapshots](https://github.com/TrogonEngine/trogon/tree/main/authoring/editor/workspace/document) and the [panel contract](https://github.com/TrogonEngine/trogon/blob/main/foundation/core/contracts/ui/playtest.go). Waterworks owns the route definitions, player actions, goals, snapshot resolution, evidence and command bindings. A project integrating Trogon today supplies this game-specific work. The reference editor uses GoGPU. The normal runtime has no requirement to sign in to a model.

## Development sequence

Each stage has a release check. Later stages are planned work. The first two are implemented for the reference project and need independent user testing.

1. **Local playtest and investigation.** Keep the button beside Play, make the failing step the initial selection and provide machine-readable evidence without a window. Check a passing run, a failure on the same tick with a different hash, invalid input and cancellation. No model usage should occur in these checks.
2. **Measured edit review.** Provide a constrained proposal format, a disposable scene, per-alternative comparisons, explicit approval and undo. Cover levels, linked rooms, prefab assets and nested instances. Check that preview and accepted levels hash identically. Check invalid output, stale replies and late cancellation. Require manual review of gameplay and visibility before promoting changes.
3. **Portable project integration.** Move the common runner and report interface into the engine after building a second adapter for the minimal scene. Let projects register named probes and goals without importing Waterworks. Require identical report semantics for CLI and editor, a documented cost limit, and a complete example outside the puzzle game.
4. **Replay the first divergence.** Retain a bounded trace of input, goal transitions, changed fields and tick hashes. Link the failing row to the nearest compatible checkpoint. Demonstrate the missing fuse at tick 529 before the pumps fail at tick 729. Distinguish correlation from verified causes by replaying with one change reverted.
5. **Author tests with an assistant.** Translate a short design rule into draft scenarios using only registered actions and predicates. Preview actions, seeds and maximum tick count. Reject unknown operations, unreachable goals and vacuous assertions. Require a negative control that fails for the intended reason before accepting a new test.
6. **Broader experiments.** Add bounded sweeps for jumping, patrol timing and puzzle delays. Test multiple seeds and adversarial approaches. Show tradeoffs when no value satisfies every goal. Report trial count, elapsed time, coverage and non-repeatable trials. A cancelled or divergent run cannot be labelled a pass.
7. **Review in teams.** Export a compact evidence file with engine revision, scenario and level digests, approved diff, measured outcomes and reproduction command. Default to local storage. Keep prompts and model prose out of exported reports unless explicitly included. CI should replay without credentials and reject mismatched inputs.
8. **Production evaluation.** Run matched tasks on a second game. Measure first-run time, peak memory, editor responsiveness, accessibility and cross-platform behavior. Validate the target RTX separately. Record human playtest feedback on whether the resulting levels are actually better.

## How to test the competitive claim

Use the same staircase, side approach, puzzle failure and intended goals in Trogon, Bevy and the Go engines selected for evaluation. Permit each team its normal tools and equivalent model access. Publish the scene dimensions, test inputs, engine revisions, setup effort, code added and unedited runs. Measure time to reproduce a failure, time to locate the first divergence, time to verify a proposed fix, missed regressions and paid model requests. Separate initial integration effort from daily iteration. A faster build alone says little about these tasks.

The target is to halve median time to a verified fix on repeated tasks without increasing missed regressions. This is a proposed benchmark. No comparative result has been measured.

## Boundaries

- Models can suggest a name, position, rotation and scale for one existing entity. They cannot choose a target, execute commands through a proposal, save a file or approve their own change.
- The editor launches the selected CLI, Codex or Claude Code, only on an explicit request. The CLI may use the network and account quota. Use a trusted installation. Read-only operation still allows reads. Keep secrets out of prompts and names.
- Results are local to the open panel. Comparisons rerun both scenes and check scenario input digests. Keep project files stable during a comparison. External checkout review resumes after closing the lab.
- The sweep uses one seed, three approaches and discrete integer heights. A matching hash checks repeatability for that run. A passing route cannot prove every possible route is safe.
- A scripted pass leaves human feel, sound, graphical correctness and hardware performance unverified. Existing milestone gates still apply.
