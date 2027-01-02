# Write gameplay in Go and inspect the graph

For a running Go preview, see [reload a function and train a build with gameplay CPU profiles](live-go.md).

## Start with Go

Open the [lift example](../examples/golift/lift.go) from the Studio repository. The six entities, their behavior and two tests all live in Go. Saving the source updates the graph in the same window.

```sh
CGO_ENABLED=0 go run ./cmd/studio -code ./examples/golift
```

**Use `-code` only with packages you trust.** It builds and executes Go, including package initializers, under your account. Supply an importable package directory with an exported `func Scene() *code.Scene`. The package must resolve the local Core module. Studio starts a separate process to build a fresh world in memory. It creates no scene, proposal or test files in your project.

Choose **Lift** on the centered map. Select a step to see its Go call with resolved arguments and the line that created it. Open **Checks** and select tick **64** to see which branch took the lift to 2.4 m. The arrows beside **Round trip** switch to **Direct signal**.

### Inspect the ticks between checks

The dots jump to recorded checks. For Go cases longer than one tick, the ruler below them covers the whole simulation. Click it to jump, or use its arrows to step by one tick. Starting at check **64**, advance twice. The switch sends channel 2 at tick 65. The lift receives it at tick 66 and moves down to 2.375 m.

Select **Lamp** in the hierarchy to inspect the same tick. Its intensity has returned to 7. Select any operation to see its Go call, source location and whether it ran. **Return to check** restores the original assertion. Replaying uses a disposable world and leaves the report intact.

### Edit while Studio is open

- Save a Go file under the chosen directory. Studio rebuilds the package, keeps the selected entity and step when possible, and displays the new graph. Use **Reload** for dependencies outside the watched tree. Changes to `_test.go` files are ignored.
- A failed build leaves the last good scene visible and shows the diagnostic in the footer. Fix the source and save again. The first build must succeed to open the window.
- With **Checks** open, Studio reruns the selected case by name. It selects the first failure, or returns to the same tick and field once the test passes. During replay, a passing rebuild restores the inspected graph and tick if both still exist.
- **Test graph** starts a paused Play copy. A rebuild during Play waits for **Stop** so you can finish stepping the current copy.
- To try this on a copy of the example, change `top` from `2.4` to `2.8`. Check the new descent at tick 128. The expected Y is now `1.225`, and the lift reaches the ground by tick 180. Change those two expectations and save to rerun the case.

### Run the same package from an agent or terminal

These commands use the same compiler and run without a window. A single Go source file inside a module is enough. The graph command prints Mermaid directly, and the checks print plain text.

```sh
go run ./cmd/logic check -code ./examples/golift
go run ./cmd/logic graph -code ./examples/golift
go run ./cmd/logic test -code ./examples/golift
go run ./cmd/logic test -code -case "Direct signal" ./examples/golift
```

Test failures return a nonzero exit code and identify the tick, entity, field, expected value and actual value. A matching operation adds its Go file and line. The example also includes a [Go test wrapper](../examples/golift/lift_test.go) for `go test -v ./examples/golift`.

### Trace a Go scene

`run -code` prints the final state of each graph. Add `-trace` for per-tick state, executed Go calls, branch results and source lines. To inspect just the reversal of the lift, run the third command.

```sh
go run ./cmd/logic run -code -interact Switch -ticks 2 -trace ./examples/golift
go run ./cmd/logic run -code -signal Lift:2 ./examples/golift
go run ./cmd/logic run -code -case "Round trip" -ticks 67 -trace -from 65 -entity Lift ./examples/golift
go run ./cmd/logic graph -code -case "Round trip" -ticks 66 ./examples/golift
```

- Choose one input source. `-interact` and `-signal` act on a graph by name or UUID before tick 1. A direct signal reaches only its target. With no input, the scene advances on its own.
- For multiple inputs, schedule them in Go with `test.At(tick)` and use `-case` with that test's unique name. Replay uses the case's inputs and skips its assertions. Use `test -code` for the verdict.
- `-ticks` accepts 1 through 100000 and defaults to the case's last check or one tick without a case. `-from` and `-entity` limit output only. All graphs still advance from tick 1.
- `graph -code` alone draws the whole scene. Specify an input or tick count for a Mermaid diagram highlighting the final tick. Thick arrows show the path taken. A send queues a channel for the following tick. A receive highlights only when the graph tested that channel successfully.

### Embed Studio

To embed Studio with a prebuilt scene, the [standalone launcher](../examples/golift/studio/main.go) calls `studio.RunCode` on the main thread. This mode has no watcher. Run the launcher again to pick up changes, or use `studio.WatchCode(ctx, dir)` for live updates.

### Define behavior and checks together

Import `github.com/trogonengine/trogon/foundation/core/gameplay/code`. Regular Go constants, functions and loops can build and reuse steps. Inside `Do`, use `code.If` for a condition evaluated on each simulation tick. Both arms continue at the next step. `code.Require` ends the entity's tick when the condition fails.

```go
package door

import "github.com/trogonengine/trogon/foundation/core/gameplay/code"

func Scene() *code.Scene {
    const channel = 2
    s := code.New("Door controls")
    button := s.Entity("Button").Do(code.If(code.Interact(), code.Send(channel)))
    door := s.Entity("Door").Do(
        code.If(code.Signal(channel), code.Toggle()),
        code.If(code.Flag(), code.Set(code.Y, 2)).Else(code.Set(code.Y, 0)),
    )

    test := s.Test("Open the door")
    test.At(1).Interact(button).Pending(door, channel).Position(door, code.Y, 0)
    test.At(2).Received(door, channel).Position(door, code.Y, 2)
    return s
}
```

- `Scene().RunTests()` runs each case from a fresh copy of the same initial state. Inputs precede the named tick and expectations follow it. Empty channel lists such as `Sent(button)` assert silence.
- `Scene().Build()` returns a fresh engine store. Pass it to `gameplay.Mermaid` for a diagram or `gameplay.Runner.Step` for a manually driven simulation. `BuildMapped` also returns Go source locations.
- Entity names must be unique within a scene. Scene and entity names determine stable IDs. Reordering declarations preserves those IDs.
- Graphs have up to 32 operations per entity and channels 1–32. Each condition and action counts once. Graphs run the same fixed ticks in games, tests and Studio. Only the Go program assembling them executes arbitrary Go code.

## Work with file-backed scenes

Edit the `gameplay.graph.rules` array in a scene's entity components. Studio and the engine compile those lines directly. The [example scene](../examples/signals/lift.scene) connects a switch, a lift and a lamp. Its [diagram](../examples/signals/README.md) comes from the same file.

### Inspect a scene from the terminal

The switch uses one rule, `when interact then send 1`. The lift uses two.

```json
"gameplay.graph": {
  "rules": [
    "when signal 1 then toggle",
    "when flag then approach y 1.6 by 0.025 else approach y 0.1 by 0.025"
  ]
}
```

Run the following from the Studio repository. All three commands accept a standalone scene path or `-` for standard input. They run without a window, leave the project untouched and return a nonzero exit code on error.

```sh
go run ./cmd/logic check examples/signals/lift.scene
go run ./cmd/logic graph examples/signals/lift.scene
go run ./cmd/logic run -interact Switch -ticks 2 examples/signals/lift.scene
```

- **check** returns JSON with entity IDs, names, authored rules and operation counts. Each entry in `channels` lists the UUIDs of its `senders` and `receivers` once per direction. Warnings identify unmatched channels. Compiler errors identify the entity and rule.
- **graph** prints a Mermaid flowchart. Use a fenced `mermaid` block to display it. Solid edges are within a tick. Dashed edges carry signals between entities.
- **run** optionally interacts once before tick 1. Select the entity by unique name or UUID. The result is JSON with the final local positions, intensities, flags and pending channels. The example reaches Y = 0.125 m and lamp intensity 0 on tick 2. At tick 65, Y = 1.6 m.

The command runs Core gameplay with transforms and lights. It skips unrelated custom components and requires expanded scenes. Open prefab instances or project-specific previews in Studio.

## Test a sequence of inputs

Run `go run ./cmd/logic test examples/signals/lift.scene` to play the [lift round trip](../examples/signals/lift.scene.test.json) in a disposable store. It presses the switch before ticks 1 and 65. Ten checks cover the signal handoff, the light, the lift's movement and the return to the original height. The simulation ends at the last check.

The default test file is `SCENE.test.json`. For example, the following scenario verifies that the lift receives a signal one tick after the switch sends it.

```json
{
  "name": "First lift movement",
  "inputs": [{"tick": 1, "entity": "Switch", "action": "interact"}],
  "checks": [
    {"tick": 1, "entity": "Lift", "pending": [1], "received": []},
    {"tick": 2, "entity": "Lift", "received": [1], "y": 0.125}
  ]
}
```

- Identify an existing gameplay graph by UUID or unique name. Ticks start at 1 and go up to 100000. Each file can contain up to 128 KiB.
- Inputs run before their tick. Use `"action": "interact"` for an interaction or `"action": "signal", "channel": 2` to queue a direct signal on the named graph. To test delivery between graphs, interact with the sender.
- Checks run after their tick. Each specified field counts separately. Local position fields `x`, `y`, `z` and light `intensity` use an absolute tolerance of 0.00001. The boolean `flag` is exact. Channel lists `sent`, `pending` and `received` must match as sets. An empty array checks that no channel is active.
- A completed test prints a JSON report to standard output. Mismatches produce a nonzero exit status and a summary of the first mismatch on standard error. The report includes all subsequent checks. Each result identifies the expected and actual values and the operations visited and passed. When there is a matching operation, it also includes the one-based operation, rule number and source text.

### Compare a proposal against two test cases

The following commands stage the higher lift described below. Staging replaces any proposal beside the scene. The first test deliberately checks the new movement against the original timing. It reports three mismatches. The second uses the [higher lift's timing](../examples/signals/lift.scene.higher.test.json) and passes all eleven checks.

```sh
scene=examples/signals/lift.scene
printf '%s\n' 'when flag then approach y 2.4 by 0.05 else approach y 0.1 by 0.025' |
  go run ./cmd/logic propose -entity Lift -line 2 -stage "$scene"
go run ./cmd/logic test -proposal "$scene"
go run ./cmd/logic test -proposal -case "$scene.higher.test.json" "$scene"
```

In Studio, select **Gameplay → Checks** to test the current scene, including unsaved changes. From **Review**, use **Check current** or **Check proposed**. Both use only the built-in gameplay simulation. The scene, staged proposal and undo history stay untouched.

Use the arrows beside the test name to switch between the default test and sibling files named `SCENE.LABEL.test.json`. The graph focuses the first mismatch. The bottom row shows the checked ticks in order. Click a tick, choose a different check at that tick or use **Next failure**. **Rerun** reads the test file again. **Back** or **Esc** returns to the previous graph or proposal.

## Review a proposed edit

An agent can suggest a change without editing the scene. This example doubles the upward speed and raises the lift's destination to 2.4 m. Run it from the Studio repository.

```sh
scene=examples/signals/lift.scene
printf '%s\n' 'when flag then approach y 2.4 by 0.05 else approach y 0.1 by 0.025' |
  go run ./cmd/logic propose -entity Lift -line 2 -stage "$scene"
go run ./cmd/logic check -proposal "$scene"
go run ./cmd/logic graph -proposal "$scene"
go run ./cmd/logic run -proposal -ticks 60 -interact Switch "$scene"
```

The proposed lift reaches Y = 2.4 m by tick 60. Run the same commands without `-proposal` to inspect the saved scene.

`propose -entity` reads plain text from standard input. Use a unique name or UUID. Line numbers start at 1. Omit `-line` to replace the full program, one rule per line. The command prints an ordered JSON array of changes. Each change contains the entity UUID in `entity` and the complete rule arrays in `before` and `after`. Only `-stage` writes a file. It creates or replaces `lift.scene.rules.json` beside the scene. Each scene holds one staged proposal covering one or more existing graphs.

1. In Studio, select an entity with a graph and choose **Gameplay → Review**. Studio selects the target by UUID and focuses the changed operation in the center.
2. Select **Current** or **Proposed** to switch the graph. Use the arrows to browse multiple changes. The highlighted text shows the changed arguments.
3. Choose **Test copy** to start a paused simulation with the proposed rules and your unsaved edits. On the lift, use **Test signal** and **Step**. Stop with **Esc** to return to the comparison. Changes made in Play stay in the copy.
4. **Cancel** closes the review. **Apply** updates all proposed rules in one undo step. Use **Ctrl+Z** to undo or **Ctrl+S** to save.

Neither action deletes the proposal file. Studio checks the target's current rules against `before`, including labels and spacing. If the target changed, regenerate the proposal from the updated scene. If the staged file changes during review, cancel and reopen the comparison before testing or applying it.

## Change several graphs together

The [batch example](../examples/signals/channel-2.json) moves the switch, lift and lamp to channel 2. The lift also travels higher and faster. The lamp dims to intensity 2. Run these commands in the Studio repository.

```sh
scene=examples/signals/lift.scene
go run ./cmd/logic propose -batch -stage "$scene" < examples/signals/channel-2.json
go run ./cmd/logic check -proposal "$scene"
go run ./cmd/logic graph -proposal "$scene"
go run ./cmd/logic run -proposal -trace -interact Switch -ticks 1 "$scene"
go run ./cmd/logic run -proposal -trace -interact Switch -ticks 2 "$scene"
```

`-batch` reads a JSON array from standard input. Each entry specifies a unique name or UUID in `entity` and an array of strings in `rules`. Supply `line` to replace one numbered rule with a single string in the array. Otherwise supply the full program. Include each entity once. The input and the resulting proposal each have a 128 KiB limit. An invalid batch leaves the last staged file intact.

**Gameplay → Review** opens the signal map when the first graph in a batch uses a channel. Switch between **Current** and **Proposed** to compare the whole batch. Use the entity arrows or click an edited entity on the map to inspect its graph. **Test copy** tries the entire batch. **Apply all** writes it in one undo step. Every target must be visible and its rules must still match. A locked target blocks the entire edit.

## Follow signals across entities

Open **Gameplay → Signals** on a graph that sends or receives a signal. The center shows senders on the left, receivers on the right and the channel between them. The arrow keys and mouse wheel browse channels and additional pages. A missing sender or receiver marks the channel as **Unmatched**. The map covers the visible entities. Use **Graph** for the complete operation list and branches.

In the batch example, select **Switch**, start **Test copy** and click **Interact**. **Step** once to see **Sent** on the switch and **Queued** on both receivers. **Step** again to see **Received** and the operations that passed on each receiver. Click a receiver to inspect that tick's path. **Esc** returns to the comparison.

An agent can use `run -trace` to inspect the final tick of a simulation. Each entity reports the one-based operation numbers in `visited` and `passed` and channel numbers in `sent` and `received`. A queued signal appears in `pending`. A receiver only reports `received` if execution reached a matching condition. In the example, tick 2 visits steps 1 through 4 on both receivers. Lift Y reaches 0.15 m and lamp intensity reaches 2.

## Rule reference

Each line runs in order once per fixed tick. A plain action runs unconditionally. A `when` rule evaluates a condition, runs one action on the matching branch and continues with the next line. An omitted `else` skips that action when the condition is false. Use `require` as a guard to end the tick on failure. For example, `["require interact", "toggle", "send 2"]` performs both actions only on interaction.

| Form | Meaning |
| --- | --- |
| `when start then set y 1` | Set local Y on the first tick |
| `when every 60 then turn y 15` | Rotate by 15° every 60 ticks |
| `when interact then send 1` | Broadcast to listeners on channel 1 next tick |
| `when signal 1 then toggle` | Flip the local flag when channel 1 fires |
| `when below y 0 then move y 0.1` | Add a displacement when the local coordinate is below a threshold |
| `when flag then light 0 else light 7` | Set intensity on the entity's `gfx.light` component |
| `approach y 1.6 by 0.025` | Move up to 0.025 m per tick toward local Y = 1.6 m |
| `scale x 1.5` | Set the local X scale to a positive value |

Axes are `x`, `y` and `z`. Channels run from 1 to 32. A line can use up to 256 bytes. Each graph compiles to at most 32 operations, including conditions and both branches. For a shared destination, label a later line and reference it by name. For example, `["require flag else idle", "move x 1 -> end", "idle: turn y 2"]`. Links only go forward. Use `end` to finish the current tick.

## Inspect a rule in Studio

Select an entity in **Hierarchy** and choose **Gameplay** in the Inspector. For an entity without a graph, click **⋯** at the top of the Inspector and choose **Gameplay graph**. The graph opens in the center, with the authored lines on the right. Select a rule to find its first operation or select an operation to see its source. Arrow keys and the wheel browse the graph. **Scene** and **Graph** switch the center view without losing a paused tick. **Back** closes the Inspector tool.

**Test graph** starts a paused local copy that includes unsaved edits. Use **Step** to follow the highlighted path, **Resume** to run continuously and **F5** to stop. Edits made in Play are discarded. Outside Play, use **Ctrl+S** to save and **Ctrl+Z** to undo. For projects with a custom Go preview, F5 launches the project preview while **Test graph** uses Studio's local copy.

## Connect a switch to a lift and a lamp

Open the [signal example](../examples/signals/lift.scene) from the Studio repository.

```sh
CGO_ENABLED=0 go run ./cmd/studio -project examples/signals -scene lift.scene -screen=
```

1. Select **Switch** in the hierarchy. Choose **Gameplay**, select **Send signal**, and click **Test graph**. The simulation starts paused.
2. Click **Interact**, then **Step**. The switch sends on channel 1. Both receivers now have a signal queued for the next tick.
3. Under **Receivers**, select **Open Lift**. The arrows cycle through the lift and lamp. Following the connection keeps the preview paused. Click **Step** again. The lift starts moving and the lamp goes dark.
4. Click **Resume**. The lift stops at Y = 1.6 m. From the lift's **On signal** node, choose **Open Switch** and click **Interact** again. The lamp turns on and the lift returns to Y = 0.1 m. Press **F5** to discard the preview.

To build your own, choose **Signal switch** on one entity and **Signal lift** or **Signal light** on another. Select **Edit steps** and match the **Channel** on **Send signal** and **On signal**. Channels 1 through 32 are shared within a world. All listeners on that channel receive one pulse on the next tick, even if several switches sent it. The Inspector lists matching nodes on visible entities.

Use **Test signal** on a receiver during Play to queue just that input on the selected entity. Other listeners stay idle. For a lift, nodes 4 and 5 set the two endpoints and speeds independently. The **No** output of node 1 leads to **Flag on** so travel continues between pulses. A new pulse reverses the lift from its current position.

## Edit individual steps

Select **Edit steps** to adjust a program visually. This rewrites the equivalent text rules on the next edit and may normalize whitespace and label names. Select **Rules** to return to the source view.

Select a node by its title. Use **Add** to append an action. If the selected node's first output is empty, it connects to that action. Select an operation, axis and value using **−** and **+** in the Inspector. You can also click a value, speed or channel and type it, for example as `1.5*2`.

Click **Yes**, **No** or **Next**, then the title of a later node to draw a connection. Clicking the same output twice disconnects it. You can also choose a target number in the Inspector. **End** finishes the current tick. **Delete** removes the selected node and redirects incoming links to its first output.

Execution begins at node 1 on every fixed tick. A graph has up to 32 nodes. Links only go forward, so one entity can execute at most 32 operations per tick. The arrow buttons next to **Add** navigate long programs. Select **Back** to return to the hierarchy.

| Node | Effect |
| --- | --- |
| On start | Takes Yes on the first tick of the graph |
| On timer | Takes Yes on every multiple of the given tick interval |
| On interaction | Takes Yes for one tick after Interact or a game trigger |
| Send signal / On signal | Broadcasts on a channel or checks for a pulse delivered on that channel |
| Position below | Compares the local position on the chosen axis with the value in metres |
| Flag on / Flip flag | Reads or toggles a boolean stored on the entity |
| Move / Set position | Adds a local displacement or sets a local coordinate, in metres |
| Move toward | Moves along one local axis by up to the chosen speed in metres per tick, stopping at the target |
| Rotate | Turns around a local axis by the given degrees |
| Set scale | Sets one scale factor to a positive value |
| Set intensity | Sets a nonnegative intensity on the entity's scene light |

Each graph controls its own transform, light and flag. Local state survives edits in Play. The saved program is a field on the scene's `gameplay.graph` component. An inherited graph, including one on a nested prefab, can be changed on one instance. Choose **Revert to prefab** to drop that override. Add and remove components on the source entity.

## Run in a game

For an ECS game include `gameplay.Plugin{}` from `github.com/trogonengine/trogon/foundation/core/gameplay` alongside the world plugin before loading scenes. It schedules the graphs before transform propagation. To send a pulse from a command or input system, call `gameplay.Trigger(st, id)` before that tick. A system writing the component should declare its access and order itself before `gameplay.run`.

For a manually stepped host, register the component with `gameplay.Register(app)` during Build and use a persistent `gameplay.Runner` before transform propagation. Choose one driver per world.

Both drivers handle broadcasts automatically. Call `gameplay.TriggerSignal(st, id, channel)` before a tick to queue a channel directly on one entity. Pending inputs belong to the receiving graph and survive snapshot restore. Scene saves only contain the authored program.

For games that own their transforms directly, keep one `gameplay.State` per entity. Decode the authored nodes once per edit with `gameplay.Decode`. Call `state.Step(nodes, tick, transform, light, pulse)` on each fixed tick. Missing required components return an error before any output of that entity is written.

To connect standalone graphs, assign the previous tick's channel mask to each `state.Signals` before calling `Step`. After each successful call, OR the resulting `state.Signals` into a separate mask that started at zero. Publish that mask after every instance has stepped. This keeps delivery independent of iteration order.

Run the integration tests from the repository root.

```sh
CGO_ENABLED=0 go test ./foundation/core/gameplay ./authoring/editor/studio -run 'Gameplay|Signal|Approach|StandaloneMatchesECS|PluginFixedTick|PulseBranch|InvalidGraph'
```
