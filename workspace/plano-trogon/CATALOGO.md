# Delivery catalogue

[Plan](PLANO.md) · [Traceability](RASTREABILIDADE.md) · [Dashboard](index.html)

Each item is a working hypothesis or a pending verification. The paths are starting points in the checkout. Check the effective module version with E01 before editing. The team shown is a suggestion. The references tie activities to the local queue without turning new ideas into commitments.

- [M3](#area0) · 8
- [M4](#area1) · 6
- [M5](#area2) · 8
- [M6](#area3) · 3
- [M7](#area4) · 4
- [M8](#area5) · 8
- [M9](#area6) · 7
- [M10](#area7) · 5
- [M11](#area8) · 69
- [M12](#area9) · 7
- [M13](#area10) · 10
- [M14](#area11) · 7
- [M15](#area12) · 5
- [M16](#area13) · 7
- [Animation](#area14) · 5
- [Assets](#area15) · 5
- [Cinematics](#area16) · 4
- [Physics](#area17) · 6
- [Gameplay](#area18) · 4
- [AI](#area19) · 3
- [Worlds](#area20) · 5
- [Operations](#area21) · 1
- [Platforms](#area22) · 6
- [Procedural](#area23) · 6
- [SDK](#area24) · 10
- [Studio](#area25) · 9
- [UI](#area26) · 7
- [VFX](#area27) · 4
- [Life in the world](#area28) · 12
- [Audio](#area29) · 3

<a id="area0"></a>
## M3

<a id="b06"></a>
### B06 · Reconcile the 64-character trial with the joint limit

P1 · Validate · Size M · animation + render

**Starting point**  M3-05 cites 64 characters. The current renderer shares gfx.MaxFrameJoints among palettes of variable size.  
[`m11-m12/render/README.md`](../m11-m12/render/README.md)

**Work**  Repeat 63, 64 and 65 characters as a historical regression. Also build palettes whose sum is one joint below, exactly at and one above the actual budget.

**Acceptance**  The actual capacity accepts the exact sum without error. The excess generates JointOverflows and a diagnostic, without deforming the neighbour. Attach software and Vulkan images for review and justify differences from the old contract.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  [R66](CATALOGO.md#r66)  
**Matrix references**  M3-05, M9-03, CHARACTERS-03, M3.6  
[Open in the dashboard](index.html#B06) · [Index](#area0)

<a id="b38"></a>
### B38 · Observe a new player in the first three rooms

P1 · Validate · Size M · design + QA

**Starting point**  The automated route knows the objectives. The original plan also requires a reading by someone who did not develop the game.  
[`waterworks`](../waterworks)

**Work**  With a clean copy, observe a person discovering movement, camera and interaction without verbal instruction. Record time to each objective, requests for help and the first unsuccessful attempt, with consent.

**Acceptance**  Note whether the person completed each room alone and reproduce the first blocker with the recorded route. After fixing the cues, repeat with another participant without giving away the solution.

**Depends on**  [W01](CATALOGO.md#w01)  
**Directly unblocks**  [B39](CATALOGO.md#b39)  
**Matrix references**  M3.20  
[Open in the dashboard](index.html#B38) · [Index](#area0)

<a id="b43"></a>
### B43 · Restore a state with pending jobs

P1 · Validate · Size L · core + scripting

**Starting point**  The M2 follow-ups include input state, randomness, sensors, navigation queries and script tasks.  
[`core`](../core)

**Work**  Save at the instant of a trigger with a key pressed, a route query, a suspended task and a room transition. Vary the number of workers when restoring and compare by system.

**Acceptance**  The event trail, the observable completion order and the per-tick hashes match the continuous run. A cancelled job does not emit a late effect or duplicate a trigger.

**Depends on**  [W01](CATALOGO.md#w01)  
**Directly unblocks**  [B44](CATALOGO.md#b44)  
**Matrix references**  M3.4, M3.11, M6.3  
[Open in the dashboard](index.html#B43) · [Index](#area0)

<a id="w01"></a>
### W01 · Reproduce the first Waterworks divergence

P1 · Validate · Size M · waterworks

**Starting point**  Waterworks already records game sessions and compares the simulation. The M3 roadmap asks that another person be able to locate the first difference.  
[`waterworks/game/session/replay.go`](../waterworks/game/session/replay.go)

**Work**  Prepare a reference session and a variant with one known change. Hand over commands, content version and inputs to someone who did not prepare the case.

**Acceptance**  In another clean copy, the original session passes and the variant points to the same first divergent tick. Record the field, the expected value and the actual value.

**Depends on**  —  
**Directly unblocks**  [B38](CATALOGO.md#b38) · [B43](CATALOGO.md#b43)  
**Matrix references**  M3-01, U16, M3.2, M3.14, M3.15  
[Open in the dashboard](index.html#W01) · [Index](#area0)

<a id="w02"></a>
### W02 · Isolate the seed that changes physical contact

P1 · Validate · Size M · physics + waterworks

**Starting point**  The drop tests exercise the session and the contact code. An isolated run can hide state inherited from the sweep.  
[`waterworks/game/session/drop_test.go`](../waterworks/game/session/drop_test.go)

**Work**  Repeat the seed in isolation, in the original sweep, after its neighbours and in reverse order. In each case compare first contact, failure tick and use of the fallback recovery.

**Acceptance**  The four runs agree on these three values and on the final hash, or they produce the shortest sequence that reproduces the difference.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  M3-03, M3.15  
[Open in the dashboard](index.html#W02) · [Index](#area0)

<a id="w03"></a>
### W03 · Reproduce the nightly simulation suite

P1 · Validate · Size M · trogon + playtest

**Starting point**  There are session scenarios that can be run as tests. Evidence that the suite repeats in a second copy is a separate M3 deliverable.  
[`waterworks/game/session/scenario_runner_test.go`](../waterworks/game/session/scenario_runner_test.go)

**Work**  Record module versions, inputs, seeds, order, limits and the suite command. Repeat with an empty temporary directory and without reusing test results.

**Acceptance**  Each failure reappears in the same scenario and tick. Before replacing a reference image, attach both hashes, the reason and the name of the person who reviewed the change.

**Depends on**  —  
**Directly unblocks**  [W08](CATALOGO.md#w08)  
**Matrix references**  M3-07, M3.22  
[Open in the dashboard](index.html#W03) · [Index](#area0)

<a id="w27"></a>
### W27 · Revalidate the patrol after closing a door

P1 · Validate · Size M · navigation

**Starting point**  TestPatrolDoor already rejects a grid that remains open. There is also coverage of closing during the calculation of a route.  
[`waterworks/game/session/patrol_door_test.go`](../waterworks/game/session/patrol_door_test.go)

**Work**  Combine the closing with a checkpoint restore, a room change and late completion of the calculation. Record the region, the invalidation tick and the new route with the grid revision.

**Acceptance**  In each combination, the patrol stops or changes path before the door. The control that ignores the update is detected, and reopening allows the passage to be recalculated.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  M3-06, M3.7  
[Open in the dashboard](index.html#W27) · [Index](#area0)

<a id="w34"></a>
### W34 · Confirm recovery after an audio device change

P1 · Validate · Size M · waterworks + mixer

**Starting point**  The Mixer selected by the SDK can adjust the rate and preserve voices. The continuity of effects and the audible output also depend on the real device.  
[`mixer/output.go`](../mixer/output.go)

**Work**  Physically disconnect the output during speech, music and reverb. Test equal and different rates, recording device, backend, effective rate, duration of silence and interruptions caused by sample underruns over ten minutes.

**Acceptance**  Playback returns without restarting the game or duplicating speech. Publish the interruption count, the time until sound returns and what happens to the effect tails. Separate physical results from virtual ones.

**Depends on**  —  
**Directly unblocks**  [W35](CATALOGO.md#w35)  
**Matrix references**  M3-04, M3.8  
[Open in the dashboard](index.html#W34) · [Index](#area0)


<a id="area1"></a>
## M4

<a id="b01"></a>
### B01 · Reconcile concurrent edits to the same scene

P1 · Validate · Size M · core + editor

**Starting point**  Code exists to merge documents, hierarchy and references. The workflow must hold up with two real authors.  
[`m11-m12/editor/document/merge.go`](../m11-m12/editor/document/merge.go)

**Work**  Start from a common base and vary order, field edits, parent changes and deletion. Separate independent operations from conflicts and reapply only after an explicit choice.

**Acceptance**  Independent edits produce the same document in both orders. The conflict preserves the base and two candidates, the saved file remains readable and cancelling does not modify it.

**Depends on**  —  
**Directly unblocks**  [B02](CATALOGO.md#b02) · [B34](CATALOGO.md#b34) · [W39](CATALOGO.md#w39)  
**Matrix references**  M4-01, LAB-04, M4a.3, M4a.12, M5.2, M5.6  
[Open in the dashboard](index.html#B01) · [Index](#area0)

<a id="b02"></a>
### B02 · Recover the session with several rooms and history

P1 · Validate · Size M · editor

**Starting point**  The document and the workspace have recovery routines. An interrupted write may involve more than one room.  
[`m11-m12/editor/document/recovery.go`](../m11-m12/editor/document/recovery.go)

**Work**  Keep two edited rooms unsaved. Interrupt a disposable copy before and after the journal is written. Change one of the files externally before reopening.

**Acceptance**  Studio recovers the selection, hierarchy and history of the active room. Undoing in one room preserves the other. A concurrent change requires a choice and keeps a recoverable copy.

**Depends on**  [B01](CATALOGO.md#b01)  
**Directly unblocks**  [B04](CATALOGO.md#b04)  
**Matrix references**  M4-02, M4a.2, M4a.3, M4a.11, M4b.7  
[Open in the dashboard](index.html#B02) · [Index](#area0)

<a id="b03"></a>
### B03 · Cancel and redo a material import

P1 · Validate · Size M · assets + editor

**Starting point**  The browser provides for recovery. An interrupted import can also leave previews and references out of date.  
[`m11-m12/editor/browser/recover.go`](../m11-m12/editor/browser/recover.go)

**Work**  Interrupt reading, conversion and publication in separate trials. Inspect dependents, thumbnail, temporary files and identity after restarting and repeating.

**Acceptance**  At each point the previous material works. Repeating the import results in a stable GUID, a correct preview and a single dependency tree equal to that of a clean import.

**Depends on**  —  
**Directly unblocks**  [B04](CATALOGO.md#b04) · [E08](CATALOGO.md#e08)  
**Matrix references**  M4-03, M4b.6, M4b.10  
[Open in the dashboard](index.html#B03) · [Index](#area0)

<a id="b04"></a>
### B04 · Isolate the preview from the editable state

P1 · Validate · Size M · editor + core

**Starting point**  Preview and authoring use the same scene as input. The simulation can change transforms and create entities.  
[`m11-m12/editor/studio/preview_test.go`](../m11-m12/editor/studio/preview_test.go)

**Work**  Save the document digest, align an object to the grid, start the preview, interact and exit. Repeat with a normal stop and with a game error, inspecting resources and selection.

**Acceptance**  The edited scene returns to the digest it had before Play. No temporary entity is saved. A single operation undoes the initial alignment.

**Depends on**  [B02](CATALOGO.md#b02) · [B03](CATALOGO.md#b03)  
**Directly unblocks**  [B08](CATALOGO.md#b08) · [B10](CATALOGO.md#b10) · [B40](CATALOGO.md#b40) · [W04](CATALOGO.md#w04)  
**Matrix references**  M4-04, M4b.5, M4b.12  
[Open in the dashboard](index.html#B04) · [Index](#area0)

<a id="b05"></a>
### B05 · Test text composition, shortcuts and undo

P1 · Validate · Size M · editor + platform

**Starting point**  The dependency list separates in-field composition, window protocol and keyboard labels.  
[`m13-m16/trogon/docs/blueprint/13-roadmap.md`](../m13-m16/trogon/docs/blueprint/13-roadmap.md)

**Work**  Exercise accents, a dead key, Japanese candidate selection, Esc and undo in name and value fields. Vary the layout during the session on X11, Wayland and supported platforms.

**Acceptance**  Record layout, input method and backend. Composition does not trigger a scene command. Confirming generates one edit, cancelling restores the text and leaving the field returns the shortcut to the scene.

**Depends on**  —  
**Directly unblocks**  [B29](CATALOGO.md#b29)  
**Matrix references**  M4-06, U19, U19-editor, U14b, U7a, U7b, U19-labels, U7c, M4a.7  
[Open in the dashboard](index.html#B05) · [Index](#area0)

<a id="w04"></a>
### W04 · Play through rooms 4 to 6 with save and return

P1 · Validate · Size L · waterworks

**Starting point**  There is coverage of room integration and there are specific tests for transitions. The campaign depends on continuity between the rooms produced.  
[`waterworks/game/rooms/editor_integration_test.go`](../waterworks/game/rooms/editor_integration_test.go)

**Work**  Generate the rooms with the editor, play by keyboard from the third room onwards and restart at each checkpoint. Return after unloading the room and compare with the continuous run.

**Acceptance**  Each exit leads to the correct destination. Items, doors, objectives and position remain consistent across all restores, and the replay matches the windowless run up to the last exit.

**Depends on**  [B04](CATALOGO.md#b04)  
**Directly unblocks**  —  
**Matrix references**  M4-05, M4a.9, M4b.8  
[Open in the dashboard](index.html#W04) · [Index](#area0)


<a id="area2"></a>
## M5

<a id="b40"></a>
### B40 · Build and test rooms 7 and 8 through agent commands

P1 · Validate · Size L · agents + waterworks

**Starting point**  The historical package M5.7 calls for authoring in a shared scene. The laboratory's reproducible workflow makes it possible to control the inputs.  
[`m13-m16/trogon/docs/agent-guards.md`](../m13-m16/trogon/docs/agent-guards.md)

**Work**  Replay locally two recorded proposals for the rooms, review the diff and accept by author. Test visibility boundaries, objective, return and undo. Do not depend on paid calls.

**Acceptance**  Only approved authoring commands reach the document. The route enters room 8 without a visibility gap. An obsolete proposal does not replace the other and the audit distinguishes the authors.

**Depends on**  [W39](CATALOGO.md#w39) · [B04](CATALOGO.md#b04)  
**Directly unblocks**  —  
**Matrix references**  M5.7  
[Open in the dashboard](index.html#B40) · [Index](#area0)

<a id="b41"></a>
### B41 · Test concurrency, reconnection and limits of the editor API

P1 · Validate · Size L · agents + SDK

**Starting point**  The server and the helper processes can serve several experiments. An interrupted session must not block the others.  
[`m13-m16/trogon/headless`](../m13-m16/trogon/headless)

**Work**  Combine one light client and another at the limit, disconnect during an apply, reconnect with an old token and cancel a slow job. Record queue, duration, bytes and remaining instances.

**Acceptance**  The light client continues to be served within the published limit. Repetition does not apply a change twice. The expired token is rejected and the terminated client's resources are reclaimed.

**Depends on**  [W05](CATALOGO.md#w05)  
**Directly unblocks**  [B42](CATALOGO.md#b42)  
**Matrix references**  M4b.5, M5.1, M5.5, M5.8, M5.9  
[Open in the dashboard](index.html#B41) · [Index](#area0)

<a id="b42"></a>
### B42 · Check API help, schema and protections

P1 · Validate · Size M · SDK + agents

**Starting point**  The import list and the protected-change checks help detect errors by cooperative agents.  
[`m13-m16/trogon/docs/agent-guards.md`](../m13-m16/trogon/docs/agent-guards.md)

**Work**  Compare the command schema, the reference and the response to valid arguments, invalid arguments and arguments during a restart. In a test copy, exercise the negative cases of protected files and improper updating of expectations.

**Acceptance**  Each advertised method has a reproducible example and an identifiable error. The check detects protected changes. Record the effective merge queue policy separately from the local tests.

**Depends on**  [B41](CATALOGO.md#b41)  
**Directly unblocks**  —  
**Matrix references**  M3.14, M3.21, M4a.1, M4a.13, M5.5, M5.10  
[Open in the dashboard](index.html#B42) · [Index](#area0)

<a id="w05"></a>
### W05 · Demonstrate the lab in a second project

P1 · Validate · Size M · playtest

**Starting point**  Lamps already uses the same Suite as Waterworks and documents one passing case and one deliberate failure. The point to verify is the integration of the two ways of running the project.  
[`playtest/example/lamps`](../playtest/example/lamps)

**Work**  Run porch and storm from the command line and from the editor lab, with the same scene. Cancel a new run during an unsaved edit and compare the state before and after.

**Acceptance**  Porch passes at step 2 and tick 6. Storm fails at step 5 and tick 45 because of the cellar light, with the same action, seed and hash in both interfaces. Cancelling leaves the scene intact.

**Depends on**  —  
**Directly unblocks**  [B13](CATALOGO.md#b13) · [B14](CATALOGO.md#b14) · [B41](CATALOGO.md#b41) · [E05](CATALOGO.md#e05) · [W06](CATALOGO.md#w06) · [W07](CATALOGO.md#w07)  
**Matrix references**  LAB-01, M3.17  
[Open in the dashboard](index.html#W05) · [Index](#area0)

<a id="w06"></a>
### W06 · Find the first observable cause of the failure

P1 · Partial · Size L · playtest

**Starting point**  The lab distinguishes the missing fuse at tick 529 from the pump failure at 729. Observing only the final expectation hides the intermediate sequence.  
[`m13-m16/trogon/docs/playtest-lab.md`](../m13-m16/trogon/docs/playtest-lab.md)

**Work**  Keep a limited window of inputs and observable fields. Resume from the checkpoint before the divergence and compare the replay with the good run, identifying gaps in the recording.

**Acceptance**  The example highlights the fuse 200 ticks before the final failure. Restoring only the fuse eliminates the failure in the control case, and an incomplete recording signals uncertainty.

**Depends on**  [W05](CATALOGO.md#w05)  
**Directly unblocks**  [W08](CATALOGO.md#w08)  
**Matrix references**  LAB-02, M4a.10, M5.4  
[Open in the dashboard](index.html#W06) · [Index](#area0)

<a id="w07"></a>
### W07 · Verify scenario suggestions from Codex and Claude Code

P1 · Integrate · Size M · agents

**Starting point**  The module validates the catalog, requires expectations and ties approval to the scenario digest. Both integrations already have simulated responses for local tests.  
[`agents/proposal/README.md`](../agents/proposal/README.md)

**Work**  Check the preview of both integrations with recorded responses. After approval, run the scenario against the good case and the defective variant without automatically saving the suggestion.

**Acceptance**  The scenario distinguishes the two cases. Unknown actions, unbounded runs, empty expectations and a changed digest are rejected. The automation makes no paid calls.

**Depends on**  [W05](CATALOGO.md#w05)  
**Directly unblocks**  [B11](CATALOGO.md#b11) · [W39](CATALOGO.md#w39)  
**Matrix references**  LAB-03  
[Open in the dashboard](index.html#W07) · [Index](#area0)

<a id="w08"></a>
### W08 · Export reproducible experiments for automation

P1 · Partial · Size M · playtest

**Starting point**  The experiments already compare states when samples are reversed. The lab roadmap also asks for a report to be reproduced independently.  
[`playtest/experiment`](../playtest/experiment)

**Work**  Save the divergence, parameters, seed, order, suite version, data digest and standalone command. Exclude local paths, prompts, model responses and credentials.

**Acceptance**  In another copy of the project, repeat the failure and the ladder sweep from 20 to 55 with three approaches in both orders. Check each hash, detect data changes and ensure that the test secrets were left out.

**Depends on**  [W03](CATALOGO.md#w03) · [W06](CATALOGO.md#w06)  
**Directly unblocks**  —  
**Matrix references**  M3-07, LAB-05, M3.17, M5.4  
[Open in the dashboard](index.html#W08) · [Index](#area0)

<a id="w39"></a>
### W39 · Review simultaneous proposals on a changed scene

P1 · Integrate · Size L · agents + core

**Starting point**  The proposal flow asks for confirmation of the selection and of the scene revision before applying. Two authors can propose changes based on the same revision.  
[`agents/proposal/README.md`](../agents/proposal/README.md)

**Work**  Prepare two competing proposals and apply the first through the command history. Recalculate the comparison of the second, associate each operation with its author and test cancellation and individual reversal.

**Acceptance**  The second, outdated proposal never overwrites the first. Cancelling preserves the scene, and undoing an independent change by one author keeps the other author's change, with both decisions recorded.

**Depends on**  [B01](CATALOGO.md#b01) · [W07](CATALOGO.md#w07)  
**Directly unblocks**  [B40](CATALOGO.md#b40)  
**Matrix references**  LAB-04, M5.2, M5.3  
[Open in the dashboard](index.html#W39) · [Index](#area0)


<a id="area3"></a>
## M6

<a id="b39"></a>
### B39 · Run the installation and second session of an external player

P1 · Validate · Size M · product + QA

**Starting point**  Distribution and execution by the developer have different conditions. The second historical test covers the package intended for the player.  
[`m13-m16/trogon/packaging`](../m13-m16/trogon/packaging)

**Work**  Deliver the package on a clean machine, observe installation, startup, settings, save and return after restarting. Note any implicit dependency on a tool or explanation.

**Acceptance**  The participant opens the game without the SDK, finds the objective, resumes the match and locates the error report. Record obstacles by severity and repeat the affected stage.

**Depends on**  [B38](CATALOGO.md#b38) · [E11](CATALOGO.md#e11)  
**Directly unblocks**  —  
**Matrix references**  M6.10  
[Open in the dashboard](index.html#B39) · [Index](#area0)

<a id="b47"></a>
### B47 · Test first run and settings recovery

P1 · Integrate · Size M · gameplay + platform

**Starting point**  Menus, preferences, visual options and accessibility need to survive a restart and a monitor change.  
[`waterworks`](../waterworks)

**Work**  In an empty profile, configure sound, subtitles, visual assistance, controller and video. Simulate an invalid file and a video mode that is not confirmed by the player. Open again with another screen.

**Acceptance**  Expiry restores the last readable mode. Incorrect values are explained and recovered, without deleting saved games. Navigating and confirming remains possible by keyboard and controller.

**Depends on**  [B17](CATALOGO.md#b17) · [R65](CATALOGO.md#r65)  
**Directly unblocks**  —  
**Matrix references**  M3.18, M6.6, M6.9  
[Open in the dashboard](index.html#B47) · [Index](#area0)

<a id="e11"></a>
### E11 · Generate and open reproducible game packages

P1 · Validate · Size M · assets + trogon

**Starting point**  TestBakePak covers the package generation path. The distribution must work without the original directories and without the authoring machine's cache.  
[`m13-m16/trogon/cmd/assetbake/pak_test.go`](../m13-m16/trogon/cmd/assetbake/pak_test.go)

**Work**  Generate the package in two roots with different creation orders and compare content, identifiers, metadata and bytes. Run the game using only the package and test rejection of a truncated file.

**Acceptance**  For the same version and target the hashes match. The scene opens with all its resources in the isolated directory. The truncated package fails with an identifiable cause before replacing the last valid installation.

**Depends on**  [E03](CATALOGO.md#e03) · [E08](CATALOGO.md#e08) · [E10](CATALOGO.md#e10)  
**Directly unblocks**  [B39](CATALOGO.md#b39) · [E13](CATALOGO.md#e13) · [E28](CATALOGO.md#e28) · [E33](CATALOGO.md#e33)  
**Matrix references**  NEXT-04, M6.1, M6.2, M6.11  
[Open in the dashboard](index.html#E11) · [Index](#area0)


<a id="area4"></a>
## M7

<a id="b48"></a>
### B48 · Create and distribute a minimal game from the template

P1 · Validate · Size M · SDK + documentation

**Starting point**  A project generator exists. The installation script must work with the published version in a new environment.  
[`m13-m16/trogon/cmd/newgame`](../m13-m16/trogon/cmd/newgame)

**Work**  A second person follows the guide, creates a project in a path with spaces, adds a resource, runs a windowless test, opens the game and packages it. Record divergences in commands or dependencies.

**Acceptance**  The workflow finishes without copying a path from the development repository. Each command in the guide was executed on the documented version and the upgrade recipe works on the created project.

**Depends on**  [E12](CATALOGO.md#e12)  
**Directly unblocks**  —  
**Matrix references**  M7.6, M7.10  
[Open in the dashboard](index.html#B48) · [Index](#area0)

<a id="b49"></a>
### B49 · Decide the performance target on portable hardware

P1 · Validate · Size M · render + platform

**Starting point**  The previous plan mentions portable hardware in its acceptance criteria. Results from a desktop GPU do not characterise power consumption or thermal constraints on that target.  
[`migration/god3-final/docs/blueprint/13-roadmap.md`](../migration/god3-final/docs/blueprint/13-roadmap.md)

**Work**  If the portable device enters the matrix, run the route cold and after warm-up with a recorded power profile. Check controller, text scale, suspend, resume and latency.

**Acceptance**  Attach frame time, available temperature and observed battery life with sample duration. If there is no device or approved target, keep the row explicitly without measured support.

**Depends on**  [E29](CATALOGO.md#e29) · [R03](CATALOGO.md#r03)  
**Directly unblocks**  —  
**Matrix references**  M7.7  
[Open in the dashboard](index.html#B49) · [Index](#area0)

<a id="e28"></a>
### E28 · Rerun the Waterworks soak test

P1 · Validate · Size L · waterworks + trogon

**Starting point**  The historical plan M7.1 specifies several seeds, at least 10 thousand steps per world without a window and four hours with a window on lavapipe and on the reference GPU. An isolated audio trial does not cover the complete game.  
[`migration/god3-final/docs/blueprint/13-roadmap.md`](../migration/god3-final/docs/blueprint/13-roadmap.md)

**Work**  Adapt the route to the candidate and repeat opening, world change, saving, loading and shutdown. Measure goroutines, heap after collection, graphics memory and failures per cycle after warm-up.

**Acceptance**  Attach time series and results for the three modes. No goroutine from the match survives shutdown. Memory stabilises in the range documented for the route or the report identifies the first cycle of growth.

**Depends on**  [E11](CATALOGO.md#e11)  
**Directly unblocks**  [E29](CATALOGO.md#e29)  
**Matrix references**  M7.1  
[Open in the dashboard](index.html#E28) · [Index](#area0)

<a id="e35"></a>
### E35 · Decide publication per platform with evidence from the candidate

P1 · Validate · Size M · trogon

**Starting point**  The modules have independent versions and the SDK records the tested combination. The historical plan allows a Linux-only scope while the other qualifications remain open. The actual reach of each delivery must be declared.  
[`m13-m16/trogon/docs/versions.md`](../m13-m16/trogon/docs/versions.md)

**Work**  Gather the matrix, inventory, regressions, usage guides and API changes. Trial in a clean environment a project generated from the SDK template, with editing, recovery, scenario execution and packaging with and without go.work. Also require the evidence specific to the advertised platforms and features, such as E23 for Linux and E15 for networking between machines.

**Acceptance**  The report decides to publish or withhold per target and points to the corresponding evidence or blocker. The previous public sample compiles or each break has a tested upgrade instruction. Artifacts and notes identify the same revision and exclude combinations without evidence from support.

**Depends on**  [E05](CATALOGO.md#e05) · [E06](CATALOGO.md#e06) · [E27](CATALOGO.md#e27) · [E29](CATALOGO.md#e29) · [E30](CATALOGO.md#e30) · [E31](CATALOGO.md#e31) · [E33](CATALOGO.md#e33) · [R02](CATALOGO.md#r02) · [B25](CATALOGO.md#b25) · [B26](CATALOGO.md#b26) · [E23](CATALOGO.md#e23)  
**Directly unblocks**  —  
**Matrix references**  M7.8  
[Open in the dashboard](index.html#E35) · [Index](#area0)


<a id="area5"></a>
## M8

<a id="b07"></a>
### B07 · Validate the seams of moving terrain on RTX

P1 · Validate · Size M · worlds + render

**Starting point**  The terrain tiles and the SDK tour allow detail to vary by distance.  
[`worlds/patches.go`](../worlds/patches.go)

**Work**  Traverse an edge diagonally and alternate the view distance between two levels. Compare positions and normals of the shared vertices, including the case of four neighbours.

**Acceptance**  The edge matches in both directions, with no visible gap or missing ground frame. Keep a slow capture, draw calls, memory and timings on RTX.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  [B08](CATALOGO.md#b08) · [W40](CATALOGO.md#w40)  
**Matrix references**  M8-03, M8-06, WORLDS-01  
[Open in the dashboard](index.html#B07) · [Index](#area0)

<a id="b08"></a>
### B08 · Prove terrain editing through the inspector

P1 · Integrate · Size M · editor + worlds

**Starting point**  Generation exists in the editor and the world can be derived from parameters. The edit must reach the playable view.  
[`m11-m12/editor/procgraph/generate.go`](../m11-m12/editor/procgraph/generate.go)

**Work**  Change seed and view distance separately. Cancel a long regeneration, save the next one and reopen with a locked manual edit.

**Acceptance**  The view updates the terrain without editing triangles. Undoing once restores the previous parameters and result. Reloading and cancelling preserve the manual edit.

**Depends on**  [B07](CATALOGO.md#b07) · [B04](CATALOGO.md#b04)  
**Directly unblocks**  [B36](CATALOGO.md#b36)  
**Matrix references**  M8-05  
[Open in the dashboard](index.html#B08) · [Index](#area0)

<a id="w17"></a>
### W17 · Preserve local changes during regeneration

P1 · Integrate · Size L · worlds

**Starting point**  The worlds module has local changes and the tour uses generated terrain. A modified road can invalidate an object placed before the change.  
[`worlds/patches.go`](../worlds/patches.go)

**Work**  Associate changes with generator IDs and revisions. Apply deletions, displacements and extra objects when reopening cells, recording conflicts when the origin disappears.

**Acceptance**  Move a landmark and delete a tree, leave the region and return. Both changes persist after a restart, and a removed origin produces an identifiable conflict without erasing the change.

**Depends on**  [W16](CATALOGO.md#w16) · [B09](CATALOGO.md#b09)  
**Directly unblocks**  [B36](CATALOGO.md#b36)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#W17) · [Index](#area0)

<a id="w18"></a>
### W18 · Manage multiple world loading sources

P1 · Partial · Size L · worlds

**Starting point**  The tour already crosses terrain loaded by region. A remote camera or an active mission may need another region at the same time.  
[`m13-m16/trogon/cmd/internal/tour/tour.go`](../m13-m16/trogon/cmd/internal/tour/tour.go)

**Work**  Merge requests by cell, give priority to the player's path and keep independent references per requester. Measure queues, memory and update cost with a configurable budget.

**Acceptance**  Separate and reunite two requesters, teleport one of them and remove the other during loading. Each shared cell is created once, and the resident set returns to the limit after the queue empties.

**Depends on**  —  
**Directly unblocks**  [W19](CATALOGO.md#w19) · [W28](CATALOGO.md#w28)  
**Matrix references**  M8-02  
[Open in the dashboard](index.html#W18) · [Index](#area0)

<a id="w19"></a>
### W19 · Preserve entities between interiors and exterior

P1 · Integrate · Size L · worlds

**Starting point**  Waterworks keeps the state of absent rooms by identity. Interior generation and terrain residency have their own life cycles.  
[`waterworks/game/session/residency.go`](../waterworks/game/session/residency.go)

**Work**  Transfer entities through passages with a single owner and save the state of inactive regions. Delay the crossing until the destination has its ground, collision and path loaded.

**Acceptance**  Carry an object through the door, unload the exterior and restore on both sides. The object exists exactly once, and the return preserves the door, the inventory and the destination.

**Depends on**  [W18](CATALOGO.md#w18)  
**Directly unblocks**  —  
**Matrix references**  M3.11, M4a.9, M4a.15  
[Open in the dashboard](index.html#W19) · [Index](#area0)

<a id="w20"></a>
### W20 · Measure precision at a great distance from the origin

P2 · Investigate · Size L · worlds

**Starting point**  The tour makes state comparisons. These comparisons make it possible to investigate contact precision when the whole scene is displaced.  
[`m13-m16/trogon/cmd/internal/tour/exact_test.go`](../m13-m16/trogon/cmd/internal/tour/exact_test.go)

**Work**  Run the same path near the origin and at increasing distances, including negative ones. Measure the first deviation and experiment with local coordinates per cell if there is significant loss.

**Acceptance**  Publish the largest displacement tested without a change in the contact tick or in the visited cell. If the origin is shifted, also compare a restore during the crossing.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#W20) · [Index](#area0)

<a id="w28"></a>
### W28 · Connect paths across overlapping levels and partial regions

P1 · Partial · Size L · navigation

**Starting point**  Navigation joins grids and accepts partial paths. A bridge over a road requires distinguishing two positions with the same horizontal coordinates.  
[`navigation/stitch.go`](../navigation/stitch.go)

**Work**  Identify levels by region and connection, marking cost, direction and walkable height. Recalculate the affected section when residency changes or a passage is blocked.

**Acceptance**  The agent under the bridge reaches the deck only through the permitted access. Unloading the destination produces a safe partial route, and reloading it completes the path without crossing forbidden steps.

**Depends on**  [W18](CATALOGO.md#w18) · [W24](CATALOGO.md#w24)  
**Directly unblocks**  —  
**Matrix references**  M3.7  
[Open in the dashboard](index.html#W28) · [Index](#area0)

<a id="w40"></a>
### W40 · Check the SDK tour with and without a window

P1 · Validate · Size M · trogon + worlds

**Starting point**  TestTour and TestTourSeeds already exercise the generated terrain without a window. The demo command allows the hash to be compared in a visible run.  
[`m13-m16/trogon/cmd/internal/tour/tour_test.go`](../m13-m16/trogon/cmd/internal/tour/tour_test.go)

**Work**  Run the route with the same seeds, varying the number of workers. Restore while crossing a border and compare the result with the -tour -ci mode of the windowed program. Include a rigid body crossing the seam and verify that adding ground does not rebuild the level.

**Acceptance**  Each landmark is reached without a fall or a step above the agent's capability. The final hash and the set of regions at the same tick match between runs. With the agent standing still in the same cell, the ground is not rebuilt.

**Depends on**  [B07](CATALOGO.md#b07)  
**Directly unblocks**  [B19](CATALOGO.md#b19) · [B24](CATALOGO.md#b24) · [W29](CATALOGO.md#w29)  
**Matrix references**  M8-01, M8-02, M8-04, M8-06  
[Open in the dashboard](index.html#W40) · [Index](#area0)


<a id="area6"></a>
## M9

<a id="b18"></a>
### B18 · Reproduce a character assembled from a preset

P1 · Validate · Size M · characters + SDK

**Starting point**  The character has parts, pose and expressions. The complete path from the component to the frame needs to be checked.  
[`characters/character.go`](../characters/character.go)

**Work**  Instantiate the same preset twice with different expressions. Replay and compare the IDs of parts, joints, weights and body position after restoring the state.

**Acceptance**  The two instances keep independent poses. The same ticks reproduce the reference weights. Removing a mandatory part produces an explainable error before drawing.

**Depends on**  —  
**Directly unblocks**  [A16](CATALOGO.md#a16) · [B19](CATALOGO.md#b19) · [B21](CATALOGO.md#b21) · [W26](CATALOGO.md#w26) · [W38](CATALOGO.md#w38) · [R66](CATALOGO.md#r66)  
**Matrix references**  M9-01, CHARACTERS-02, M3.6  
[Open in the dashboard](index.html#B18) · [Index](#area0)

<a id="b19"></a>
### B19 · Measure feet and pelvis on uneven terrain

P1 · Validate · Size M · animation + physics

**Starting point**  The tour and the crowd provide ground and characters for testing foot support.  
[`m13-m16/trogon/cmd/internal/crowd`](../m13-m16/trogon/cmd/internal/crowd)

**Work**  Measure, by stride phase, the vertical gap and sliding of each foot on a ramp, step and edge. Compare the hash of the physical centre with visual adjustment on and off.

**Acceptance**  The pelvis follows the slope within the rig's limits. The supporting foot stays within the tolerance defined in the test file. The adjustment does not move the simulated body.

**Depends on**  [B18](CATALOGO.md#b18) · [W40](CATALOGO.md#w40)  
**Directly unblocks**  [B20](CATALOGO.md#b20)  
**Matrix references**  M9-02  
[Open in the dashboard](index.html#B19) · [Index](#area0)

<a id="b20"></a>
### B20 · Sign off the crossing of one hundred characters

P1 · Validate · Size M · SDK + QA

**Starting point**  The demo combines a crowd, appearance variations and a line of speech. There are reference numbers and visual caveats.  
[`m13-m16/trogon/cmd/internal/crowd`](../m13-m16/trogon/cmd/internal/crowd)

**Work**  Reproduce the complete script with one hundred people and eight appearances. Record the destination per agent, the start of speech at ten seconds, occlusions, arm overlap and shadow range.

**Acceptance**  Everyone arrives via the navigation mesh. A reviewer assesses speech, transitions and conflicts on video. A failure stays open with frame range, version and seed.

**Depends on**  [B19](CATALOGO.md#b19) · [W29](CATALOGO.md#w29) · [R66](CATALOGO.md#r66) · [W38](CATALOGO.md#w38)  
**Directly unblocks**  —  
**Matrix references**  M9-04, M9-06  
[Open in the dashboard](index.html#B20) · [Index](#area0)

<a id="w26"></a>
### W26 · Integrate physical falls into the moving crowd

P2 · Integrate · Size L · physics

**Starting point**  TestSomebodyFalls verifies the transition between pose and physical body. The scene with one hundred people adds routes, neighbours and region changes during the fall.  
[`m13-m16/trogon/cmd/internal/crowd/fall_test.go`](../m13-m16/trogon/cmd/internal/crowd/fall_test.go)

**Work**  Trigger the fall on identified characters, suspend their locomotion and rebuild the route when they regain their footing. Limit active bodies and record the cost of simultaneous falls.

**Acceptance**  Knock down one character and then a group among the hundred. Save during the fall and check continuity of position, recovery of each route and release of the bodies after the return.

**Depends on**  [B18](CATALOGO.md#b18)  
**Directly unblocks**  —  
**Matrix references**  M9-05  
[Open in the dashboard](index.html#W26) · [Index](#area0)

<a id="w29"></a>
### W29 · Resolve congestion in narrow passages

P1 · Partial · Size L · navigation

**Starting point**  In the crowd, a blocked pedestrian can wait and turn back. This keeps the scene moving, but it can prevent arrival at the goal.  
[`m13-m16/trogon/cmd/internal/crowd/crowd.go`](../m13-m16/trogon/cmd/internal/crowd/crowd.go)

**Work**  Distinguish a temporary obstruction from an impossible route. Experiment with a queue prioritised by waiting time, alternating passage and a local detour compatible with the agent's radius.

**Acceptance**  Cross opposing flows in a passage with seeds 1, 7 and 42. Measure arrivals, collisions, turn-backs and maximum wait. All agents with a clear passage at the end of the queue must arrive in the same order on each repetition.

**Depends on**  [W40](CATALOGO.md#w40)  
**Directly unblocks**  [B20](CATALOGO.md#b20)  
**Matrix references**  M9-04  
[Open in the dashboard](index.html#W29) · [Index](#area0)

<a id="w33"></a>
### W33 · Reduce the simulation cost of distant characters

P2 · Investigate · Size L · ai

**Starting point**  The crowd offers a scenario with one hundred characters and cost measurements. Route and perception decisions also consume time outside the field of view.  
[`m13-m16/trogon/cmd/internal/crowd/bench_test.go`](../m13-m16/trogon/cmd/internal/crowd/bench_test.go)

**Work**  Measure costs by activity and test frequencies by distance and importance. Keep mission events and deadlines in ticks, spreading out expensive queries and restoring the full level before an interaction.

**Acceptance**  Compare the reference and the variant with the same seeds. Publish p95 time by activity, arrivals, lost events and position error at transitions, rejecting the variant if it loses mission events.

**Depends on**  [R66](CATALOGO.md#r66)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#W33) · [Index](#area0)

<a id="w38"></a>
### W38 · Validate speech intelligibility and synchronisation in the scene

P1 · Partial · Size M · audio3d

**Starting point**  The crowd synchronises speech with speed adjustments of up to 3%. The roadmap reports 20 ms of deviation with irregular frames and difficulty in distinguishing some words.  
[`m13-m16/trogon/cmd/internal/crowd/sound.go`](../m13-m16/trogon/cmd/internal/crowd/sound.go)

**Work**  Capture the sentence at a regular and an irregular pace, with pauses and resumes. Compare each sound marker with the corresponding pose and ask listeners to transcribe the speech without subtitles.

**Acceptance**  Publish the maximum and p95 deviation in milliseconds, the confused words and the recording for each condition. Correct accumulated drift and repeat the transcription of the changed sections.

**Depends on**  [B18](CATALOGO.md#b18)  
**Directly unblocks**  [B20](CATALOGO.md#b20)  
**Matrix references**  M9-06, CHARACTERS-02  
[Open in the dashboard](index.html#W38) · [Index](#area0)


<a id="area7"></a>
## M10

<a id="b22"></a>
### B22 · Validate the transport with deterministic failures

P1 · Validate · Size M · netcode + SDK

**Starting point**  The network demo and the UDP trial do not by themselves cover all the failure classes in the original queue.  
[`m13-m16/trogon/cmd/internal/together`](../m13-m16/trogon/cmd/internal/together)

**Work**  Repeat delay, loss, duplication and reordering with a fixed seed. Check authentication and confidentiality in the Go transport, invalid packet discarding and queue limits.

**Acceptance**  The same seed repeats the pattern. An altered packet does not apply a command, does not terminate the peer and does not exceed the recorded allocation limits. Keep the sanitised capture.

**Depends on**  [E02](CATALOGO.md#e02)  
**Directly unblocks**  [B23](CATALOGO.md#b23) · [E15](CATALOGO.md#e15)  
**Matrix references**  M10-02  
[Open in the dashboard](index.html#B22) · [Index](#area0)

<a id="b23"></a>
### B23 · Measure the cost of correcting a wrong prediction

P1 · Validate · Size M · netcode + performance

**Starting point**  The two-player mode allows comparison of confirmed commands and predicted state.  
[`m13-m16/trogon/cmd/internal/together`](../m13-m16/trogon/cmd/internal/together)

**Work**  Introduce a delayed change of direction, resume from the last confirmed state and simulate again. Measure cost per tick, number of steps within the frame and visual correction.

**Acceptance**  The corrected state matches the run without delay. State how many ticks fit in the chosen budget and how the client recovers from longer delays without repeating effects.

**Depends on**  [B22](CATALOGO.md#b22) · [E14](CATALOGO.md#e14)  
**Directly unblocks**  [B24](CATALOGO.md#b24)  
**Matrix references**  M10-03  
[Open in the dashboard](index.html#B23) · [Index](#area0)

<a id="b24"></a>
### B24 · Complete the match with late entry and return

P1 · Validate · Size M · SDK + network

**Starting point**  M10 combines the terrain tour with the two-player session. M14 extends the transport and reconnection trial.  
[`m13-m16/trogon/cmd/internal/together`](../m13-m16/trogon/cmd/internal/together)

**Work**  Join after the match starts, leave during a cell crossing and return under delay and loss. Run a second case with deliberate divergence. Use physical amd64 and ARM64, 100 ms of delay and 5% loss.

**Acceptance**  Host and client converge on the same confirmed tick and visit the landmarks. The negative control reports the first divergent tick and component. Keep logs from both sides.

**Depends on**  [B23](CATALOGO.md#b23) · [E15](CATALOGO.md#e15) · [W40](CATALOGO.md#w40) · [E18](CATALOGO.md#e18)  
**Directly unblocks**  —  
**Matrix references**  M10-05  
[Open in the dashboard](index.html#B24) · [Index](#area0)

<a id="e14"></a>
### E14 · Confirm determinism on physical ARM64

P1 · Validate · Size M · editor + trogon

**Starting point**  CI provides for replay-arm64 on an ARM runner for a public repository. The local record includes QEMU. The job configuration alone does not confirm native execution of the candidate.  
[`m13-m16/trogon/.github/workflows/ci.yml`](../m13-m16/trogon/.github/workflows/ci.yml)

**Work**  Repeat the recorded replays and the physics evidence checks on physical amd64 and arm64 with the same revision, commands and seeds. Publish CPU identification, compiler, execution mode and intermediate hashes.

**Acceptance**  The 1,200 steps of the recorded route and the 180 steps of TestPolygonBodyReplay agree across architectures. Indicate the first divergent step on failure and keep emulation in a separate column.

**Depends on**  [E03](CATALOGO.md#e03)  
**Directly unblocks**  [B23](CATALOGO.md#b23) · [E15](CATALOGO.md#e15)  
**Matrix references**  M10-01, M7.4  
[Open in the dashboard](index.html#E14) · [Index](#area0)

<a id="e17"></a>
### E17 · Separate confirmed effects from reprocessed steps

P1 · Partial · Size L · trogon

**Starting point**  Session.Replaying distinguishes reprocessing of the simulation. Consumers still need to decide how to handle sound, particles, scoring and recordings when a prediction changes.  
[`m13-m16/trogon/netcode/rollback/rollback.go`](../m13-m16/trogon/netcode/rollback/rollback.go)

**Work**  Create an example with event identity per step and entity, confirmation and cancellation of predicted effects. Measure the cost of restoring the state and repeating commands under delay and loss bursts.

**Acceptance**  The script with prediction correction produces the same score and hash as the run without prediction. Each confirmed event is recorded once, the invalidated effect is withdrawn and the report includes the maximum reprocessing duration.

**Depends on**  [E02](CATALOGO.md#e02)  
**Directly unblocks**  —  
**Matrix references**  M10-03  
[Open in the dashboard](index.html#E17) · [Index](#area0)


<a id="area8"></a>
## M11

<a id="b25"></a>
### B25 · Reassess the four visual differences on RTX

Historical regressions · P1 · Validate · Size M · render + QA

**Starting point**  There are historical divergences in m2-room-probe, m2-room-noprobe, m3-gi and m2-error-fixed. The tests of new functions do not replace these four references.  
[`m13-m16/trogon/docs/upstream/README.md`](../m13-m16/trogon/docs/upstream/README.md)

**Work**  Run each group in a new process on RTX and on lavapipe. Keep the image, amplified difference and per-pass comparison. Investigate the first divergent pass before any reference change.

**Acceptance**  Apply the two historical thresholds, at most 36 pixels with a difference above 8 and a minimum SSIM of 0.990. Keep each deviation open until the image is explained and reviewed.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  [E35](CATALOGO.md#e35)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#B25) · [Index](#area0)

<a id="b26"></a>
### B26 · Repeat creation and release cycles of Vulkan instances

Historical regressions · P1 · Validate · Size M · GPU + platform

**Starting point**  With wgpu v0.35.6, adapter request 19 failed on NVIDIA. The reference trial completed 32 cycles on lavapipe.  
[`m13-m16/trogon/docs/upstream/README.md`](../m13-m16/trogon/docs/upstream/README.md)

**Work**  Repeat 32 cycles per process with the pinned version and with the candidate on both adapters. Record return values, memory, live objects and the final queue after destroying the window.

**Acceptance**  All cycles return a valid adapter without persistent object growth. If a failure occurs, keep the first index and the minimal case, without restarting to hide the failure.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  [E35](CATALOGO.md#e35) · [R06](CATALOGO.md#r06)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#B26) · [Index](#area0)

<a id="b45"></a>
### B45 · Validate HDR-to-environment conversion and the long run with skinning

P1 · Validate · Size M · render + assets

**Starting point**  The historical plan calls for an environment baked from HDR and prolonged evidence for physical material, including an animated mesh.  
[`migration/god3-final/docs/blueprint/13-roadmap.md`](../migration/god3-final/docs/blueprint/13-roadmap.md)

**Work**  Convert an environment with known direction and intensity. Compare the probe with the control sky and keep the static and animated scenes running for thirty minutes each on the reference GPU.

**Acceptance**  Bright points keep their direction and linear range before tone mapping. Record memory evolution, images at the start and end and the absence of device failure.

**Depends on**  [R43](CATALOGO.md#r43) · [E08](CATALOGO.md#e08)  
**Directly unblocks**  —  
**Matrix references**  M3.13, M3.16  
[Open in the dashboard](index.html#B45) · [Index](#area0)

<a id="r01"></a>
### R01 · Establish the reproducible graphics reference

Measurement · P0 · Integrate · Size M · render + SDK

**Starting point**  The last Waterworks comparison used Xvfb before the final adjustments. One trial shared the CPU with builds.  
[`m11-m12/render/docs/native-shaders.md`](../m11-m12/render/docs/native-shaders.md)

**Work**  Identify tree, local differences, effective modules, cache, preset, resolution, MSAA, route, power, driver and monitor. Build both variants before measuring and write the manifest.

**Acceptance**  Two installations repeat the same route and the same configuration. A missing field invalidates the comparison without erasing the raw data.

**Depends on**  [E01](CATALOGO.md#e01)  
**Directly unblocks**  [B06](CATALOGO.md#b06) · [B07](CATALOGO.md#b07) · [B25](CATALOGO.md#b25) · [B26](CATALOGO.md#b26) · [R02](CATALOGO.md#r02) · [R03](CATALOGO.md#r03) · [R04](CATALOGO.md#r04) · [R06](CATALOGO.md#r06) · [R07](CATALOGO.md#r07) · [R08](CATALOGO.md#r08) · [R09](CATALOGO.md#r09) · [R10](CATALOGO.md#r10) · [R12](CATALOGO.md#r12) · [R14](CATALOGO.md#r14) · [R16](CATALOGO.md#r16) · [R17](CATALOGO.md#r17) · [R18](CATALOGO.md#r18) · [R21](CATALOGO.md#r21) · [R29](CATALOGO.md#r29) · [R36](CATALOGO.md#r36) · [R55](CATALOGO.md#r55) · [R59](CATALOGO.md#r59) · [R66](CATALOGO.md#r66)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R01) · [Index](#area0)

<a id="r02"></a>
### R02 · Measure tail latency on a physical display

Measurement · P0 · Validate · Size M · render + Waterworks

**Starting point**  The old medians of the p99 interval were 57.906 and 59.275 ms. The difference proves neither a sustainable gain nor a sustainable regression.  
[`m11-m12/render/docs/native-shaders.md`](../m11-m12/render/docs/native-shaders.md)

**Work**  Alternate reference and candidate in AB and BA order with equal warm-up and no parallel builds. Record intervals, CPU draw time, memory, images and stutters per room. Separate cold and warm runs.

**Acceptance**  Publish six valid proposed pairs, all outliers and the median of each group. Repeat contaminated sessions, state the reason and do not mix monitor and Xvfb.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  [E35](CATALOGO.md#e35)  
**Matrix references**  M3-02, M3.14, M7.7  
[Open in the dashboard](index.html#R02) · [Index](#area0)

<a id="r03"></a>
### R03 · Measure from command to presentation

Measurement · P1 · Partial · Size L · platform + render

**Starting point**  The update interval measures only part of the experience. Item M3-02 asks for the complete chain in the first three rooms.  
[`m11-m12/render/window/frame.go`](../m11-m12/render/window/frame.go)

**Work**  Correlate event, tick, extraction, queue, submission and presentation by ID. Distinguish the presentation record from the physical emission of light. Separate VSync and an unsynchronised window.

**Acceptance**  For each room, obtain p50, p95, p99, dispersion and ticks per frame. Show unavailable when the backend does not confirm presentation, and never count a dropped frame as displayed.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  [B49](CATALOGO.md#b49) · [R05](CATALOGO.md#r05)  
**Matrix references**  M3-02, U21  
[Open in the dashboard](index.html#R03) · [Index](#area0)

<a id="r04"></a>
### R04 · Attribute GPU cost per pass

Measurement · P1 · Proposal · Size L · gpu + render

**Starting point**  The resolution controller expects an external duration. The time spent sending commands does not measure all of the GPU's work.  
[`m11-m12/render/passes.go`](../m11-m12/render/passes.go)

**Work**  Check support for time queries in each backend, record pairs per pass and consume delayed results in a ring. Handle an invalid clock, lost queries and a saturated queue.

**Acceptance**  A heavy pass raises its own cost. Capture without support neither blocks the queue nor invents a value. Record the cost of the instrumentation when off and on.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  [A34](CATALOGO.md#a34) · [R05](CATALOGO.md#r05) · [R20](CATALOGO.md#r20) · [R28](CATALOGO.md#r28) · [R40](CATALOGO.md#r40) · [R43](CATALOGO.md#r43) · [R46](CATALOGO.md#r46) · [R64](CATALOGO.md#r64)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R04) · [Index](#area0)

<a id="r05"></a>
### R05 · Inspect a game stutter down to the pass

Measurement · P1 · Proposal · Size L · diagnostics + Studio

**Starting point**  There are separate statistics and counters. The bad frame needs to be correlated with the decisions that preceded it.  
[`m11-m12/render/render.go`](../m11-m12/render/render.go)

**Work**  Create tracks for CPU, GPU, loading, GC and presentation. Export an excerpt with packet IDs, mode and internal size without private paths. Allow jumping to the first anomalous event.

**Acceptance**  Inject slow compilation, a simulation pause and GPU saturation in separate trials. A second developer identifies the three causes from the records.

**Depends on**  [R03](CATALOGO.md#r03) · [R04](CATALOGO.md#r04)  
**Directly unblocks**  —  
**Matrix references**  M5.1  
[Open in the dashboard](index.html#R05) · [Index](#area0)

<a id="r06"></a>
### R06 · Define who creates and who releases the window device

Devices · P1 · Investigate · Size L · platform + gpu + render

**Starting point**  Platform creates the window device. Render adopts the resources and checks the granted limits. The pinned API offers no public factory for a direct swap.  
[`m11-m12/render/window/window.go`](../m11-m12/render/window/window.go)

**Work**  Propose a creation interface with a contract for life cycle, adapter selection and thread. Prototype in an isolated branch. Keep the current adoption if the gain does not justify the change to Platform.

**Acceptance**  Demonstrate creation, partial failure, destruction, safe double close and recovery with and without a window. Record the technical decision and the ownership of each resource.

**Depends on**  [R01](CATALOGO.md#r01) · [B26](CATALOGO.md#b26)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R06) · [Index](#area0)

<a id="r07"></a>
### R07 · Prove parity between windowed and windowless runs

Devices · P1 · Validate · Size M · render + platform

**Starting point**  The test compares Vulkan limits and features. Xvfb and a physical card measure different aspects.  
[`m13-m16/trogon/cmd/internal/integration/vulkan_linux_test.go`](../m13-m16/trogon/cmd/internal/integration/vulkan_linux_test.go)

**Work**  Run on the same card and driver, with and without a window. Record IDs, limits, optional features, scale and presentation mode. Repeat after moving the window and recreating the surface.

**Acceptance**  TestVulkanWindowMatchesHeadless passes without being skipped. An adapter mismatch yields an inconclusive result. The restore keeps the device valid and without a silent fallback.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  [R11](CATALOGO.md#r11) · [R27](CATALOGO.md#r27)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R07) · [Index](#area0)

<a id="r08"></a>
### R08 · Certify Direct3D 12 on physical Windows

Devices · P0 · Validate · Size L · gpu + render

**Starting point**  HLSL was generated. That result does not demonstrate acceptance by the Windows compiler or pixel equality on the hardware.  
[`m11-m12/render/native_shader_test.go`](../m11-m12/render/native_shader_test.go)

**Work**  Run the explicit dx12 selection, without fallback, and compare WGSL and the SPIR-V path on WARP and a physical card in separate reports. Exercise compute, morphs, MSAA, and loss and return of focus.

**Acceptance**  TestDX12BuiltinParity and TestDX12CrossBitCount pass on the declared adapter. Keep images and debug layer errors. WARP does not close the physical task.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  [R13](CATALOGO.md#r13) · [R15](CATALOGO.md#r15)  
**Matrix references**  M7.9  
[Open in the dashboard](index.html#R08) · [Index](#area0)

<a id="r09"></a>
### R09 · Certify Metal on a physical Mac

Devices · P0 · Validate · Size L · gpu + render

**Starting point**  There is a history of leaks and limits on virtual Apple devices. The current state on real hardware remains without evidence.  
[`m13-m16/trogon/docs/upstream/1-metal-blockptr-leak.md`](../m13-m16/trogon/docs/upstream/1-metal-blockptr-leak.md)

**Work**  Run on Apple Silicon and compare the default path with the experimental one. Measure memory after cycles of creation, resizing, reloading and shutdown. Check bindings visible to more than one stage.

**Acceptance**  TestMetalBuiltinParity and TestMetalCrossBitCount pass. Memory stabilises after warm-up, without objects improperly left alive. Record the macOS version, chip and instruments.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  [R13](CATALOGO.md#r13)  
**Matrix references**  M7.9  
[Open in the dashboard](index.html#R09) · [Index](#area0)

<a id="r10"></a>
### R10 · Expand Vulkan coverage beyond RTX

Devices · P1 · Validate · Size L · render + QA

**Starting point**  There are local results on lavapipe and RTX 3070 Ti. Other vendors need evidence from the current revision.  
[`m13-m16/trogon/docs/platforms.md`](../m13-m16/trogon/docs/platforms.md)

**Work**  Repeat raster, transparency, compute, multidraw, texture compression and limits on integrated Intel and AMD. Record capability differences and choose the reduced path when necessary.

**Acceptance**  Each published cell includes model, driver, system, features, images and route result. No skipped test receives a pass mark.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R10) · [Index](#area0)

<a id="r11"></a>
### R11 · Cover real device and surface loss

Devices · P1 · Partial · Size L · render + platform

**Starting point**  The plugin rebuilds the renderer and preserves post-processing volumes. The recovery test injects failures.  
[`m11-m12/render/recover.go`](../m11-m12/render/recover.go)

**Work**  Extend to resume from suspend, monitor change, minimisation and an invalid surface. Regenerate derived resources, invalidate old handles and rebuild the resolution controller.

**Acceptance**  After recovery the world has the same hash, and materials, look and HUD return. Two consecutive failed attempts show the error screen without an infinite loop.

**Depends on**  [R07](CATALOGO.md#r07)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R11) · [Index](#area0)

<a id="r12"></a>
### R12 · Verify synchronisation between thumbnails and presentation

Devices · P1 · Validate · Size M · render + gpu

**Starting point**  Offscreen Vulkan submission protects the window image semaphores. There are more combinations of surface use than a trivial frame.  
[`m11-m12/render/wgpu/swapchain.go`](../m11-m12/render/wgpu/swapchain.go)

**Work**  Alternate pixel readback, upload, thumbnail, MSAA resolve, a window with no drawing, resize and presentation in the same queue. Enable validation layers in the lab.

**Acceptance**  No infinite wait, double presentation or synchronisation warning. Confirm that the semaphore is consumed only by the submission that uses the surface.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  —  
**Matrix references**  U1  
[Open in the dashboard](index.html#R12) · [Index](#area0)

<a id="r13"></a>
### R13 · Decide on promoting the SPIR-V path in the other backends

Shaders · P1 · Partial · Size M · render + shader

**Starting point**  The 62 built-in modules reach the HLSL and MSL writers. On DX12 and Metal the option remains experimental. Projects and reloads stay in WGSL.  
[`m11-m12/render/internal/builtinshader/compile.go`](../m11-m12/render/internal/builtinshader/compile.go)

**Work**  Compare cold compilation, number of variants, time to first image and native errors by GPU family. Define gradual activation per backend with a rollback option.

**Acceptance**  Change a backend's default only with images and costs accepted on it. An invalid reload keeps the last valid program and explains the file and line.

**Depends on**  [R08](CATALOGO.md#r08) · [R09](CATALOGO.md#r09)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R13) · [Index](#area0)

<a id="r14"></a>
### R14 · Remove the need to lower OpBitCount locally

Shaders · P2 · Partial · Size M · shader + render

**Starting point**  The expansion into integer operations covers the scalar u32 case used by morphs. Signed types or vectors still use the WGSL alternative.  
[`m11-m12/render/internal/builtinshader/bitcount.go`](../m11-m12/render/internal/builtinshader/bitcount.go)

**Work**  Add typed support to the shared reader and test width, sign and vectors. Compare modules before choosing between the local rule and the reader's version.

**Acceptance**  The type matrix passes in reading and in both writers. Compare the 65,600 inputs with a CPU reference and repeat the morph tests. Remove the local rule only after updating the versions.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R14) · [Index](#area0)

<a id="r15"></a>
### R15 · Investigate direct DXIL generation

Shaders · P2 · Investigate · Size XL · shader + gpu

**Starting point**  The GOGPU_DX12_DXIL option is independent of the translation to HLSL. The previous study failed in lighting and compute.  
[`m11-m12/render/docs/native-shaders.md`](../m11-m12/render/docs/native-shaders.md)

**Work**  Keep minimal examples of each failure and distinguish emission, validation and pipeline creation errors. Compare with the HLSL route and identify which cases justify keeping the experiment.

**Acceptance**  Publish the matrix by stage and a decision. Release the option for game use only with the corpus passing and an image test on Windows.

**Depends on**  [R08](CATALOGO.md#r08)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R15) · [Index](#area0)

<a id="r16"></a>
### R16 · Persist the pipeline cache with correct invalidation

Shaders · P1 · Partial · Size L · gpu + render

**Starting point**  The current sharing avoids recompiling identical sources within one renderer. This does not guarantee reuse after restarting the process.  
[`m11-m12/render/builtin_modules.go`](../m11-m12/render/builtin_modules.go)

**Work**  Evaluate the driver cache and serialisation support. Key by adapter, driver, compiler, expanded source, layout, formats and sampling. Write atomically and limit the size.

**Acceptance**  Measure the first scene cold and warm. A truncated file, a driver change and an include change recompile without closing the game. Record hits, discards and time saved.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  —  
**Matrix references**  U23, M6.7  
[Open in the dashboard](index.html#R16) · [Index](#area0)

<a id="r17"></a>
### R17 · Prepare variants before their first appearance

Shaders · P1 · Partial · Size M · render + assets

**Starting point**  PrewarmBuiltins covers default variants and can include the look variants. Optional materials and effects depend on the scene configuration.  
[`m11-m12/render/prewarm_test.go`](../m11-m12/render/prewarm_test.go)

**Work**  Capture combinations used during routes, generate a manifest per package and load within a budget before the next room. Do not precompile the Cartesian product of options.

**Acceptance**  An already warmed route does not compile in the frame that enters a room. An unexpected variant appears in the report with its origin and cost. Memory respects the limit defined for the trial.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  —  
**Matrix references**  M6.7  
[Open in the dashboard](index.html#R17) · [Index](#area0)

<a id="r18"></a>
### R18 · Reclaim resources from unloaded scenes

Memory · P1 · Partial · Size L · scenerender + assets

**Starting point**  The extractor itself notes that uploads without an instance can remain until shutdown.  
[`m11-m12/render/scenerender/plugin.go`](../m11-m12/render/scenerender/plugin.go)

**Work**  Count references from worlds, prefabs, previews and packets still in flight. Release after GPU confirmation, with a short tolerance for re-entry and cancellation.

**Acceptance**  Alternate two rooms and a preview for 100 proposed cycles. Resources return to the stable level, without using a released ID or losing data from an active view.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  [R19](CATALOGO.md#r19) · [R39](CATALOGO.md#r39)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R18) · [Index](#area0)

<a id="r19"></a>
### R19 · Manage texture and mip residency

Memory · P1 · Partial · Size L · render + assets

**Starting point**  The VRAM limit can already discard high mips during upload. Planning the return of detail according to use is still missing.  
[`m11-m12/render/render.go`](../m11-m12/render/render.go)

**Work**  Measure projected density, request levels gradually, prioritise main views and keep minimum mips. Control queues by bytes and avoid oscillation at the limit.

**Acceptance**  Move closer, move away and cross a portal with a tight budget. The texture improves when there is space, without repeated uploads at rest. Record temporary peak and residency.

**Depends on**  [R18](CATALOGO.md#r18)  
**Directly unblocks**  [R41](CATALOGO.md#r41) · [R42](CATALOGO.md#r42)  
**Matrix references**  U22, U22-budget, M4b.8, M7.2  
[Open in the dashboard](index.html#R19) · [Index](#area0)

<a id="r20"></a>
### R20 · Connect dynamic resolution to the application's measurement

Memory · P1 · Partial · Size M · render + SDK

**Starting point**  The controller operates at 50%, 75% and 100% of each dimension. The application still supplies the frame cost.  
[`m11-m12/render/dynamic_resolution.go`](../m11-m12/render/dynamic_resolution.go)

**Work**  Consume a valid sample after readback, excluding presentation wait and warm-up. Provide a budget and a ceiling, indicate the effective scale and restore manual mode when turned off.

**Acceptance**  Induce sustained load, a single spike and recovery. Only the first should lower quality stably. The scale rises according to the policy, without changing HUD, picking or simulation state.

**Depends on**  [R04](CATALOGO.md#r04)  
**Directly unblocks**  [R34](CATALOGO.md#r34) · [R65](CATALOGO.md#r65)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R20) · [Index](#area0)

<a id="r21"></a>
### R21 · Give volumes a representation in the scene

Post-processing · P1 · Integrate · Size M · core + render

**Starting point**  SetPostProcess receives a global look and volumes in memory. The demo builds everything in Go.  
[`m11-m12/render/postprocess.go`](../m11-m12/render/postprocess.go)

**Work**  Register a scene component with GUID, shape, parameters, weight, priority and transition. Store the transform in the world and define how to treat non-uniform scale and box rotation. Keep schema_version 1.

**Acceptance**  A box, a sphere, a disabled volume and extreme parameters save and reopen. An ambiguous shape, a non-finite number and an out-of-range property generate an error naming the entity and preserve the document.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  [R22](CATALOGO.md#r22)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R21) · [Index](#area0)

<a id="r22"></a>
### R22 · Extract volumes without contaminating worlds and cameras

Post-processing · P1 · Integrate · Size L · scenerender + render

**Starting point**  PostProcessAt samples by position, but the configured list belongs to the renderer. Studio, game and thumbnail can share the device.  
[`m11-m12/render/scenerender/plugin.go`](../m11-m12/render/scenerender/plugin.go)

**Work**  Separate the sets by world and view in the extracted packet. Sort by priority and a persistent tie-break. Copy on publish, reuse buffers when the revision does not change and handle a camera without a volume.

**Acceptance**  Two overlapping scenes at identical coordinates keep distinct treatments. Reordering entities does not change the image. Removing a volume or leaving Play clears only the affected set.

**Depends on**  [R21](CATALOGO.md#r21)  
**Directly unblocks**  [R23](CATALOGO.md#r23) · [R24](CATALOGO.md#r24) · [R62](CATALOGO.md#r62)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R22) · [Index](#area0)

<a id="r23"></a>
### R23 · Edit the volume directly in Studio

Post-processing · P1 · Proposal · Size L · editor

**Starting point**  The demo scene changes colours at runtime. Tools for the author to position and review these areas are missing.  
[`m11-m12/editor/studio/viewport.go`](../m11-m12/editor/studio/viewport.go)

**Work**  Create an add command, an outline of the inner area and transition zone, size handles and numeric fields. Show affected cameras, final weight and a temporary comparison button. Integrate keyboard, screen reader and journal.

**Acceptance**  Create a cold box and a warm sphere without code. Continuous dragging results in a single undo. Compare, save, close, reopen and repeat the route without unexpected differences.

**Depends on**  [R22](CATALOGO.md#r22) · [A01](CATALOGO.md#a01)  
**Directly unblocks**  [R24](CATALOGO.md#r24) · [R25](CATALOGO.md#r25)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R23) · [Index](#area0)

<a id="r24"></a>
### R24 · Prove the transition in motion and in capture

Post-processing · P1 · Validate · Size M · QA + render

**Starting point**  There are checks for pixels, borders, overlap, prewarm and restore. The three demo PNGs use fixed grids on the same camera.  
[`m11-m12/render/postprocess_test.go`](../m11-m12/render/postprocess_test.go)

**Work**  Record a sampled route from outside to inside the region, including the box corner, the sphere centre and a tie. Repeat in software and Vulkan with FXAA and reduced scale.

**Acceptance**  Compare interpolated values with an independent reference for weights 0, 0.5 and 1. The reverse route matches, the HUD does not change and turning the effect off restores the reference bytes on the same device.

**Depends on**  [R22](CATALOGO.md#r22) · [R23](CATALOGO.md#r23)  
**Directly unblocks**  [R65](CATALOGO.md#r65)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R24) · [Index](#area0)

<a id="r25"></a>
### R25 · Reuse colour profiles and override fields

Post-processing · P2 · Proposal · Size M · editor + assets

**Starting point**  Each current volume replaces the complete look according to its weight, including parameters equal to zero.  
[`m11-m12/render/postprocess.go`](../m11-m12/render/postprocess.go)

**Work**  Introduce a profile shared by GUID with explicit per-property overrides, a preview and a command to restore inheritance. Define neutral colour and the editing cycle for missing references.

**Acceptance**  Two environments share contrast. One overrides only the saturation. Editing the profile updates both without undoing the exception, and removing the profile shows the correct diagnostic.

**Depends on**  [R23](CATALOGO.md#r23)  
**Directly unblocks**  [R26](CATALOGO.md#r26)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R25) · [Index](#area0)

<a id="r26"></a>
### R26 · Import colour transform tables

Post-processing · P2 · Proposal · Size L · assets + render

**Starting point**  The current correction is parametric with luminance ranges. Productions may need a transform prepared outside the engine.  
[`m11-m12/render/shaders/grade.wgsl`](../m11-m12/render/shaders/grade.wgsl)

**Work**  Define the domain and colour space, supported size and axis order of a 3D LUT. Validate on import, provide for a flattened texture on limited backends and adjust intensity.

**Acceptance**  The identity table preserves the ramp within the recorded tolerance. A channel-swap table matches a CPU reference. Malformed input does not replace the last version.

**Depends on**  [R25](CATALOGO.md#r25)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R26) · [Index](#area0)

<a id="r27"></a>
### R27 · Define an end-to-end HDR output chain

Post-processing · P2 · Proposal · Size XL · platform + render

**Starting point**  There is an internal HDR target and a conversion for presentation. This step does not certify HDR output on a monitor.  
[`m11-m12/render/shaders/post.wgsl`](../m11-m12/render/shaders/post.wgsl)

**Work**  Negotiate the surface format and space. Map luminance, interface white, metadata and SDR fallback per monitor. Handle display changes and captures separately.

**Acceptance**  Calibrate on a compatible monitor and check black and clipping patterns, legibility and SDR capture. On returning to an SDR monitor, the scene is not washed out and the interface is not blown out.

**Depends on**  [R07](CATALOGO.md#r07)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R27) · [Index](#area0)

<a id="r28"></a>
### R28 · Extend exposure and the physical camera

Post-processing · P2 · Partial · Size L · render + editor

**Starting point**  The lens already meters exposure on a grid, smooths adaptation and uses focus and aperture. Low mode removes depth of field.  
[`m11-m12/render/lens.go`](../m11-m12/render/lens.go)

**Work**  Evaluate a histogram with percentiles, a metering mask, exposure lock and transition after a cut. Show focus and the sharp zone in the viewfinder, preserving the current option at low cost.

**Acceptance**  Enter and leave a room with a bright window. Measure adaptation without oscillation and the response to a single intense pixel. The lock holds EV, and one camera does not use another's history.

**Depends on**  [R04](CATALOGO.md#r04)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R28) · [Index](#area0)

<a id="r29"></a>
### R29 · Identify the history of each view

Temporal · P1 · Proposal · Size L · render + core

**Starting point**  The depth pyramid uses visibility history. The temporal identity of the camera image still needs to be defined.  
[`m11-m12/render/targets.go`](../m11-m12/render/targets.go)

**Work**  Introduce a stable ID per camera and target, previous matrices without jitter and an invalidation reason. Handle cut, teleport, world change, abrupt zoom, resize and device loss.

**Acceptance**  Swapping the order of two views in consecutive frames does not mix histories. Pausing, going back in time and changing resolution do not reuse invalid data. Record discard reasons.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  [A28](CATALOGO.md#a28) · [R30](CATALOGO.md#r30) · [R45](CATALOGO.md#r45) · [R46](CATALOGO.md#r46) · [R52](CATALOGO.md#r52) · [R62](CATALOGO.md#r62)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R29) · [Index](#area0)

<a id="r30"></a>
### R30 · Generate motion vectors for the camera and rigid objects

Temporal · P1 · Proposal · Size L · render + core

**Starting point**  Reconstruction needs to locate where a visible point was in the previous frame, including when the object moves with the camera still.  
[`m11-m12/render/shaders/mesh.wgsl`](../m11-m12/render/shaders/mesh.wgsl)

**Work**  Define conventions for sign, unit, reversed depth and internal scale. Store previous transforms by instance identity. Describe background, new object and invisible surface.

**Acceptance**  A static scene gives a zero vector. A known translation of eight pixels recovers direction and magnitude. Camera movement and object movement cancel out in the designed case. Display the vector map.

**Depends on**  [R29](CATALOGO.md#r29)  
**Directly unblocks**  [R31](CATALOGO.md#r31) · [R32](CATALOGO.md#r32)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R30) · [Index](#area0)

<a id="r31"></a>
### R31 · Correct the velocity of skin, morphs and vegetation

Temporal · P2 · Proposal · Size L · render + animation

**Starting point**  The displacement of an animated vertex cannot be deduced from the rigid matrix. Skinning and morphs are already applied to the current geometry.  
[`m11-m12/render/shaders/skin.wgsl`](../m11-m12/render/shaders/skin.wgsl)

**Work**  Preserve previous palettes and weights with a memory limit. Reproduce the same deformation as the colour pass. Mark topology changes and instances without previous state as invalid.

**Acceptance**  With a fixed camera and a talking character, lips, wrists and fabric have local motion. The LOD change does not throw vectors across the screen. Measure cost per character in the close-up and in the crowd.

**Depends on**  [R30](CATALOGO.md#r30)  
**Directly unblocks**  [R33](CATALOGO.md#r33) · [R35](CATALOGO.md#r35)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R31) · [Index](#area0)

<a id="r32"></a>
### R32 · Implement temporal antialiasing at native resolution

Temporal · P2 · Proposal · Size XL · render

**Starting point**  The reference offers FXAA and MSAA. Neither of these modes accumulates colour samples from previous frames.  
[`m11-m12/render/antialias_test.go`](../m11-m12/render/antialias_test.go)

**Work**  Add deterministic jitter, velocity reprojection and depth rejection. Clamp the history by the neighbourhood and exclude the HUD. Use native resolution first and preserve the spatial mode as a safe fallback.

**Acceptance**  Compare sequences of fine grids, 3D text and an object crossing a doorway with a supersampled reference. Quantify flicker and persistence after occlusion. The first frame after a cut does not show the previous scene.

**Depends on**  [R30](CATALOGO.md#r30)  
**Directly unblocks**  [R33](CATALOGO.md#r33) · [R34](CATALOGO.md#r34)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R32) · [Index](#area0)

<a id="r33"></a>
### R33 · Handle pixels without reliable history

Temporal · P2 · Proposal · Size L · render + effects

**Starting point**  Glass, sparks and emissive surfaces can change colour without corresponding to the motion of the opaque surface.  
[`m11-m12/render/shaders/particle.wgsl`](../m11-m12/render/shaders/particle.wgsl)

**Work**  Produce a reactivity and confidence mask for particles, reflections, hair and variable lighting. Combine it with disocclusion rejection and visualise the accepted weight.

**Acceptance**  An extinguished spark leaves no persistent trail. A moving face does not lose detail in the mouth. Record a comparison with the mask on and off and the fill cost.

**Depends on**  [R31](CATALOGO.md#r31) · [R32](CATALOGO.md#r32) · [A33](CATALOGO.md#a33)  
**Directly unblocks**  [R34](CATALOGO.md#r34)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R33) · [Index](#area0)

<a id="r34"></a>
### R34 · Reconstruct the image at output resolution

Temporal · P2 · Proposal · Size XL · render

**Starting point**  The current dynamic resolution varies the number of internal pixels. The current upscaling does not reconstruct detail with samples from previous frames.  
[`m11-m12/render/dynamic_resolution.go`](../m11-m12/render/dynamic_resolution.go)

**Work**  Separate the native-resolution history from the internal raster, adapt jitter and filters to the scale and invalidate regions without samples. Measure sharpness without accentuating halos and keep the UI native.

**Acceptance**  Run 100→75→50→100% transitions in a pan, a cut and a static scene. Compare quality, memory and time with spatial scaling and a native frame. Without valid history, fall back safely to the spatial filter.

**Depends on**  [R20](CATALOGO.md#r20) · [R32](CATALOGO.md#r32) · [R33](CATALOGO.md#r33)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R34) · [Index](#area0)

<a id="r35"></a>
### R35 · Velocity-based motion blur

Temporal · P2 · Proposal · Size L · render + camera

**Starting point**  The focus effect follows distance. Motion blur requires a trajectory and an exposure interval.  
[`m11-m12/render/lens.go`](../m11-m12/render/lens.go)

**Work**  Configure shutter, intensity and sample ceiling. Reject background behind foreground by depth, keep the HUD sharp and disable during pause and cut.

**Acceptance**  A moving object blurs only in the direction of displacement. A still frame or a zero shutter keeps the reference. Verify at two frame rates and with the accessibility option turning the effect off.

**Depends on**  [R31](CATALOGO.md#r31)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R35) · [Index](#area0)

<a id="r36"></a>
### R36 · Measure correct culling in adverse scenes

Geometry · P1 · Validate · Size M · render + Waterworks

**Starting point**  In corridor 6, 95.3% of 42,074 meshlets were culled with pixels preserved. The target for this case is at least 70%.  
[`m11-m12/render/lod_test.go`](../m11-m12/render/lod_test.go)

**Work**  Repeat on the candidate revision with a lateral route, fast turn, opening doors, a very close camera and multiple views. Separate culling by frustum, face and occlusion.

**Acceptance**  In the official case, compare each pixel with occlusion turned off and record the threshold. In the variations, no visible geometry disappears. Publish counts and verify the path without multidraw.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  [R37](CATALOGO.md#r37) · [R38](CATALOGO.md#r38) · [R41](CATALOGO.md#r41)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R36) · [Index](#area0)

<a id="r37"></a>
### R37 · Cull deformed parts without cutting the character

Geometry · P2 · Partial · Size L · render + animation

**Starting point**  Meshes with skinning or morphs use expanded bounds and may be drawn whole. This protects the result at the price of more GPU work.  
[`m11-m12/render/morph.go`](../m11-m12/render/morph.go)

**Work**  Calculate conservative envelopes per vertex group and joint list. Re-evaluate bounds for extreme weights, negative poses and LOD. Fall back to drawing the whole mesh when in doubt.

**Acceptance**  Sweep extreme poses against drawing without culling, including shadow and selection. No pixel or extremity disappears, and the triangle savings exceed the cost of the calculation in the target scene.

**Depends on**  [R36](CATALOGO.md#r36)  
**Directly unblocks**  [R47](CATALOGO.md#r47)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R37) · [Index](#area0)

<a id="r38"></a>
### R38 · Generate triangle cluster hierarchies in the bake

Geometry · P2 · Proposal · Size XL · assets + render

**Starting point**  There are already levels of detail and meshlets. The next step is a representation that allows only the necessary parts of the mesh to be refined.  
[`m11-m12/render/lod.go`](../m11-m12/render/lod.go)

**Work**  Group triangles spatially, calculate geometric error, simplify while preserving borders and materials, and generate small pages with fallback parents. Start with rigid meshes.

**Acceptance**  The same file generates the same hierarchy in two clean trees. Validate errors, borders and material per cluster. The coarsest representation alone draws the whole object.

**Depends on**  [R36](CATALOGO.md#r36)  
**Directly unblocks**  [R39](CATALOGO.md#r39)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R38) · [Index](#area0)

<a id="r39"></a>
### R39 · Load geometry pages within a budget

Geometry · P2 · Proposal · Size XL · assets + render

**Starting point**  LODs and visibility resolve what to draw. Partial residency needs its own cycle of requests, cancellation and release.  
[`m11-m12/render/scenerender/uploads.go`](../m11-m12/render/scenerender/uploads.go)

**Work**  Use a queue by projected importance, keep parents until children are complete, cancel old requests and recycle only after GPU release. Define a temporary memory quota.

**Acceptance**  With a cache smaller than the data set, teleport and return without holes or overflow. Measure latency until detail arrives, peak memory and pages discarded without use.

**Depends on**  [R18](CATALOGO.md#r18) · [R38](CATALOGO.md#r38)  
**Directly unblocks**  [R40](CATALOGO.md#r40) · [R51](CATALOGO.md#r51)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R39) · [Index](#area0)

<a id="r40"></a>
### R40 · Select virtual detail by screen-space error

Geometry · P3 · Proposal · Size XL · render + gpu

**Starting point**  There is a compute path for culling. A paged hierarchy requires choosing a consistent set of nodes for each view.  
[`m11-m12/render/shaders/cull.wgsl`](../m11-m12/render/shaders/cull.wgsl)

**Work**  Traverse the hierarchy by projected error, emit indirect commands and feed back page misses. Respect buffer capacity and use conventional selection on limited adapters.

**Acceptance**  Continuous distance variation without cracks or duplication of parents and children. Compare silhouette and cost with conventional LOD. Keep the option off where it is more expensive.

**Depends on**  [R39](CATALOGO.md#r39) · [R04](CATALOGO.md#r04)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R40) · [Index](#area0)

<a id="r41"></a>
### R41 · Reduce the cost of distant districts and foliage

Geometry · P2 · Proposal · Size L · worlds + render

**Starting point**  The cost in an open world also depends on small objects, masked transparency and calls per material.  
[`m11-m12/render/lod.go`](../m11-m12/render/lod.go)

**Work**  Create aggregate representations per cell and grouped instances. If the content changes, invalidate only the affected aggregates. Separate distant drawing from game collisions.

**Acceptance**  Cross a cell boundary in both directions. No duplicate objects, a reduced draw count in the distant view, and collision and hashes unchanged.

**Depends on**  [R19](CATALOGO.md#r19) · [R36](CATALOGO.md#r36)  
**Directly unblocks**  [R42](CATALOGO.md#r42)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R41) · [Index](#area0)

<a id="r42"></a>
### R42 · Evaluate virtual terrain textures

Geometry · P3 · Proposal · Size XL · assets + worlds + render

**Starting point**  Mipmaps reduce the resolution of the whole resource. Extensive terrains may justify finer spatial residency.  
[`m11-m12/render/shaders/material.wgsl`](../m11-m12/render/shaders/material.wgsl)

**Work**  Test tile-based paging with a margin for filtering, an always-resident top page, demand feedback and a cache per format. Compare with an atlas and mip streaming.

**Acceptance**  Record memory, misses, fill and quality in fast flight. Check seams at biome borders. Discard the proposal if its cost does not improve on the simple solution.

**Depends on**  [R19](CATALOGO.md#r19) · [R41](CATALOGO.md#r41)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R42) · [Index](#area0)

<a id="r43"></a>
### R43 · Build a reference gallery for light and materials

Lighting · P1 · Validate · Size M · render + art

**Starting point**  Lighting evaluates materials with direct sources and environment. A pleasing frame does not isolate errors of energy or scale.  
[`m11-m12/render/shaders/pbr.wgsl`](../m11-m12/render/shaders/pbr.wgsl)

**Work**  Set up a sphere of varying roughness, a diffuse box with a red wall, metal, glass and an exterior. Freeze exposure and separate irradiance, specular, shadow and composition.

**Acceptance**  Keep linear values at fixed points, captioned images, a simple analytic model and time per pass. Doubling the direct source doubles its linear contribution before tone mapping.

**Depends on**  [R04](CATALOGO.md#r04)  
**Directly unblocks**  [B45](CATALOGO.md#b45) · [R44](CATALOGO.md#r44) · [R47](CATALOGO.md#r47) · [R48](CATALOGO.md#r48) · [R49](CATALOGO.md#r49) · [R52](CATALOGO.md#r52) · [R53](CATALOGO.md#r53) · [R56](CATALOGO.md#r56) · [R57](CATALOGO.md#r57) · [R58](CATALOGO.md#r58) · [R61](CATALOGO.md#r61) · [R63](CATALOGO.md#r63)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R43) · [Index](#area0)

<a id="r44"></a>
### R44 · Update irradiance when lights and doors move

Lighting · P2 · Partial · Size L · render + worlds

**Starting point**  The renderer sends a versioned irradiance volume to the GPU. The version allows the static data to be reused.  
[`m11-m12/render/gi.go`](../m11-m12/render/gi.go)

**Work**  Mark regions affected by changes to geometry, emissive materials or light. Stagger probe updates by importance, with a work ceiling and an age visualisation.

**Acceptance**  Opening a door lights the neighbouring room. Closing it removes the indirect light within the configured time. A still camera and a motionless scene stop updating probes.

**Depends on**  [R43](CATALOGO.md#r43)  
**Directly unblocks**  [R45](CATALOGO.md#r45)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R44) · [Index](#area0)

<a id="r45"></a>
### R45 · Contain indirect light leaking and stabilise transitions

Lighting · P2 · Proposal · Size L · render

**Starting point**  The initial volume is the reference for comparing the proposed dynamic solution.  
[`m11-m12/render/shaders/lit.wgsl`](../m11-m12/render/shaders/lit.wgsl)

**Work**  Weight probes by visibility, distance, normal and confidence. Relocate samples inside walls. Invalidate the history on teleport, level change or cut.

**Acceptance**  In two separate boxes, measure luminance on the dark face, noise over time and delay after turning on the light. The solution reduces leaking compared with simple interpolation without erasing the opening.

**Depends on**  [R44](CATALOGO.md#r44) · [R29](CATALOGO.md#r29)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R45) · [Index](#area0)

<a id="r46"></a>
### R46 · Combine screen-space reflections, probes and tracing

Lighting · P2 · Proposal · Size L · render

**Starting point**  There are environment maps and a compute ray path. A surface can reflect content outside the screen.  
[`m11-m12/render/env.go`](../m11-m12/render/env.go)

**Work**  Trace in the hierarchical depth and calculate confidence by thickness, roughness and edge. Resolve misses with a local probe or a ray according to the profile. Display the origin per pixel.

**Acceptance**  Moving a column out of frame does not abruptly zero its reflection. Record the error at the edge, the coverage of each source and the cost against the control mirror.

**Depends on**  [R04](CATALOGO.md#r04) · [R29](CATALOGO.md#r29)  
**Directly unblocks**  [R48](CATALOGO.md#r48) · [R60](CATALOGO.md#r60) · [R63](CATALOGO.md#r63)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R46) · [Index](#area0)

<a id="r47"></a>
### R47 · Include deformed characters in the rays

Lighting · P2 · Partial · Size L · render + animation

**Starting point**  Compute tracing ignores instances with skinning or morphs.  
[`m11-m12/render/raytrace.go`](../m11-m12/render/raytrace.go)

**Work**  Compare an articulated proxy, updating the tree bounds and partial rebuilding from deformed vertices. Estimate the cost per nearby character and expose quality drops.

**Acceptance**  An animated hand occludes the light and appears in the mirror in the correct pose. The economy mode indicates how many objects used a proxy. The rigid scenario keeps its result.

**Depends on**  [R37](CATALOGO.md#r37) · [R43](CATALOGO.md#r43)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R47) · [Index](#area0)

<a id="r48"></a>
### R48 · Evaluate hardware ray queries

Lighting · P3 · Investigate · Size XL · GPU + render

**Starting point**  The compute path uses two-level acceleration trees and offers a portable reference.  
[`m11-m12/render/raytrace.go`](../m11-m12/render/raytrace.go)

**Work**  Measure availability in the GPU library, build and update cost, compaction and support per adapter. Isolate the extension behind an option detected at runtime.

**Acceptance**  Compare hits from a frozen set of rays, total time and memory on two GPU classes. Without the capability, the same scene opens with portable tracing. Archive the decision if the gain is not worthwhile.

**Depends on**  [R43](CATALOGO.md#r43) · [R46](CATALOGO.md#r46)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R48) · [Index](#area0)

<a id="r49"></a>
### R49 · Make light and shadow saturation predictable

Lighting · P1 · Partial · Size M · render

**Starting point**  The selection limits lights and reserves more faces for a point source than for a spotlight.  
[`m11-m12/render/lights.go`](../m11-m12/render/lights.go)

**Work**  Expose counts per region, selection, exclusion reason and occupied faces. Apply a stable tie-break and test a transition zone for lights near the cutoff.

**Acceptance**  Test limit minus one, limit and limit plus one. Permuting inputs preserves the equivalent selection. A still camera does not alternate shadows between tied sources.

**Depends on**  [R43](CATALOGO.md#r43)  
**Directly unblocks**  [R50](CATALOGO.md#r50)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R49) · [Index](#area0)

<a id="r50"></a>
### R50 · Stabilise shadows in motion and at long distance

Lighting · P2 · Partial · Size L · render

**Starting point**  There are sun cascades, bias adjustment and local shadows. Range and cost affect the crowd.  
[`m11-m12/render/shaders/shadow.wgsl`](../m11-m12/render/shaders/shadow.wgsl)

**Work**  Snap the projection to the texel grid, blend the border, calibrate bias by slope and allow a filter per profile. Produce an overlay of cascades and effective resolution.

**Acceptance**  Traverse a ramp with a thin fence and feet in contact. Measure displacement, flicker and loss of contact at the limit of each cascade, with the same map budget.

**Depends on**  [R49](CATALOGO.md#r49)  
**Directly unblocks**  [R51](CATALOGO.md#r51)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R50) · [Index](#area0)

<a id="r51"></a>
### R51 · Prototype on-demand paged shadows

Lighting · P3 · Investigate · Size XL · render + GPU

**Starting point**  The current path distributes a finite number of maps. The need for pages must be measured in a dense district.  
[`m11-m12/render/lights.go`](../m11-m12/render/lights.go)

**Work**  Project demand from depth, allocate pages with a fixed limit, and invalidate by object and light. Keep a coarse representation when pages run short.

**Acceptance**  In a still scene, the second capture reuses pages. Moving an occluder invalidates the correct region. Under pressure, no area is left without shadow because of an allocation failure. Compare with R50.

**Depends on**  [R50](CATALOGO.md#r50) · [R39](CATALOGO.md#r39)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R51) · [Index](#area0)

<a id="r52"></a>
### R52 · Scatter light in local volumetric fog

Atmosphere · P2 · Proposal · Size L · render + art

**Starting point**  The current fog depends on height and considers the sun. The first component in the world prevails.  
[`m11-m12/render/shaders/fog.wgsl`](../m11-m12/render/shaders/fog.wgsl)

**Work**  Accumulate local density in a camera grid, integrate scattering from lights with shadows, composite in depth and limit history at disocclusions.

**Acceptance**  A flashlight shines through the fog only in the defined room. A wall interrupts the beam, and the camera cut clears the trail. The basic profile reproduces the current fog.

**Depends on**  [R29](CATALOGO.md#r29) · [R43](CATALOGO.md#r43)  
**Directly unblocks**  [R54](CATALOGO.md#r54)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R52) · [Index](#area0)

<a id="r53"></a>
### R53 · Synchronise sky, exposure and solar cycle

Atmosphere · P2 · Proposal · Size L · render + worlds

**Starting point**  The sky is drawn separately. A change of time also needs to reach the lighting and the probes.  
[`m11-m12/render/shaders/sky.wgsl`](../m11-m12/render/shaders/sky.wgsl)

**Work**  Define simulation time, sun direction, turbidity and amortised updating of the environment maps. Record dawn, noon and dusk with the same clock.

**Acceptance**  Restoring a time of day recovers the corresponding direction, shadow and sky. Passing through midnight is continuous, and pausing the simulation does not move the sun.

**Depends on**  [R43](CATALOGO.md#r43)  
**Directly unblocks**  [R54](CATALOGO.md#r54)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R53) · [Index](#area0)

<a id="r54"></a>
### R54 · Experiment with clouds with shadow and regional weather

Atmosphere · P3 · Investigate · Size XL · render + art

**Starting point**  This stage starts from the sky and the fog. The cost of very large volumes needs to be demonstrated.  
[`m11-m12/render/shaders/sky.wgsl`](../m11-m12/render/shaders/sky.wgsl)

**Work**  Compare textured layers with ray marching at reduced resolution. Derive wind and coverage from a common field without letting frame time change the simulation.

**Acceptance**  Two routes with the same time and seed meet the same weather front. Measure noise at the horizon, shadow delay, VRAM and cost in the worst framing. Preserve the simple sky.

**Depends on**  [R52](CATALOGO.md#r52) · [R53](CATALOGO.md#r53)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R54) · [Index](#area0)

<a id="r55"></a>
### R55 · Apply morphs to materials with their own shader

Materials · P1 · Partial · Size L · render + materials

**Starting point**  The default path deforms before skinning. The custom material draws the base shape.  
[`m11-m12/render/morph.go`](../m11-m12/render/morph.go)

**Work**  Share the vertex contract between default and custom programs. Validate the attributes and signal incompatibility before swapping the pipeline.

**Acceptance**  Compare silhouette, selection, depth, shadow and probe at negative, zero and positive weights. An invalid shader keeps the last working version.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  [R57](CATALOGO.md#r57)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R55) · [Index](#area0)

<a id="r56"></a>
### R56 · Offer material layers with cost limits

Materials · P2 · Proposal · Size L · render + editor

**Starting point**  Material evaluation serves as the basis for the authoring graph. Composing several layers multiplies variants.  
[`m11-m12/render/shaders/material.wgsl`](../m11-m12/render/shaders/material.wgsl)

**Work**  Define typed inputs for base, normal, clear coat and mask. Share samples, eliminate constant branches and show the estimated cost before compiling.

**Acceptance**  Reopening a wet paint surface preserves the result in Studio and in the game. A layer with zero weight generates the control image. Excess resources point to the node.

**Depends on**  [R43](CATALOGO.md#r43) · [A03](CATALOGO.md#a03)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R56) · [Index](#area0)

<a id="r57"></a>
### R57 · Differentiate skin, eyes, hair and fabric by distance

Materials · P2 · Proposal · Size L · render + characters

**Starting point**  The crowd trial and the morphs provide a pose reference. Material quality needs separate evaluation.  
[`m11-m12/render/shaders/pbr.wgsl`](../m11-m12/render/shaders/pbr.wgsl)

**Work**  Experiment with screen-space skin diffusion, corneal reflection, hair strand anisotropy and fabric sheen. Provide for a simplified representation and a transition by projected size.

**Acceptance**  A reviewer compares profile, backlight and turn under three lights. Record the cost of one face and of one hundred figures. The hair silhouette remains consistent during the switch.

**Depends on**  [R43](CATALOGO.md#r43) · [R55](CATALOGO.md#r55)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R57) · [Index](#area0)

<a id="r58"></a>
### R58 · Order translucency and resolve refraction

Materials · P2 · Partial · Size L · render

**Starting point**  Additive particles, transparencies and opaque surfaces need to combine in a defined order.  
[`m11-m12/render/passes.go`](../m11-m12/render/passes.go)

**Work**  Separate transmission from additive colour. Compare per-object sorting with weighted accumulation, limit displacement at the edges and preserve the depth of opaque surfaces.

**Acceptance**  Crossed panes of glass, water and smoke do not disappear when the creation order changes. The background does not leak over an occluder. Record the error against the known sorted composition.

**Depends on**  [R43](CATALOGO.md#r43)  
**Directly unblocks**  [R60](CATALOGO.md#r60)  
**Matrix references**  M3.12  
[Open in the dashboard](index.html#R58) · [Index](#area0)

<a id="r59"></a>
### R59 · Choose decal receivers and channels

Materials · P1 · Partial · Size M · render + editor

**Starting point**  A projection hits any surface in the box, including a passing character.  
[`m11-m12/render/shaders/decal.wgsl`](../m11-m12/render/shaders/decal.wgsl)

**Work**  Add a receiver mask, colour, normal and roughness channels, priority and a visualisation of the limit per view. Preserve the behaviour of old scenes in the same format.

**Acceptance**  A floor mark ignores the foot and changes only the chosen channel. Overlapping and excess decals have a stable order, a count and a warning in Studio.

**Depends on**  [R01](CATALOGO.md#r01)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R59) · [Index](#area0)

<a id="r60"></a>
### R60 · Draw water with consistent depth and banks

Materials · P2 · Proposal · Size L · render + worlds

**Starting point**  A generated watercourse needs a representation that meets the bank and follows the levels of detail.  
[`m11-m12/render/shaders/lit.wgsl`](../m11-m12/render/shaders/lit.wgsl)

**Work**  Generate a surface strip, flow direction and distance to the edge. Connect absorption, reflection, foam and the submerged plane to the height shared with the world.

**Acceptance**  Crossing two cells shows continuous flow. Passing through the water plane changes visibility without a hole at the horizon. The basic profile works without screen-space reflections.

**Depends on**  [R46](CATALOGO.md#r46) · [R58](CATALOGO.md#r58) · [W21](CATALOGO.md#w21)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R60) · [Index](#area0)

<a id="r61"></a>
### R61 · Integrate particles with depth of field and shadows

Effects · P2 · Partial · Size L · render + VFX

**Starting point**  Billboards do not cast shadows, and the lens uses the distance of the surface behind them.  
[`m11-m12/render/shaders/particle.wgsl`](../m11-m12/render/shaders/particle.wgsl)

**Work**  After contact softening, experiment with opacity-weighted depth and a simplified shadow for dense emitters. Ignore additive sparks where appropriate.

**Acceptance**  With focus alternating between smoke and background, the correct layer loses sharpness. Repeat on the low profile without depth of field. Measure the cost for one and for several emitters.

**Depends on**  [A33](CATALOGO.md#a33) · [R43](CATALOGO.md#r43)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R61) · [Index](#area0)

<a id="r62"></a>
### R62 · Define the lens and resolution of secondary captures

Capture · P2 · Partial · Size M · render + camera

**Starting point**  Captures receive fog and decals but omit the lens. A light probe and a film camera have different uses.  
[`m11-m12/render/README.md`](../m11-m12/render/README.md)

**Work**  Separate radiometric capture from final capture. Opt for a dedicated lens, profile and history when recording a game camera, and keep probes linear.

**Acceptance**  A secondary camera exports the same final composition as the equivalent view. Probes receive no grain or vignette. Capturing does not change the exposure of the main screen.

**Depends on**  [R22](CATALOGO.md#r22) · [R29](CATALOGO.md#r29)  
**Directly unblocks**  [A30](CATALOGO.md#a30)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R62) · [Index](#area0)

<a id="r63"></a>
### R63 · Build an offline reference to evaluate quality

Capture · P3 · Investigate · Size XL · render + tools

**Starting point**  The analytic reference covers simple materials. Complex indirect transport calls for an additional reference.  
[`m11-m12/render/raytrace.go`](../m11-m12/render/raytrace.go)

**Work**  Evaluate a small-scale progressive integrator or exporting the scene to a reference integrator. Fix seed, samples, units and linear space.

**Acceptance**  The error converges on a known diffuse box and mirror. The report shows the difference by region, statistical deviation and cost. No new dependency is required in the game.

**Depends on**  [R43](CATALOGO.md#r43) · [R46](CATALOGO.md#r46)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R63) · [Index](#area0)

<a id="r64"></a>
### R64 · Inspect pass dependencies and transient memory

Diagnostics · P1 · Partial · Size L · render + tools

**Starting point**  Targets depend on size and configuration. Advanced effects add reads and overlapping lifetimes.  
[`m11-m12/render/targets.go`](../m11-m12/render/targets.go)

**Work**  Declare reads, writes, format, size and duration per pass. Detect read before write, cycles and unsafe overlap. Only then test memory reuse.

**Acceptance**  Export a resource timeline with predicted and measured peak. An invalid graph points to the two passes involved. Reuse preserves pixels on resize and capture.

**Depends on**  [R04](CATALOGO.md#r04)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#R64) · [Index](#area0)

<a id="r65"></a>
### R65 · Deliver explainable quality profiles to the player

Diagnostics · P1 · Integrate · Size M · render + UI

**Starting point**  The internal resolution varies and some effects already depend on the preset. The controls still need to be brought together in a policy tested in the application.  
[`m11-m12/render/docs/dynamic-resolution.md`](../m11-m12/render/docs/dynamic-resolution.md)

**Work**  Combine profiles, actual capabilities and preferences for sharpness, grain, flashes and motion. Show the effective value and the reason for each reduction, with restoration of default values.

**Acceptance**  Saving and reopening the profile on a weaker adapter produces a valid configuration, sharp text and preserved comfort effects. The UI remains usable with minimum internal rendering.

**Depends on**  [R20](CATALOGO.md#r20) · [R24](CATALOGO.md#r24)  
**Directly unblocks**  [B47](CATALOGO.md#b47)  
**Matrix references**  M3.13  
[Open in the dashboard](index.html#R65) · [Index](#area0)

<a id="r66"></a>
### R66 · Repeat the visual crowd trial and record VRAM

Characters · P1 · Validate · Size M · render + QA

**Starting point**  The existing trial records times and 380 MiB of GPU heap in both scenes. Review transitions on video and check total graphics memory use.  
[`m13-m16/trogon/cmd/internal/crowd`](../m13-m16/trogon/cmd/internal/crowd)

**Work**  Capture an identical route with one face and with one hundred people, change distance slowly, and record joints, update, triangles, shadows and graphics memory per level.

**Acceptance**  Publish times, process heap, GPU heap and total VRAM with the definition of each counter. A reviewer signs off the comparison of eyes, arms, feet and shadows or opens a regression with the exact frame and distance.

**Depends on**  [R01](CATALOGO.md#r01) · [B06](CATALOGO.md#b06) · [B18](CATALOGO.md#b18)  
**Directly unblocks**  [B20](CATALOGO.md#b20) · [W33](CATALOGO.md#w33)  
**Matrix references**  M9-03, CHARACTERS-03, U22, U22-budget  
[Open in the dashboard](index.html#R66) · [Index](#area0)


<a id="area9"></a>
## M12

<a id="a06"></a>
### A06 · Isolate the 2D and 3D projections when reading the map

P1 · Partial · Size M · editor

**Starting point**  Studio filters parts by projection, but map2d.Read walks the entire scene. In a generated room, 3D boxes can become extra obstacles in the XY plane.  
[`m11-m12/editor/docs/layout.md`](../m11-m12/editor/docs/layout.md)

**Work**  Centralize the selection of parts by projection in the reader and use it in the inspector, in the game copy and in the headless run. Keep the top-down route separate from the side-view route with gravity.

**Acceptance**  On the 15 seeds of the room set, compare the obstacle list and the route stops with each projection isolated. Inserting an obstacle only in 3D does not change the 2D result.

**Depends on**  —  
**Directly unblocks**  [A09](CATALOGO.md#a09) · [A12](CATALOGO.md#a12) · [B15](CATALOGO.md#b15)  
**Matrix references**  NEXT-02  
[Open in the dashboard](index.html#A06) · [Index](#area0)

<a id="a07"></a>
### A07 · Convert complex outlines into editable colliders

P2 · Partial · Size L · editor + physics

**Starting point**  The component accepts convex polygons with three to eight vertices. The map reader ignores mesh colliders, and a concave part needs an additional representation.  
[`m11-m12/editor/map2d/polygon.go`](../m11-m12/editor/map2d/polygon.go)

**Work**  Offer explicit conversion of a simple outline into convex parts, with a preview, a stable mapping between the parts and their source, and self-intersection diagnostics. Avoid duplicated internal collisions between parts of the same body.

**Acceptance**  An L-shaped part leaves the empty corner free. The player passes over the seam without a bump and a dynamic load conserves the total mass. Saving and repeating produces the same decomposition and the same result.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A07) · [Index](#area0)

<a id="a08"></a>
### A08 · Edit vertices directly on the map

P1 · Partial · Size M · editor

**Starting point**  There are markers and a numeric control for the active vertex. The documented workflow changes X and Y with buttons and validates each edit.  
[`m11-m12/editor/studio/polygon.go`](../m11-m12/editor/studio/polygon.go)

**Work**  Allow grabbing a vertex, convert the pointer coordinate to local space and show the provisional shape with grid snapping. Highlight the invalid edge before rejecting an outline.

**Acceptance**  Drag on a rotated, mirrored and enlarged part. The vertex stays under the pointer to within one logical pixel. A concave shape and a cancellation both leave the document intact. A valid gesture creates one history step.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  NEXT-03  
[Open in the dashboard](index.html#A08) · [Index](#area0)

<a id="a09"></a>
### A09 · Paint layered maps with a tile palette

P1 · Proposal · Size L · editor + render

**Starting point**  The map layer sends colored shapes to the 2D pass. Tile authoring in Studio centers on entities with individual colliders.  
[`m11-m12/editor/studio/flat_gpu.go`](../m11-m12/editor/studio/flat_gpu.go)

**Work**  Add an atlas palette, cells per layer, a brush, fill, an eraser and rectangular selection. Separate art from collision, update only dirty regions and record a whole brush stroke in the history.

**Acceptance**  Paint a strip across four regions, hide the art and compare the collision. Undoing and redoing once must reproduce the map, including at negative coordinates. Measure updated regions, memory and draws.

**Depends on**  [A06](CATALOGO.md#a06)  
**Directly unblocks**  [B15](CATALOGO.md#b15)  
**Matrix references**  NEXT-03  
[Open in the dashboard](index.html#A09) · [Index](#area0)

<a id="a10"></a>
### A10 · Define movement parameters per character

P1 · Partial · Size M · editor + physics

**Starting point**  Speed, jump impulse and gravity use fixed values in the route. Recording and replay already share the 60 Hz step.  
[`m11-m12/editor/map2d/route.go`](../m11-m12/editor/map2d/route.go)

**Work**  Expose a profile with units and limits in the inspector. Consume the same parameters in recording, in the game and in the headless test. Record in the report which profile produced the route.

**Acceptance**  With the initial profile, reproduce the reference hashes. Increasing only the impulse changes the height and the air time in both runs. Undo returns to the previous hash. Reject non-finite numbers.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A10) · [Index](#area0)

<a id="a11"></a>
### A11 · Investigate support for two players on the same map

P2 · Investigate · Size L · editor + physics

**Starting point**  The map simulation tracks one player and one input sequence. Box physics and objectives already have completion rules.  
[`m11-m12/editor/docs/2d.md`](../m11-m12/editor/docs/2d.md)

**Work**  Prototype control bindings by stable identity, a collision policy between players, and individual or joint victory. Record independent input channels and define the order in which they are applied within the same step.

**Acceptance**  Two players push the same box in opposite directions. Reversing the creation order does not change the result. Repeat with a disconnected controller, a fallen player and a simultaneous arrival.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A11) · [Index](#area0)

<a id="a12"></a>
### A12 · Diagnose the first divergence of a route

P1 · Partial · Size M · editor + playtest

**Starting point**  The panel edits input segments and shows the end of the route with the position and hash digest. This final data does not show where two attempts began to diverge.  
[`m11-m12/editor/studio/route.go`](../m11-m12/editor/studio/route.go)

**Work**  Store optional checkpoints and allow two routes to be compared step by step. Show position, velocity, contacts, input and the identity of the first differing body. Keep the detailed log out of the normal game path.

**Acceptance**  Change a single segment of the box-pushing route. The comparison identifies the first divergent step observed in the full simulation. Going back to it does not touch the saved map.

**Depends on**  [A06](CATALOGO.md#a06)  
**Directly unblocks**  —  
**Matrix references**  NEXT-02, NEXT-03  
[Open in the dashboard](index.html#A12) · [Index](#area0)


<a id="area10"></a>
## M13

<a id="a13"></a>
### A13 · Edit the skeleton hierarchy and rest pose

P1 · Partial · Size L · characters + editor

**Starting point**  The rig tool changes the local offset and rotation of bones and edits the order of the sockets. The hierarchy comes from the imported file.  
[`m11-m12/editor/docs/characters.md`](../m11-m12/editor/docs/characters.md)

**Work**  Store changes to name, parent and rest pose as project operations. Update the bind matrices and display the affected sockets and channels. Offer the option of keeping the global transform when changing parents.

**Acceptance**  Reparent a bone with an accessory and a clip active. In preservation mode, check the rest position of every vertex with a tolerance defined in the test. A cycle is rejected. Undo recovers the hierarchy and the glTF file remains identical.

**Depends on**  —  
**Directly unblocks**  [A14](CATALOGO.md#a14)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A13) · [Index](#area0)

<a id="a14"></a>
### A14 · Paint and normalize deformation weights

P2 · Proposal · Size L · characters + editor

**Starting point**  The preview applies up to four influences per vertex. The weights arrive with the mesh, and inspecting the skeleton does not fix a bad bend at the elbow.  
[`m11-m12/editor/docs/character-preview.md`](../m11-m12/editor/docs/character-preview.md)

**Work**  Color the vertices by the selected influence and offer a brush with radius, strength, smoothing and bone locking. Save the differences per mesh and detect a topology change on reimport.

**Acceptance**  Paint a bend and play back three poses. Weights remain finite and non-negative, with a sum between 0.99999 and 1.00001. Respect locked bones or explain the conflict. Reopening preserves the result.

**Depends on**  [A13](CATALOGO.md#a13)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A14) · [Index](#area0)

<a id="a15"></a>
### A15 · Resolve references when reimporting a character

P1 · Partial · Size M · characters + assets

**Starting point**  The importer receives the previous state and checks for missing parts and expression targets. Renaming the source node can break an identity based on the file and the node.  
[`characters/import.go`](../characters/import.go)

**Work**  Display a comparison of the affected parts, bones, facial targets and clips. Allow mapping the old item to a compatible replacement, simulating the complete set and confirming everything in a single write.

**Acceptance**  Rename a part and remove a target used in speech. The report indicates both points before writing. Canceling preserves the character and its files. Confirming the remapping keeps the speech and the sockets after reopening.

**Depends on**  —  
**Directly unblocks**  [B21](CATALOGO.md#b21)  
**Matrix references**  CHARACTERS-01, M3.5  
[Open in the dashboard](index.html#A15) · [Index](#area0)

<a id="a16"></a>
### A16 · Check the preview deformation in the game renderer

P1 · Integrate · Size L · characters + render

**Starting point**  The character preview draws on the CPU and accepts some of the material properties. Color textures and deformation work with their own complexity limits.  
[`m11-m12/editor/studio/character_mesh.go`](../m11-m12/editor/studio/character_mesh.go)

**Work**  Use the game's buffers, bone palette, expressions and materials in a second preview path. Keep the CPU path as a reference. Indicate ignored properties and which path drew the frame.

**Acceptance**  Capture rest, step, smile and transparency with the same camera and light in both paths. Check deformed positions and the silhouette with recorded tolerances. Compare the complete materials with the game scene. Forcing a GPU failure preserves inspection.

**Depends on**  [B18](CATALOGO.md#b18)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A16) · [Index](#area0)

<a id="a17"></a>
### A17 · Orbit the mesh and explain preview failures

P1 · Partial · Size M · editor

**Starting point**  The front preview can fall back to the bone diagram when a part exceeds the budget or has incompatible data. There are separate limits for vertices, triangles, deltas and transparent layers.  
[`m11-m12/editor/docs/character-preview.md`](../m11-m12/editor/docs/character-preview.md)

**Work**  Add orbit, distance and focus on a bone or part. Expose the cause of the switch to the diagram, the source asset and the observed count against the limit. Separate the inspection camera from the saved pose.

**Acceptance**  Examine the back and profile, return to the front view and check that the character has not changed. Test immediately below, at and above the limit of each budget. Display the correct reason with the selection preserved.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A17) · [Index](#area0)

<a id="a18"></a>
### A18 · Create and correct clip rotation channels

P1 · Partial · Size L · animation + editor

**Starting point**  Direct editing covers position and scale keys in existing channels. Rotations can be adjusted through a pose layer, but the original channel uses quaternions.  
[`m11-m12/editor/docs/clip-edit.md`](../m11-m12/editor/docs/clip-edit.md)

**Work**  Create missing channels from the rest pose. Offer rotation editing in degrees with normalized storage and continuity between equivalent quaternions. Show the effect of the additive layer separately.

**Acceptance**  Interpolate from 179 to minus 179 degrees along the short arc. Toggling the additive layer does not change the source keys. Saving and reopening preserves the times and the sampled poses. Reject a rotation with zero norm.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A18) · [Index](#area0)

<a id="a19"></a>
### A19 · Import cubic curves and animated weights from glTF

P2 · Partial · Size L · animation + assets

**Starting point**  The importer reads translation, rotation and scale channels with LINEAR or STEP interpolation. CUBICSPLINE curves and animation of expression weights are out of scope.  
[`m11-m12/editor/character/clip_import.go`](../m11-m12/editor/character/clip_import.go)

**Work**  Decide between preserving tangents and sampling curves with bounded error. Handle uneven intervals, rotation normalization and the order of each mesh's targets. Apply the size limits before allocating the samples.

**Acceptance**  Compare a reference curve at the start, at the end and at intermediate points of two uneven intervals. Check the weights of two simultaneous targets. Truncated files and incompatible counts fail without changing the previous clip.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  M3.5  
[Open in the dashboard](index.html#A19) · [Index](#area0)

<a id="a20"></a>
### A20 · Synchronize facial gestures with speech markers

P2 · Proposal · Size L · characters + audio

**Starting point**  The tool allows adjusting visemes, gaze, blinks and expressions with a duration. The speech cursor offers a common point for fitting the mouth to the dialogue.  
[`m11-m12/editor/studio/face.go`](../m11-m12/editor/studio/face.go)

**Work**  Import phoneme time markers and associate them with the visemes available on each character. Show the waveform, allow correction of start and duration, and preserve manual adjustments when the recording is replaced.

**Acceptance**  A speech line with a pause, an unknown phoneme and an overlapping blink keeps silence during the pause and points out the segment with no match. Reimporting neither duplicates the keys nor erases corrections. Compare the face before and after seeking to the same instant. When seeking and pausing, the lip articulation error relative to the speech cannot exceed one animation frame.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  CHARACTERS-02  
[Open in the dashboard](index.html#A20) · [Index](#area0)

<a id="a21"></a>
### A21 · Measure the synchronization of Studio's voice preview on a physical output

P1 · Validate · Size M · audio + QA

**Starting point**  Studio decodes voice in Ogg Vorbis and follows the speech cursor. The trial with a PipeWire virtual output leaves the latency of a physical output open.  
[`m11-m12/editor/studio/voice.go`](../m11-m12/editor/studio/voice.go)

**Work**  Prepare a synthetic speech line with impulses and visible mouth changes. Measure initial delay, drift, pause, seek, output switching and device interruption. Record the equipment, sample rate and buffer size.

**Acceptance**  Attach measurements at 44.1 and 48 kHz with duration, maximum error and 95th percentile. After a pause and a seek, no earlier speech plays again. Compare the error with the audiovisual budget defined for the machine before approving.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  CHARACTERS-02, CHARACTERS-04  
[Open in the dashboard](index.html#A21) · [Index](#area0)

<a id="b21"></a>
### B21 · Reopen a preset and undo a part swap

P1 · Validate · Size M · editor + characters

**Starting point**  Studio has character authoring. The identity of the source resources must be protected when editing a variant.  
[`m11-m12/editor/character`](../m11-m12/editor/character)

**Work**  Save a preset, reopen it, listen to dialogue, swap the head and undo. Import into a clean project with an incompatible bind pose and a missing socket.

**Acceptance**  The hashes of the original resources stay the same. The preset's pose, morphs and references return after undo. Both incompatibilities indicate file, part and joint.

**Depends on**  [B18](CATALOGO.md#b18) · [A15](CATALOGO.md#a15)  
**Directly unblocks**  —  
**Matrix references**  CHARACTERS-01, CHARACTERS-04  
[Open in the dashboard](index.html#B21) · [Index](#area0)


<a id="area11"></a>
## M14

<a id="e15"></a>
### E15 · Prove UDP reconnection between two machines

P1 · Validate · Size M · trogon

**Starting point**  TestUDPProcesses uses two processes on 127.0.0.1. The emulated ARM variant exercises another architecture on the same computer. The network route between physical hosts is still pending.  
[`m13-m16/trogon/examples/multiplayer/process_test.go`](../m13-m16/trogon/examples/multiplayer/process_test.go)

**Work**  Allow a configurable remote address in the trial and run with a physical amd64 host and a physical arm64 guest. Reproduce 50 ms each way, 5% loss and a 2.5 s cut. Keep the history of both sides without recording invites.

**Acceptance**  Both detect the drop and reconnect. The guest moves again on the host and the 120 confirmed hashes from steps 4 to 480 match within each session. Real timings may change the result between sessions.

**Depends on**  [E14](CATALOGO.md#e14) · [B22](CATALOGO.md#b22)  
**Directly unblocks**  [B24](CATALOGO.md#b24) · [E21](CATALOGO.md#e21)  
**Matrix references**  M10-04, M10-05  
[Open in the dashboard](index.html#E15) · [Index](#area0)

<a id="e16"></a>
### E16 · Limit the history kept by the host

P1 · Partial · Size L · trogon

**Starting point**  The host keeps commands and per-step indexes to recover guests. This strategy increases retention as the match progresses.  
[`m13-m16/trogon/netcode/online/online.go`](../m13-m16/trogon/netcode/online/online.go)

**Work**  Define a retention window and complete restore points, followed by the recent commands. Explicitly handle the guest that requests an expired range and keep the state needed for confirmations still in transit.

**Acceptance**  Run several window rotations and measure retained bytes. A late guest and another disconnected beyond the window reach the same confirmed hash as the host, without growth proportional to the total duration.

**Depends on**  [E02](CATALOGO.md#e02)  
**Directly unblocks**  [E19](CATALOGO.md#e19) · [E22](CATALOGO.md#e22)  
**Matrix references**  M10-04  
[Open in the dashboard](index.html#E16) · [Index](#area0)

<a id="e18"></a>
### E18 · Produce a reproducible case at the first divergence

P1 · Partial · Size M · trogon

**Starting point**  The tests provoke divergence and session changes. The error identifies the state difference, but the team needs to reproduce the sequence that caused it.  
[`m13-m16/trogon/netcode/online/online_test.go`](../m13-m16/trogon/netcode/online/online_test.go)

**Work**  Attach to the hash difference a bounded record with simulation version, seed, restore point and a command sequence authorised for diagnosis. Offer local replay without sockets.

**Acceptance**  Induce a controlled mutation, export it and replay it in another process. The first divergent step and the hashes match the trial and the file contains no keys, invites or peer addresses.

**Depends on**  [E02](CATALOGO.md#e02)  
**Directly unblocks**  [B24](CATALOGO.md#b24)  
**Matrix references**  M10-01, M10-04  
[Open in the dashboard](index.html#E18) · [Index](#area0)

<a id="e19"></a>
### E19 · Measure capacity by number of players

P2 · Investigate · Size L · trogon

**Starting point**  The protocol defines limits for datagrams, commands and state transfer per peer. Capacity for a game also depends on the size of the aggregated commands and the send frequency.  
[`m13-m16/trogon/netcode/doc.go`](../m13-m16/trogon/netcode/doc.go)

**Work**  Vary players, command size up to online.MaxCommand, latency, loss and concurrent transfer of restore points. Measure bytes per player, memory, confirmation delay and recovery time.

**Acceptance**  Publish the largest approved configuration per scenario with explicit budget criteria. The first command above the limit fails predictably and recovery traffic does not prevent the other players from progressing.

**Depends on**  [E16](CATALOGO.md#e16)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#E19) · [Index](#area0)

<a id="e20"></a>
### E20 · Validate match compatibility and entry authorisation

P1 · Partial · Size M · trogon

**Starting point**  The connection uses peer identity and an invite. Config.Protocol distinguishes protocols, but the game defines which versions of code, rules and content can share the match.  
[`m13-m16/trogon/docs/multiplayer.md`](../m13-m16/trogon/docs/multiplayer.md)

**Work**  Document and give an example of negotiating the version and the hash of rules and map before the first command. Tie the authorisation to a slot and offer revocation by the host with a reason the guest can read.

**Acceptance**  A permitted version joins and reconnects. A divergent map, a revoked slot and an invite from another match fail before applying commands, without changing the state of active players or exposing secrets in the log.

**Depends on**  [E02](CATALOGO.md#e02)  
**Directly unblocks**  [E21](CATALOGO.md#e21) · [E22](CATALOGO.md#e22)  
**Matrix references**  M10-02  
[Open in the dashboard](index.html#E20) · [Index](#area0)

<a id="e21"></a>
### E21 · Assess match discovery and traffic relaying

P3 · Proposal · Size XL · trogon

**Starting point**  The transport interface admits different means of delivery. The package documents that it does not discover addresses, does not traverse NAT and does not offer a relay.  
[`m13-m16/trogon/netcode/transport.go`](../m13-m16/trogon/netcode/transport.go)

**Work**  Separate the optional session directory from the transport. Compare direct invite, connection brokering and relaying with a network that blocks direct inbound traffic. Measure cost, delay and availability.

**Acceptance**  A local match keeps working without a service. The prototype identifies the route used, handles unavailability with a bounded timeout and maintains equal hashes between peers when a valid route exists.

**Depends on**  [E15](CATALOGO.md#e15) · [E20](CATALOGO.md#e20)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#E21) · [Index](#area0)

<a id="e22"></a>
### E22 · Trial a dedicated server and match restart

P2 · Proposal · Size L · trogon

**Starting point**  The host and guests model already handles joining, leaving and another match. Operating a dedicated process requires defining the life cycle and continuity after a restart.  
[`m13-m16/trogon/netcode/online/online.go`](../m13-m16/trogon/netcode/online/online.go)

**Work**  Extract a windowless example with session configuration, a readiness signal, orderly shutdown and an explicit recovery policy. Separate a valid resumption from a new match with a different identity.

**Acceptance**  Start without a GPU, admit two clients, interrupt and restart the host. A valid resumption preserves the last confirmed state. A new session rejects old commands and invites with an understandable error.

**Depends on**  [E16](CATALOGO.md#e16) · [E20](CATALOGO.md#e20)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#E22) · [Index](#area0)


<a id="area12"></a>
## M15

<a id="a38"></a>
### A38 · Validate Studio with Orca in a real session

P1 · Validate · Size M · accessibility + QA

**Starting point**  The optional AT-SPI bridge offers reading and, with a separate option, activation. The tests on a private bus verify the protocol and a native client without needing a screen reader.  
[`m11-m12/editor/docs/accessibility.md`](../m11-m12/editor/docs/accessibility.md)

**Work**  Run a script with Orca in a real graphical session. Record the version, environment, command, expected focus and observed speech when opening a project, selecting an entity, editing and canceling. Repeat with external actions on and off.

**Acceptance**  Complete the script without a mouse. The reader announces name, role, state and focus change without persistent duplicates. With reading only, no invocation changes the document. Disconnecting the bus leaves Studio operable.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  U18  
[Open in the dashboard](index.html#A38) · [Index](#area0)

<a id="a39"></a>
### A39 · Navigate the scene and the drawn screen through an accessible tree

P1 · Partial · Size L · editor + accessibility

**Starting point**  The snapshot contains the visible controls of the embedded screen in read mode. Free drawing and the objects in the 3D view are out of scope. Paths can change after controls are reordered.  
[`m11-m12/editor/studio/designer_accessibility.go`](../m11-m12/editor/studio/designer_accessibility.go)

**Work**  Offer a hierarchical representation of entities and drawn elements, with name, type, position and parent-child relationship. Preserve a stable identity when the order changes and allow the selection to be synchronized by keyboard. Keep data from private fields out of the tree.

**Acceptance**  Reorder two elements with the same name and keep focus on the same identity. Selecting an entity by keyboard highlights the corresponding object. Deleting the selection moves focus to an announced neighbor. No private value appears in the events.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  U6, U18, M4a.6, M4a.14  
[Open in the dashboard](index.html#A39) · [Index](#area0)

<a id="a40"></a>
### A40 · Connect Studio's controls to Windows UI Automation

P2 · Proposal · Size L · Windows platform

**Starting point**  Outside Linux, the AT-SPI option reports that it is unavailable. Studio provides control snapshots that are independent of the system bridge.  
[`m11-m12/editor/internal/atspi/other.go`](../m11-m12/editor/internal/atspi/other.go)

**Work**  Create a native adapter for name, role, focus, area, value, selection and change events. Apply the window scale and separate reading from activation. Route actions through the existing queue and invalidate objects when the document changes.

**Acceptance**  Verify on Windows with Narrator and an automation client. Go through a list, a checkbox and a dialog at two screen scales. A removed control does not accept commands and a modal does not expose the panel behind it.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  U18  
[Open in the dashboard](index.html#A40) · [Index](#area0)

<a id="a41"></a>
### A41 · Expose Studio to VoiceOver on macOS

P2 · Proposal · Size L · macOS platform

**Starting point**  Studio publishes controls in keyboard order with identity, logical bounds and states. Presentation to the screen reader depends on an operating system adapter.  
[`m11-m12/editor/studio/accessibility.go`](../m11-m12/editor/studio/accessibility.go)

**Work**  Implement the translation to native accessibility elements, including focus, permitted actions and coordinate conversion between window and screen. Coalesce repeated events without blocking interface updates.

**Acceptance**  Use VoiceOver to open settings, change a value and return to the scene. Check positions on a Retina display and when moving the window. A visual update with no semantic change does not repeat the announcement, and closing the window removes the elements.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  U18  
[Open in the dashboard](index.html#A41) · [Index](#area0)

<a id="a42"></a>
### A42 · Test focus, privacy and cancellation of assistive actions

P1 · Validate · Size M · accessibility + QA

**Starting point**  Studio checks the revision before accepting an activation and gives priority to local input. Designer fields hide content, sample text and password length. The bridge can expose other values displayed by the editor.  
[`m11-m12/editor/docs/accessibility.md`](../m11-m12/editor/docs/accessibility.md)

**Work**  Create a regression matrix by field type and bridge permission. Combine dialogs, dragging, delay, duplicate identifiers, an inactive window and a project switch. Examine snapshots and events using only synthetic data.

**Acceptance**  An action that has expired after 750 ms, is ambiguous or comes from an earlier revision neither changes nor saves the document. Opening a modal removes the background controls and closing it restores the expected focus. Searching the events for the protected synthetic markers must return zero occurrences.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A42) · [Index](#area0)


<a id="area13"></a>
## M16

<a id="e01"></a>
### E01 · Pin the integration base of the three workspaces

P0 · Integrate · Size M · editor + render + trogon

**Starting point**  The root uses editor-src, render and trogon. m11-m12 uses its own copies of editor and render. m13-m16 points to those two copies, check and another trogon. There are local changes beyond the commits.  
[`go.work`](../go.work)

**Work**  Record for each directory the module, Go version, revision, local differences and relevant new files. Generate a verifiable inventory with hashes, including the graph resolved with each tree's go.work and with GOWORK=off.

**Acceptance**  Reproduce the module selection in an isolated copy. Every divergence between roots must point to a revision, local change or classified artifact, without discarding user files.

**Depends on**  —  
**Directly unblocks**  [B33](CATALOGO.md#b33) · [E02](CATALOGO.md#e02) · [E07](CATALOGO.md#e07) · [R01](CATALOGO.md#r01)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#E01) · [Index](#area0)

<a id="e02"></a>
### E02 · Integrate the local changes into the destination modules

P0 · Integrate · Size L · editor + render + trogon

**Starting point**  The editor, render and trogon revisions used in the M13–M16 set advanced separately from the root copies. A run on that set attests only to that combination.  
[`m13-m16/go.work`](../m13-m16/go.work)

**Work**  Compare the ancestors of each repository and separate changes by feature and dependency. Integrate on clean branches in the canonical modules, preserving local work and distinguishing editor-src from the editor executable. Record conflicts and API choices.

**Acceptance**  Each inventoried change has a destination or a justification for exclusion. In a clean checkout the integrated set compiles and runs the selected evidence checks without pointing to m11-m12 or m13-m16.

**Depends on**  [E01](CATALOGO.md#e01)  
**Directly unblocks**  [B22](CATALOGO.md#b22) · [E03](CATALOGO.md#e03) · [E04](CATALOGO.md#e04) · [E16](CATALOGO.md#e16) · [E17](CATALOGO.md#e17) · [E18](CATALOGO.md#e18) · [E20](CATALOGO.md#e20) · [E23](CATALOGO.md#e23) · [E30](CATALOGO.md#e30)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#E02) · [Index](#area0)

<a id="e04"></a>
### E04 · Repeat validation per isolated module and as a set

P1 · Validate · Size M · trogon

**Starting point**  The SDK script covers short tests with the race detector, agentapi variants, static analysis and generation. The local composition can hide regressions in an isolated module.  
[`m13-m16/trogon/tools/check.sh`](../m13-m16/trogon/tools/check.sh)

**Work**  Record each repository's own commands. Run the isolated and integrated suites, separate long tests from short ones and identify dependencies on GPU, graphical session and audio device.

**Acceptance**  The reports identify revision, tags, machine, commands, skipped tests and duration. Regenerating files produces no differences and any failure in a mandatory module stops the promotion.

**Depends on**  [E02](CATALOGO.md#e02)  
**Directly unblocks**  [E06](CATALOGO.md#e06)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#E04) · [Index](#area0)

<a id="e06"></a>
### E06 · Make the joint validation reports reproducible in CI

P1 · Integrate · Size L · trogon

**Starting point**  validation.json records 134 runs, including repetitions, in 41 groups. The local runner includes special environments such as Mesa, AT-SPI and ARM64 emulation. The SDK's CI has its own scope.  
[`m13-m16/check/main.go`](../m13-m16/check/main.go)

**Work**  Version the runner together with the module references. Split the run by environment, publish results and distinguish success, failure, omission and unavailability. Block the use of reports from another revision.

**Acceptance**  A change in the tree hash invalidates the previous evidence. Removing a mandatory runner or causing a failure in a variant prevents a green result and identifies exactly the affected group.

**Depends on**  [E03](CATALOGO.md#e03) · [E04](CATALOGO.md#e04)  
**Directly unblocks**  [E27](CATALOGO.md#e27) · [E31](CATALOGO.md#e31) · [E35](CATALOGO.md#e35)  
**Matrix references**  M3.22  
[Open in the dashboard](index.html#E06) · [Index](#area0)

<a id="e29"></a>
### E29 · Attribute CPU and memory costs and check PGO

P1 · Validate · Size L · trogon + waterworks

**Starting point**  There is allocation evidence per frame and per physics step. The cost of the complete game also depends on garbage collection, work queues and the number of available cores.  
[`m13-m16/trogon/cmd/internal/integration/allocbudget_test.go`](../m13-m16/trogon/cmd/internal/integration/allocbudget_test.go)

**Work**  Measure the cold and warmed-up route with one core and with the reference configuration. Record bytes per subsystem, pauses, input delays and frame duration percentiles. Generate a profile for profile-guided optimisation and compare with the ordinary build on an independent route.

**Acceptance**  Publish p50, p95, p99, maximums and a comparison with the defined budgets. Identify the revision and source of the profile. Adopt the optimisation only if the gain repeats, with no hash regression or budget violation.

**Depends on**  [E28](CATALOGO.md#e28)  
**Directly unblocks**  [B49](CATALOGO.md#b49) · [E35](CATALOGO.md#e35)  
**Matrix references**  U5, U5-fix, M7.2, M7.3  
[Open in the dashboard](index.html#E29) · [Index](#area0)

<a id="e30"></a>
### E30 · Unify crash, hang and slow frame reports

P1 · Integrate · Size M · diagnostics

**Starting point**  The plugin records a history of frames, delays, hangs and crashes. The revision, the module set and the reproduction context need to accompany the measurements in order to investigate the distributed candidate.  
[`diagnostics/README.md`](../diagnostics/README.md)

**Work**  Link the circular history to the build identifier, scene, backend and last completed operation. Limit the volume, remove private data and provide local export that works offline.

**Acceptance**  Provoke a crash, a hang and a slow frame separately. Each report identifies the category and the last operation. A directory without permission does not generate cascading failures and the export omits secrets and personal paths.

**Depends on**  [E02](CATALOGO.md#e02)  
**Directly unblocks**  [E34](CATALOGO.md#e34) · [E35](CATALOGO.md#e35)  
**Matrix references**  M6.2  
[Open in the dashboard](index.html#E30) · [Index](#area0)

<a id="e31"></a>
### E31 · Keep minimal cases of failures on variable inputs

P1 · Partial · Size M · trogon

**Starting point**  The network module already has fuzzing tests. The pipeline also interprets external content in scenes, resources and distribution packages.  
[`m13-m16/trogon/netcode/fuzz_test.go`](../m13-m16/trogon/netcode/fuzz_test.go)

**Work**  Inventory the existing targets in the chosen revisions and complete coverage of the critical readers. Run the known corpus on each change and longer campaigns in a scheduled job with bounded memory and time.

**Acceptance**  Truncations, invalid sizes and incomplete sequences return controlled errors. A failure introduced in the test environment generates a reproducible minimal case that runs again in the ordinary check.

**Depends on**  [E06](CATALOGO.md#e06)  
**Directly unblocks**  [E35](CATALOGO.md#e35)  
**Matrix references**  M7.4  
[Open in the dashboard](index.html#E31) · [Index](#area0)


<a id="area14"></a>
## Animation

<a id="a22"></a>
### A22 · Draw and debug animation states

P1 · Proposal · Size L · animation + editor

**Starting point**  The clock switches between clips and controls transitions by steps. Only the destination emits markers during a switch. The application chooses the clip index on each advance.  
[`animation/clock.go`](../animation/clock.go)

**Work**  Define states, typed conditions, priorities, minimum time and interruption rules. Show the state, the time and the condition that won in Studio. Save the state of the machine together with the clock.

**Acceptance**  Test idle, run, jump and landing with two valid conditions in the same step. Restoring in the middle of the transition reproduces the same states and markers. Point out unreachable states and reject instantaneous cycles.

**Depends on**  —  
**Directly unblocks**  [A23](CATALOGO.md#a23) · [A26](CATALOGO.md#a26)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A22) · [Index](#area0)

<a id="a23"></a>
### A23 · Blend locomotion by direction and actions by body region

P2 · Proposal · Size L · animation

**Starting point**  Skeletal evaluation combines the poses that the clock selects and generates matrices for skin and accessories. Combining running, strafing and aiming requires control over the affected bones.  
[`animation/pose.go`](../animation/pose.go)

**Work**  Define samples by speed and direction, compute continuous weights and synchronize the stride phase. Allow a mask per skeleton branch and an additive torso layer. Choose a single source for foot events.

**Acceptance**  Traverse the edges and the center of the blend region and display the weights. The sum remains one within numerical tolerance. Activating aiming preserves the leg pose and each foot contact emits a single event.

**Depends on**  [A22](CATALOGO.md#a22)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A23) · [Index](#area0)

<a id="a24"></a>
### A24 · Generalize foot planting with inverse kinematics

P2 · Integrate · Size L · animation + physics

**Starting point**  The crowd prototype keeps the foot planted at a world position during part of the stride. This behavior is tied to the representation of the walker in that demo.  
[`m13-m16/trogon/cmd/internal/crowd/walk.go`](../m13-m16/trogon/cmd/internal/crowd/walk.go)

**Work**  Adapt the idea to configurable hip, knee and ankle chains in imported skeletons. Expose bend direction, maximum extension, pelvis adjustment and the transition to the unsupported pose.

**Acceptance**  Compare foot displacement during contact before and after the correction on a ramp and a step. Measure with two body proportions. A target beyond reach preserves bone length and does not invert the knee.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  M9-02  
[Open in the dashboard](index.html#A24) · [Index](#area0)

<a id="a25"></a>
### A25 · Transfer motion between skeletons with different proportions

P2 · Proposal · Size XL · animation + characters

**Starting point**  Assembling a rig associates tracks with the imported skeleton. Two meshes can use different naming conventions, rest axes and limb lengths.  
[`animation/model.go`](../animation/model.go)

**Work**  Define profiles for source and destination chains. Align reference poses and correct the root scale and limb orientation. Display both poses and the contact error simultaneously before generating the clip.

**Acceptance**  Transfer a walk and a hand interaction between two skeletons with different names. Measure foot drift and hand error against marked points. A missing required bone prevents writing and identifies the chain.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A25) · [Index](#area0)

<a id="a26"></a>
### A26 · Integrate root motion with character collision

P2 · Proposal · Size L · animation + physics

**Starting point**  The module evaluates poses and accessories and exposes events per step. A clip that advances the root needs a rule to decide how much of that travel the physical body covers.  
[`animation/README.md`](../animation/README.md)

**Work**  Extract displacement and rotation per step, including when crossing the end of the cycle. Resolve the proposal in the physics controller and remove the applied portion from the pose. Allow returning to input-controlled movement.

**Acceptance**  In free space, two cycles cover twice the distance of one cycle. A wall prevents passage. Seeking and restoring in the middle of the action duplicates neither the displacement nor the end event.

**Depends on**  [A22](CATALOGO.md#a22)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A26) · [Index](#area0)


<a id="area15"></a>
## Assets

<a id="e07"></a>
### E07 · Validate identity and references before packaging

P1 · Partial · Size M · assets

**Starting point**  The local workflow uses identifiers in .meta files and offers bake.Check and Baker.Problems. The revision actually consumed needs to be checked against that base.  
[`assets/README.md`](../assets/README.md)

**Work**  Run read-only validation before distribution. Link duplicate identifiers, missing references, orphaned metadata and case collisions to the dependent files and scenes.

**Acceptance**  Moving a resource with its .meta preserves the references. A corpus with a duplicate, orphan, case collision and broken reference produces per-file diagnostics without changing the project.

**Depends on**  [E01](CATALOGO.md#e01)  
**Directly unblocks**  [B34](CATALOGO.md#b34) · [E08](CATALOGO.md#e08) · [E09](CATALOGO.md#e09) · [E10](CATALOGO.md#e10)  
**Matrix references**  M3.21, M4a.13, M4b.10  
[Open in the dashboard](index.html#E07) · [Index](#area0)

<a id="e08"></a>
### E08 · Prove conversion cache invalidation

P1 · Validate · Size L · assets

**Starting point**  The cache keeps a manifest and .g3b objects identified by hash. The equivalence between incremental conversion and a clean rebuild needs to be measured.  
[`assets/bake/cache.go`](../assets/bake/cache.go)

**Work**  Track dependencies on source, importer, options and target. Trial an interruption during writing, a removed input and a corrupted object. Publish the manifest only after checking the objects.

**Acceptance**  A texture change reconverts the necessary dependents and preserves the others. After each induced failure, recovery generates the same set of hashes as the clean conversion.

**Depends on**  [E07](CATALOGO.md#e07) · [B03](CATALOGO.md#b03)  
**Directly unblocks**  [B45](CATALOGO.md#b45) · [E11](CATALOGO.md#e11)  
**Matrix references**  NEXT-04, M6.1, M6.11  
[Open in the dashboard](index.html#E08) · [Index](#area0)

<a id="e09"></a>
### E09 · Ensure consistent reloading in resource batches

P1 · Partial · Size L · assets

**Starting point**  There is coverage of reloading and of file watcher exhaustion. Simultaneous replacement of interdependent resources requires checking what the game sees in each frame.  
[`assets/hotreload_test.go`](../assets/hotreload_test.go)

**Work**  Group dependent changes, validate the new version before the swap and keep the last valid version on error. Rescan the directory after event loss and release old resources after their last use.

**Acceptance**  Save material and texture in sequence, corrupt one of them and fix it. No frame combines incompatible versions. After cancelling the watch, repeat the cycle without growth in active watchers.

**Depends on**  [E07](CATALOGO.md#e07)  
**Directly unblocks**  —  
**Matrix references**  M4b.6  
[Open in the dashboard](index.html#E09) · [Index](#area0)

<a id="e10"></a>
### E10 · Define import diagnostics per delivery profile

P1 · Partial · Size M · assets

**Starting point**  The importer issues warnings about optional glTF extensions. The SDK's assetbake also handles audio loudness measurement. A warning may represent loss of content relevant to the project.  
[`assets/bake/gltf_warn_test.go`](../assets/bake/gltf_warn_test.go)

**Work**  Classify limitations by importer and allow the project to promote chosen warnings to errors. Include file, element, reason, suggested action and measured audio values in the report.

**Acceptance**  A glTF with an ignored optional extension is diagnosed. An incompatible mandatory extension blocks the package. Test audio below, within and above the declared tolerance and reproduce the report in CI.

**Depends on**  [E07](CATALOGO.md#e07)  
**Directly unblocks**  [E11](CATALOGO.md#e11)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#E10) · [Index](#area0)

<a id="e13"></a>
### E13 · Plan differential updates with recovery

P2 · Proposal · Size L · assets

**Starting point**  The virtual file layer gives access to packaged content. Delivering differences between versions requires defining the base identity, file removal and recovery.  
[`assets/bake/vfs/vfs.go`](../assets/bake/vfs/vfs.go)

**Work**  Prototype a block manifest with hashes, source and destination versions, required space and removed objects. Assemble in a temporary area first and switch the active version after validation.

**Acceptance**  Apply the update and compare the destination with the complete package. Interrupt midway, simulate a full disk and a divergent base. The previous version remains readable after each failure.

**Depends on**  [E11](CATALOGO.md#e11)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#E13) · [Index](#area0)


<a id="area16"></a>
## Cinematics

<a id="a27"></a>
### A27 · Assemble a sequence with several entities and tracks

P2 · Proposal · Size XL · editor + animation

**Starting point**  The pose editor depends on a selected speech line and uses an isolated copy for the preview. The editing cursor is preserved when playback is interrupted.  
[`m11-m12/editor/studio/pose.go`](../m11-m12/editor/studio/pose.go)

**Work**  Create a sequence document with a rational frame rate, intervals, stable entity bindings, and transform, clip and event tracks. Separate the evaluation of an instant from the firing of events during advance.

**Acceptance**  Assemble a scene with two characters and an object. Evaluating the same frame by playback, by jumping and by going back produces the same poses. Dragging the cursor does not trigger game actions. Leaving without writing restores the scene.

**Depends on**  —  
**Directly unblocks**  [A28](CATALOGO.md#a28) · [A29](CATALOGO.md#a29) · [A30](CATALOGO.md#a30)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A27) · [Index](#area0)

<a id="a28"></a>
### A28 · Direct camera cuts and movements

P2 · Proposal · Size L · editor + render

**Starting point**  Studio has a camera for inspecting the scene. In a sequence, the camera chosen for each segment must be independent of the artist's navigation.  
[`m11-m12/editor/studio/viewport.go`](../m11-m12/editor/studio/viewport.go)

**Work**  Bind cameras to intervals and animate position, orientation and field of view. Offer a hard cut, a transition of defined duration, a moving target and a frame guide for the final framing. Invalidate temporal histories at cuts.

**Acceptance**  Produce two cuts and one transition. Check the active camera on the previous frame, at the exact start and on the next frame at each switch. The first image after the cut contains no residue of the previous shot. Closing returns the editing camera.

**Depends on**  [A27](CATALOGO.md#a27) · [R29](CATALOGO.md#r29)  
**Directly unblocks**  [A30](CATALOGO.md#a30)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A28) · [Index](#area0)

<a id="a29"></a>
### A29 · Coordinate speech, subtitles and the return to the game

P2 · Integrate · Size L · editor + audio

**Starting point**  The editor handles character speech lines and their recordings. A scene with two voices needs to coordinate the playback intervals and player control when it ends.  
[`m11-m12/editor/studio/dialogue.go`](../m11-m12/editor/studio/dialogue.go)

**Work**  Bind voice, text per language and face markers to scene time. Define pause, seek, overlap, skipping to the end and the return of controls. Indicate which actions are mandatory when the segment is skipped.

**Acceptance**  Play two overlapping speech lines in two languages. Seeking inside a speech line starts at the right point. Skipping during the second one stops both voices, removes subtitles and hands over control once. Mandatory events are not repeated.

**Depends on**  [A27](CATALOGO.md#a27)  
**Directly unblocks**  [A30](CATALOGO.md#a30)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A29) · [Index](#area0)

<a id="a30"></a>
### A30 · Export sequences frame by frame with audio

P3 · Proposal · Size L · render + tools

**Starting point**  The capture test writes Studio's views to PNG. The 3D area shows the background color because it is transparent in that capture. The export needs to obtain the rendered frame and synchronize it with the audio.  
[`m11-m12/editor/studio/capture_test.go`](../m11-m12/editor/studio/capture_test.go)

**Work**  Create a job queue with resolution, interval, frame rate and destination. Generate numbered images and uncompressed audio, with a manifest of inputs and failures. Control the warm-up of temporal effects when resuming.

**Acceptance**  Export ten seconds at 24 and 30 frames per second. Check for 240 and 300 images and 480,000 samples per channel at 48 kHz. Interrupt and resume without gaps, duplicates or incomplete files marked as ready.

**Depends on**  [A27](CATALOGO.md#a27) · [A28](CATALOGO.md#a28) · [A29](CATALOGO.md#a29) · [R62](CATALOGO.md#r62)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A30) · [Index](#area0)


<a id="area17"></a>
## Physics

<a id="b37"></a>
### B37 · Assess localised destruction and fragment cost

P3 · Investigate · Size XL · physics + gameplay

**Starting point**  Bodies and joints make it possible to start with pre-fractured pieces. A complete solution requires explicit limits per platform.  
[`physics`](../physics)

**Work**  Create a wall with breakable connections, separate relevant fragments from visual debris, limit the active count and rebuild from a saved state. Measure the cost of collision and of event traffic.

**Acceptance**  An impact opens the same passage when the input is repeated. Restoring preserves the relevant pieces. Duplicating debris does not change the game outcome. Approve the expansion only if it fits within the measured limits.

**Depends on**  [W23](CATALOGO.md#w23)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#B37) · [Index](#area0)

<a id="b44"></a>
### B44 · Check pushers, sensors and child characters

P1 · Validate · Size M · physics + gameplay

**Starting point**  The historical list links kinematic colliders, overlaps and hierarchy. The resolved version of the module may change the coverage.  
[`physics`](../physics)

**Work**  Move a platform under a character with a transformed parent, a dynamic body and a trigger box. Save while there is contact, restore and reverse the movement.

**Acceptance**  Each body type produces one enter and one exit per contact. There is no teleportation, loss of inherited displacement or duplicate event after restoration.

**Depends on**  [B43](CATALOGO.md#b43)  
**Directly unblocks**  —  
**Matrix references**  M3.3  
[Open in the dashboard](index.html#B44) · [Index](#area0)

<a id="w22"></a>
### W22 · Measure tunnelling through thin colliders in 3D

P1 · Investigate · Size L · physics

**Starting point**  The composition with the editor selects physics v0.1.0-alpha.5. The behaviour of fast objects needs to be measured in that version to avoid conclusions based only on the local tree.  
[`m11-m12/editor/go.mod`](../m11-m12/editor/go.mod)

**Work**  Vary the ratio between displacement per tick and wall thickness for a sphere, a capsule and a box. If contact is lost, evaluate a sweep to the first impact and substep limits.

**Acceptance**  Record the first problematic speed per shape and the cost per body. For the declared range, no object crosses the barrier without contact, and the replay keeps the order of impacts.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  M3.3  
[Open in the dashboard](index.html#W22) · [Index](#area0)

<a id="w23"></a>
### W23 · Control rest, rolling and joint stability

P2 · Partial · Size L · physics

**Starting point**  The selected version has bodies, friction and joints. Rolling spheres and chains under load require their own measurements of dissipation and stretch.  
[`m11-m12/editor/go.mod`](../m11-m12/editor/go.mod)

**Work**  Create trials of a sphere on a plane and a ramp, a stack and a ten-link chain. Compare configurable rolling resistance and solver iterations, preserving the previous behaviour by default.

**Acceptance**  Publish energy, time to rest, maximum stretch and cost per configuration. Rest is maintained without external impulses, and restoring midway preserves the results.

**Depends on**  —  
**Directly unblocks**  [B37](CATALOGO.md#b37)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#W23) · [Index](#area0)

<a id="w24"></a>
### W24 · Handle caves and bridges over solid terrain

P1 · Integrate · Size L · physics

**Starting point**  Height-based terrain represents solid ground below the surface. An underground passage needs an opening and colliders that distinguish ceiling from floor.  
[`m13-m16/trogon/cmd/internal/tour/tour.go`](../m13-m16/trogon/cmd/internal/tour/tour.go)

**Work**  Define where to remove the continuous surface and insert local collision geometry. Synchronise the swap with cell loading and with ground queries.

**Acceptance**  Traverse the roof of the cave, its interior and a bridge in both directions. Each query identifies the expected surface, and the character is not pushed out to the upper level after a reload.

**Depends on**  —  
**Directly unblocks**  [W28](CATALOGO.md#w28)  
**Matrix references**  M8-01  
[Open in the dashboard](index.html#W24) · [Index](#area0)

<a id="w25"></a>
### W25 · Prototype vehicles with suspension and per-wheel contact

P3 · Proposal · Size XL · physics

**Starting point**  The road tests provide paths for evaluating a physics extension. Vehicle behaviour requires distinguishing the contact, suspension and grip of each wheel.  
[`worlds/roadtest`](../worlds/roadtest)

**Work**  Build a reference vehicle with steering, brakes, torque and adjustable suspension. Record forces per wheel and test transitions between ground, bridge and ramp.

**Acceptance**  Compare braking at two grip levels, starting on a ramp, loss of contact and return to the ground. The same input sequence repeats stopping distance and contacts within the documented tolerance.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#W25) · [Index](#area0)


<a id="area18"></a>
## Gameplay

<a id="b31"></a>
### B31 · Remap controls by action, device and context

P1 · Proposal · Size L · input + gameplay

**Starting point**  Menu and game already consume input. An editable profile needs to reconcile simultaneous actions and accessibility preferences.  
[`gameui/input.go`](../gameui/input.go)

**Work**  Separate physical device and logical action. Define dead zones, curves, toggle or hold, menu priority and conflict handling. Reload the profile after reconnection.

**Acceptance**  Switching between keyboard and controller updates the hints. A conflict can be cancelled without losing the profile, there is always a way to go back and the logical route reproduces the same result.

**Depends on**  [B17](CATALOGO.md#b17)  
**Directly unblocks**  —  
**Matrix references**  U19, U19-editor, U19-labels, M3.2, M6.5  
[Open in the dashboard](index.html#B31) · [Index](#area0)

<a id="w12"></a>
### W12 · Version saved progress across game revisions

P1 · Proposal · Size L · gameplay

**Starting point**  The session has simulation checkpoints. Evolving the content requires deciding how to treat old fields and removed entities in persistent progress.  
[`waterworks/game/session/checkpoint.go`](../waterworks/game/session/checkpoint.go)

**Work**  Define a progress record with a version, stable IDs and testable migrations. Separate permanent information from transient state and keep a recoverable copy when writing.

**Acceptance**  Load an earlier save after renaming an item and removing a room. Confirm the destination defined in the migration, refuse a future version and recover the last intact save after an interrupted write.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  M6.3  
[Open in the dashboard](index.html#W12) · [Index](#area0)

<a id="w13"></a>
### W13 · Extract reusable interactions and objectives

P1 · Proposal · Size L · gameplay

**Starting point**  Waterworks connects actions to objects and to the session state. Another project needs to be able to define conditions, results and cancellation without depending on these rooms.  
[`waterworks/game/session/controller.go`](../waterworks/game/session/controller.go)

**Work**  Create operations to obtain an item, consume, activate and advance an objective with explicit preconditions. Handle two activations in the same tick and interruption by leaving the area.

**Acceptance**  Recreate the fuse and pump sequence and a key and door variant in another map. Each item is consumed at most once, and restoring midway preserves the objective.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#W13) · [Index](#area0)

<a id="w14"></a>
### W14 · Model abilities, attributes and temporary effects

P2 · Proposal · Size L · gameplay

**Starting point**  The core offers input actions. Abilities need their own rules for cost, duration, blocking and combination of effects.  
[`core/actions.go`](../core/actions.go)

**Work**  Implement data-driven definitions with attributes, state tags, cooldown in ticks and stackable or exclusive effects. Define the order of expiry, interruption and refund.

**Acceptance**  Test a sprint that consumes energy, a stun that interrupts it and two simultaneous bonuses. The replay and the checkpoint in the middle of the effect reproduce the same values per tick.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#W14) · [Index](#area0)


<a id="area19"></a>
## AI

<a id="w30"></a>
### W30 · Reuse perception and stimulus memory

P2 · Proposal · Size L · ai

**Starting point**  The session tests dialogue conditioned on visibility and also has distractions. These are concrete scenarios for extracting a reusable perception model.  
[`waterworks/game/session/dialogue_test.go`](../waterworks/game/session/dialogue_test.go)

**Work**  Represent source, sense, perceived position, intensity and validity in ticks. Apply range, obstructed vision and priority between noises and targets, with an explanation for each discard.

**Acceptance**  A closed door cuts off vision and sound follows the defined attenuation. The distraction expires at the expected tick, and restoring the memory reproduces the choice between two sources.

**Depends on**  —  
**Directly unblocks**  [W31](CATALOGO.md#w31)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#W30) · [Index](#area0)

<a id="w31"></a>
### W31 · Compose behaviours with traceable interruptions

P2 · Proposal · Size L · ai

**Starting point**  The patrol coordinates destinations and movement through game code. A configurable behaviour needs to explain why a task started or was interrupted.  
[`waterworks/game/session/patrol.go`](../waterworks/game/session/patrol.go)

**Work**  Model patrol, investigation and return states with typed memory and transition conditions. Cancel old path requests and record the rule that won at each tick.

**Acceptance**  During an investigation, close the passage and emit another stimulus. The old response is discarded, the agent resumes the patrol and the sequence of transitions remains the same in the replay.

**Depends on**  [W30](CATALOGO.md#w30)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#W31) · [Index](#area0)

<a id="w32"></a>
### W32 · Select positions with scored spatial queries

P2 · Proposal · Size L · ai

**Starting point**  The grid provides walkability and path queries. Choosing a cover position requires comparing several valid candidates.  
[`navigation/grid.go`](../navigation/grid.go)

**Work**  Generate nearby points, filter by range, visibility and access, and score distance and path cost. Define a stable tie-break and record the contribution of each criterion.

**Acceptance**  In a map with two equivalent cover positions, reversing the enumeration order keeps the choice. Blocking the first selects the second, and blocking both returns no valid position.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#W32) · [Index](#area0)


<a id="area20"></a>
## Worlds

<a id="b12"></a>
### B12 · Prove that terrain and biomes come from the graph

P1 · Validate · Size M · worlds + procedural

**Starting point**  Height generation and tiles exist. The relationship with the typed outputs must be traceable up to the boundary.  
[`worlds/terrain.go`](../worlds/terrain.go)

**Work**  Connect the height, moisture and cover fields to a common seed. Compare generation by region, by neighbour and in batch, including a transition between biomes.

**Acceptance**  Neighbouring cells agree in height and normal. The cover map maintains continuity and changing a local rule precisely identifies the affected cells.

**Depends on**  [B09](CATALOGO.md#b09) · [W16](CATALOGO.md#w16)  
**Directly unblocks**  [B13](CATALOGO.md#b13)  
**Matrix references**  WORLDS-01  
[Open in the dashboard](index.html#B12) · [Index](#area0)

<a id="b13"></a>
### B13 · Validate roads and landmarks across one hundred seeds

P1 · Validate · Size M · worlds + navigation

**Starting point**  A road generator and route trials exist. Connectivity needs to reach the agent with its actual constraints.  
[`worlds/roads.go`](../worlds/roads.go)

**Work**  Fix one hundred seeds in the report. Travel from the central point to each mandatory destination with the same agent radius and step height. Introduce an impassable slope as a control.

**Acceptance**  Each destination of the one hundred seeds is reachable, or the case stays open with seed, blocked cell and rule. The negative case reports the impossible climb without teleporting the agent.

**Depends on**  [B12](CATALOGO.md#b12) · [W05](CATALOGO.md#w05)  
**Directly unblocks**  —  
**Matrix references**  M8-04, WORLDS-02  
[Open in the dashboard](index.html#B13) · [Index](#area0)

<a id="b14"></a>
### B14 · Prevent publication of an interior with no solution

P1 · Validate · Size M · worlds + gameplay

**Starting point**  The interiors module contains a solver. Validity depends on keys, doors and objective.  
[`worlds/solve.go`](../worlds/solve.go)

**Work**  Generate the initial path, simulate inventory and door order and try to place the key behind its own lock. Check the solution in the game.

**Acceptance**  The valid route reaches the objective from the entrance. The invalid one identifies key and door, rejects publication and keeps the last playable room.

**Depends on**  [B09](CATALOGO.md#b09) · [W05](CATALOGO.md#w05)  
**Directly unblocks**  [B15](CATALOGO.md#b15)  
**Matrix references**  WORLDS-03  
[Open in the dashboard](index.html#B14) · [Index](#area0)

<a id="b15"></a>
### B15 · Play the same layout in two and three dimensions

P1 · Integrate · Size L · editor + worlds

**Starting point**  A layout representation exists and there are two projections. Equivalence must be defined in logical landmarks.  
[`procedural/layout.go`](../procedural/layout.go)

**Work**  Map room, connection and objective IDs to colliders in each projection. Record the route, lock a room and regenerate its neighbours.

**Acceptance**  Both runs visit the same landmarks in the same order and end in the same logical state. The locked room and its exits remain valid.

**Depends on**  [B14](CATALOGO.md#b14) · [B10](CATALOGO.md#b10) · [A06](CATALOGO.md#a06) · [A09](CATALOGO.md#a09)  
**Directly unblocks**  —  
**Matrix references**  WORLDS-04  
[Open in the dashboard](index.html#B15) · [Index](#area0)

<a id="b36"></a>
### B36 · Sculpt the terrain and paint vegetation in layers

P2 · Proposal · Size L · editor + worlds

**Starting point**  Height fields and biomes give a generated base. Manual intervention must survive a new seed.  
[`worlds/terrain.go`](../worlds/terrain.go)

**Work**  Store brush strokes separately from generation, with intensity, smoothing and an exclusion mask. Update collision, navigation and vegetation distribution only in the affected regions.

**Acceptance**  A painted trail crosses a seam without a step or a tree in the way. Changing the seed preserves the intervention, and undo restores the previous geometry and navigation.

**Depends on**  [B08](CATALOGO.md#b08) · [W17](CATALOGO.md#w17)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#B36) · [Index](#area0)


<a id="area21"></a>
## Operations

<a id="e34"></a>
### E34 · Trial a gradual rollout and return to the previous version

P3 · Proposal · Size L · trogon

**Starting point**  Local activation of the tools is a starting point. Continuous distribution of games needs to define who receives the version, how to recognise regressions and how to preserve player data.  
[`m13-m16/trogon/packaging/sdk-tools.sh`](../m13-m16/trogon/packaging/sdk-tools.sh)

**Work**  Create a trial environment with a pilot group, a stable version and stopping criteria. Use optional aggregated metrics for startup, crashes and reconnection. Check data compatibility before rolling back and keep a recoverable copy.

**Acceptance**  Simulate an increase in crashes, stop the promotion and restore the stable version in the pilot group. The rest remain unchanged. Users without collection enabled keep playing and the progress files remain recoverable.

**Depends on**  [E30](CATALOGO.md#e30) · [E33](CATALOGO.md#e33)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#E34) · [Index](#area0)


<a id="area22"></a>
## Platforms

<a id="b32"></a>
### B32 · Test monitor, presentation and pointer capture

P1 · Validate · Size M · platform + render

**Starting point**  Support varies by window. The schedule distinguishes screen identification, presentation modes and pointer lock.  
[`m13-m16/trogon/docs/platforms.md`](../m13-m16/trogon/docs/platforms.md)

**Work**  Change monitor in windowed and full-screen modes, refuse capture, toggle focus and request an unavailable mode. Record refresh rate, scale, usable area and the mode actually used.

**Acceptance**  The window returns to the visible area when the screen is removed. Losing focus releases the pointer. The fallback mode is indicated and the latency report records the correct monitor.

**Depends on**  [E23](CATALOGO.md#e23)  
**Directly unblocks**  —  
**Matrix references**  U24, U20-restore, U20, U21, M3.2, M4a.16, M6.8  
[Open in the dashboard](index.html#B32) · [Index](#area0)

<a id="e23"></a>
### E23 · Revalidate Linux on X11, Wayland and XWayland

P1 · Validate · Size M · trogon + upstream

**Starting point**  There are historical reports of spurious movement with a captured pointer and 150% scale, as well as observations about startup on XWayland. The cases need to be repeated on the integrated revision.  
[`m13-m16/trogon/docs/upstream/x11-scaled-lock.md`](../m13-m16/trogon/docs/upstream/x11-scaled-lock.md)

**Work**  Record compositor, scale, driver and effective backend. Measure cold start, capture of a stationary mouse, monitor change, loss and return of focus and text composition with an input method. Also check the executable on the declared Linux distributions and runtimes, including the game overlay when supported.

**Acceptance**  At 100% and 150% scale, the stationary cursor does not move the camera, capture is released on exit, the text is confirmed only once and the first image appears within the deadline recorded by the trial.

**Depends on**  [E02](CATALOGO.md#e02)  
**Directly unblocks**  [B32](CATALOGO.md#b32) · [E27](CATALOGO.md#e27) · [E35](CATALOGO.md#e35)  
**Matrix references**  U7b, U7c  
[Open in the dashboard](index.html#E23) · [Index](#area0)

<a id="e24"></a>
### E24 · Run the Windows distribution on a clean installation

P2 · Validate · Size L · trogon

**Starting point**  The SDK provides a tool for the Windows manifest and the matrix records cross-compilation. Manifest and compilation do not exercise devices or native installation.  
[`m13-m16/trogon/tools/winmanifest`](../m13-m16/trogon/tools/winmanifest)

**Work**  When the platform enters the qualification scope, check the embedded manifest and open a packaged sample on each advertised Windows architecture. Test a path with Unicode, per-monitor DPI, audio device change, controller, suspend and resume.

**Acceptance**  With neither Go nor a checkout, the game starts under a standard user, loads the scene, saves data in a writable area and returns from suspend without duplicating commands. Attach evidence of audio, focus and DPI per tested architecture.

**Depends on**  [E03](CATALOGO.md#e03)  
**Directly unblocks**  —  
**Matrix references**  M7.9  
[Open in the dashboard](index.html#E24) · [Index](#area0)

<a id="e25"></a>
### E25 · Validate the macOS application outside the development machine

P2 · Validate · Size L · trogon

**Starting point**  The macapp tool prepares the application structure. The package needs to be exercised on the declared macOS architectures and through the chosen distribution channel.  
[`m13-m16/trogon/tools/macapp`](../m13-m16/trogon/tools/macapp)

**Work**  When the platform enters the qualification scope, check Info.plist, resource paths, application identity and write permissions. Check signing and system assessment when the channel requires them. Trial opening from Finder, full screen, audio and reactivation.

**Acceptance**  On each tested architecture, a clean account opens the distributed copy without depending on the current directory, changes monitor, resumes sound and exits without a residual process. Record channel-specific restrictions.

**Depends on**  [E03](CATALOGO.md#e03)  
**Directly unblocks**  —  
**Matrix references**  M7.9  
[Open in the dashboard](index.html#E25) · [Index](#area0)

<a id="e26"></a>
### E26 · Check the WebAssembly game in the browser

P2 · Validate · Size L · trogon

**Starting point**  The builds file includes js/wasm. Compilation covers the binary and leaves open loading in the browser and the restrictions of Web APIs.  
[`m13-m16/builds.json`](../m13-m16/builds.json)

**Work**  Prepare a page with the loader compatible with the Go version, resources served over HTTP and a progress indicator. Trial audio activation, pointer capture, tab switching, storage limits and the absence of direct UDP.

**Acceptance**  In each advertised browser, load the scene with cold and warm cache and resume after hiding the tab. Simulate a missing resource and a denied permission. The page shows a recoverable failure and identifies unavailable features.

**Depends on**  [E03](CATALOGO.md#e03)  
**Directly unblocks**  —  
**Matrix references**  M7.5  
[Open in the dashboard](index.html#E26) · [Index](#area0)

<a id="e27"></a>
### E27 · Maintain a support matrix by feature and environment

P1 · Integrate · Size M · trogon

**Starting point**  The table distinguishes compilation, CI, source information and measurement. The seven compiled targets do not necessarily have the same execution coverage.  
[`m13-m16/trogon/docs/platforms.md`](../m13-m16/trogon/docs/platforms.md)

**Work**  Generate one row per target and columns for window, GPU, audio, controller, network, editor and tools. Link each claim to the revision and to the corresponding native, emulated or cross trial. Record alternatives and limitations.

**Acceptance**  All build targets appear, including those with no hardware available. Only results on the chosen revision promote a feature to tested. Missing or outdated evidence appears explicitly as pending.

**Depends on**  [E06](CATALOGO.md#e06) · [E23](CATALOGO.md#e23)  
**Directly unblocks**  [E35](CATALOGO.md#e35)  
**Matrix references**  NEXT-07, M7.8  
[Open in the dashboard](index.html#E27) · [Index](#area0)


<a id="area23"></a>
## Procedural

<a id="b09"></a>
### B09 · Reuse typed nodes between a forest and an indoor setting

P1 · Validate · Size M · procedural

**Starting point**  The code contains graph validation. Its breadth must be demonstrated by different spatial outputs.  
[`procedural/graph.go`](../procedural/graph.go)

**Work**  Share sampling and filters between tree distribution and object placement in a room. Inject an incompatible connection and a cycle in a subgraph.

**Acceptance**  The two valid graphs repeat their outputs for each seed. The invalid ones identify nodes and ports before execution and do not publish fragments.

**Depends on**  —  
**Directly unblocks**  [B10](CATALOGO.md#b10) · [B12](CATALOGO.md#b12) · [B14](CATALOGO.md#b14) · [W16](CATALOGO.md#w16) · [W17](CATALOGO.md#w17)  
**Matrix references**  PROCEDURAL-01  
[Open in the dashboard](index.html#B09) · [Index](#area0)

<a id="b10"></a>
### B10 · Inspect, run and apply a branch in Studio

P1 · Integrate · Size L · editor + procedural

**Starting point**  Graph editing and graph validation have their own code. The deliverable includes the route with viewport and undo.  
[`m11-m12/editor/procgraph/check.go`](../m11-m12/editor/procgraph/check.go)

**Work**  Navigate from the error to the connection, highlight the cell's outputs, redo only the branch and compare it with the previous version. Apply the preview as a single transaction.

**Acceptance**  An invalid connection is selectable, unrelated branches are not recalculated and a locked instance remains the same. Undo reverts the entire generation.

**Depends on**  [B09](CATALOGO.md#b09) · [B04](CATALOGO.md#b04)  
**Directly unblocks**  [B11](CATALOGO.md#b11) · [B15](CATALOGO.md#b15)  
**Matrix references**  PROCEDURAL-03  
[Open in the dashboard](index.html#B10) · [Index](#area0)

<a id="b11"></a>
### B11 · Compare a procedural proposal without changing the scene

P1 · Integrate · Size M · agents + editor

**Starting point**  Graph changes and laboratory suggestions have separate workflows.  
[`m11-m12/editor/procgraph/edits.go`](../m11-m12/editor/procgraph/edits.go)

**Work**  Run the proposal in an isolated copy for fixed seeds. Show changes by cell and by rule. Check source version and ranges before applying.

**Acceptance**  Local cases reject an old or out-of-range proposal. Cancelling preserves both original hashes. Accepting records the author and allows undo in one operation.

**Depends on**  [B10](CATALOGO.md#b10) · [W16](CATALOGO.md#w16) · [W07](CATALOGO.md#w07)  
**Directly unblocks**  —  
**Matrix references**  PROCEDURAL-04  
[Open in the dashboard](index.html#B11) · [Index](#area0)

<a id="w15"></a>
### W15 · Trace the origin of each generated instance

P1 · Partial · Size M · procedural

**Starting point**  The graph already types the connections and controls evaluation. To investigate a displaced instance, it is useful to know which inputs and operations produced it.  
[`procedural/graph.go`](../procedural/graph.go)

**Work**  Add optional tracing by output ID, node, seed, cell and inputs. Allow only the relevant section to be reproduced and limit the memory reserved for the history.

**Acceptance**  When an input is displaced, identify the first operation that changed the position. The output hashes match with tracing on and off.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  PROCEDURAL-03  
[Open in the dashboard](index.html#W15) · [Index](#area0)

<a id="w16"></a>
### W16 · Check incremental rebuilding at the borders

P1 · Validate · Size M · procedural

**Starting point**  The generator handles the reach of changes and cancellation by cell. Changes at the border can affect more than one neighbour.  
[`procedural/cells.go`](../procedural/cells.go)

**Work**  Compare full and incremental generation for edits at the centre, the edge and the corner. Cancel during an update and repeat in another cell order.

**Acceptance**  The ordered sets of IDs, transforms and bounds are equal for each seed. Cancellation keeps the last valid version, and cells out of reach remain intact.

**Depends on**  [B09](CATALOGO.md#b09)  
**Directly unblocks**  [B11](CATALOGO.md#b11) · [B12](CATALOGO.md#b12) · [W17](CATALOGO.md#w17)  
**Matrix references**  PROCEDURAL-02  
[Open in the dashboard](index.html#W16) · [Index](#area0)

<a id="w21"></a>
### W21 · Generate consistent watercourses and crossings

P2 · Proposal · Size L · worlds

**Starting point**  Road generation considers water and slope. Drainage networks and crossings require coordinating heights and routes in neighbouring cells.  
[`worlds/roads.go`](../worlds/roads.go)

**Work**  Derive channels and basins from the elevation, reserve banks and allow bridges or detours according to the route constraints. Explain failures with the seed and the affected section.

**Acceptance**  In maps with a valley, an island and a plateau, verify continuity at the borders and the absence of sections that climb against the defined flow. Each destination is reachable or receives a reproducible justification.

**Depends on**  —  
**Directly unblocks**  [R60](CATALOGO.md#r60)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#W21) · [Index](#area0)


<a id="area24"></a>
## SDK

<a id="b33"></a>
### B33 · Audit each fix kept in a fork

P1 · Integrate · Size M · SDK + maintainers

**Starting point**  The schedule separates items that are planned, submitted, postponed, kept locally and completed. An accepted change may not yet exist in the pinned version.  
[`m13-m16/trogon/docs/upstream/README.md`](../m13-m16/trogon/docs/upstream/README.md)

**Work**  For each row of the matrix, record the revision, minimal reproduction and behaviour with and without the adjustment. Also check differences in UI, GoGPU, wgpu and text that do not have a new published version.

**Acceptance**  Each adjustment has an owner and an objective condition for removal. Remove only in a test copy after reproducing the solution in the chosen version and passing both consumers. No automatic publication.

**Depends on**  [E01](CATALOGO.md#e01)  
**Directly unblocks**  —  
**Matrix references**  M3.1, M3.23  
[Open in the dashboard](index.html#B33) · [Index](#area0)

<a id="b35"></a>
### B35 · Version and distribute project extensions

P2 · Proposal · Size L · SDK + editor

**Starting point**  The editor already exposes extension. The plan broadens distribution and compatibility across different projects.  
[`m11-m12/editor/extension/extension.go`](../m11-m12/editor/extension/extension.go)

**Work**  Define manifest, dependencies, API version, targets, commands and resources. Resolve order, reject cycles and offer startup with optional extensions disabled.

**Acceptance**  Install the example in two clean projects, update and roll back. An incompatible version indicates the accepted range before starting, and disabling preserves project data.

**Depends on**  [E05](CATALOGO.md#e05)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#B35) · [Index](#area0)

<a id="e03"></a>
### E03 · Pin publishable SDK dependencies

P0 · Integrate · Size M · trogon

**Starting point**  The editor and render pseudo-versions in go.mod differ from the directories used by go.work. An external consumer resolves the published versions.  
[`m13-m16/trogon/go.mod`](../m13-m16/trogon/go.mod)

**Work**  Make the dependency revisions available first and update go.mod, go.sum and the SDK version table. Review transitive changes and eliminate dependence on local paths.

**Acceptance**  With a clean cache and GOWORK=off, go mod verify and go list -m all confirm the chosen revisions. A second run of go mod tidy leaves the tree intact.

**Depends on**  [E02](CATALOGO.md#e02)  
**Directly unblocks**  [E05](CATALOGO.md#e05) · [E06](CATALOGO.md#e06) · [E11](CATALOGO.md#e11) · [E12](CATALOGO.md#e12) · [E14](CATALOGO.md#e14) · [E24](CATALOGO.md#e24) · [E25](CATALOGO.md#e25) · [E26](CATALOGO.md#e26) · [E32](CATALOGO.md#e32)  
**Matrix references**  U0, M3.1  
[Open in the dashboard](index.html#E03) · [Index](#area0)

<a id="e05"></a>
### E05 · Trial the upgrade and rollback in consumer projects

P1 · Validate · Size M · trogon

**Starting point**  sdkverify exercises Waterworks and Playtest with the original dependency, the candidate and the rollback. The tool records outputs and run results.  
[`m13-m16/trogon/tools/sdkverify`](../m13-m16/trogon/tools/sdkverify)

**Work**  Run the sequence for the candidate version in disposable consumer directories. Attach the dependency diffs and explain behaviour or hash changes expected for the version.

**Acceptance**  Both projects compile and run in all three stages. The rollback restores the initial dependencies and results. A deliberately unavailable version generates an identifiable failure.

**Depends on**  [E03](CATALOGO.md#e03) · [W05](CATALOGO.md#w05)  
**Directly unblocks**  [B35](CATALOGO.md#b35) · [E12](CATALOGO.md#e12) · [E35](CATALOGO.md#e35)  
**Matrix references**  NEXT-05, M7.10  
[Open in the dashboard](index.html#E05) · [Index](#area0)

<a id="e12"></a>
### E12 · Distribute the SDK tools in a clean environment

P1 · Integrate · Size M · trogon

**Starting point**  The tools packaging covers Linux amd64 and there is a trial in a container without network, Go or Git. That result is separate from the game package.  
[`m13-m16/trogon/packaging/clean-machine.sh`](../m13-m16/trogon/packaging/clean-machine.sh)

**Work**  Connect the evidence to the release process. Check assetbake, scenefmt, toolcheck, versions.json, exported file, import and rollback with an unprivileged user.

**Acceptance**  Build twice from the same revision, compare the distributed files and run the set in a clean container. Corrupting a file must prevent activation and keep the previous installation usable.

**Depends on**  [E03](CATALOGO.md#e03) · [E05](CATALOGO.md#e05)  
**Directly unblocks**  [B48](CATALOGO.md#b48) · [E33](CATALOGO.md#e33)  
**Matrix references**  NEXT-06  
[Open in the dashboard](index.html#E12) · [Index](#area0)

<a id="e32"></a>
### E32 · Separate dependency alerts from approved updates

P2 · Integrate · Size M · trogon

**Starting point**  The weekly canary tests dependencies and candidate Go versions in a temporary copy. It can exit successfully even when it records regressions. The plugin updater has its own policy for eligible versions.  
[`m13-m16/trogon/tools/canary/main.go`](../m13-m16/trogon/tools/canary/main.go)

**Work**  Interpret the report of each stage, classify API incompatibility, download failure, fork change and test regression. Route the chosen update to the review workflow and the consumer verification workflow.

**Acceptance**  An incompatible dependency produces an alert with the module, version and first affected evidence check even when the canary exits with code zero. The advisory run leaves go.mod and go.sum intact and the candidate's CI remains independent.

**Depends on**  [E03](CATALOGO.md#e03)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#E32) · [Index](#area0)

<a id="e33"></a>
### E33 · Trace the provenance of the distributed package

P1 · Partial · Size M · trogon

**Starting point**  The tools package includes version and integrity checks. Game, tools, libraries, forks and artistic content require a verifiable relationship between the delivered items and the sources used.  
[`m13-m16/trogon/packaging/README.md`](../m13-m16/trogon/packaging/README.md)

**Work**  Generate an inventory of components and assets with version, source, hashes, licence notices and attribution where available. Link the manifest to the revision and to the authenticity mechanism chosen for each channel. Separate local integrity from confirmation of authorship.

**Acceptance**  Trace a binary and a resource to the recorded source. Flag items without distribution information. Replacement of both the package and the hash file is detected by an independent trust reference on the channel that requires it.

**Depends on**  [E11](CATALOGO.md#e11) · [E12](CATALOGO.md#e12)  
**Directly unblocks**  [E34](CATALOGO.md#e34) · [E35](CATALOGO.md#e35)  
**Matrix references**  M3.21, M6.2  
[Open in the dashboard](index.html#E33) · [Index](#area0)

<a id="w09"></a>
### W09 · Compare Go, Rust and C++ extensions in the same scenario

P1 · Validate · Size M · sdk

**Starting point**  The process-based extension examples solve the same flow. The tests can skip a language when no compiler is available.  
[`m13-m16/trogon/plugin/README.md`](../m13-m16/trogon/plugin/README.md)

**Work**  Run the same input in the three executables, keep the sequence of responses and simulate termination during a call. Distinguish an unavailable language from a passed test.

**Acceptance**  In 13 ticks, each example reproduces one isolated agent, one built field and 12 reuses. The interruption releases the process and prevents a partial response from being applied.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#W09) · [Index](#area0)

<a id="w10"></a>
### W10 · Reload logic without corrupting suspended tasks

P2 · Investigate · Size L · core

**Starting point**  Script execution associates tasks with their owner and fixes the order per tick. A suspended task contains state that may depend on the old version.  
[`core/script/script.go`](../core/script/script.go)

**Work**  Define the points at which logic can be swapped. Test recreating tasks from declared state and refuse swaps without a migration when there is execution in progress.

**Acceptance**  Swap the logic during a wait, remove the owner and restore the state in separate cases. No event fires twice, and an incompatible swap keeps the previous version executable.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  M3.4  
[Open in the dashboard](index.html#W10) · [Index](#area0)

<a id="w11"></a>
### W11 · Compile visual logic for deterministic execution

P2 · Proposal · Size XL · scripting

**Starting point**  The driver provides the time base for execution. Creating rules with a graph requires defining the types, flow and limits of the language.  
[`core/script/driver.go`](../core/script/driver.go)

**Work**  Start with events, conditions, values, actions and wait. Compile to versioned instructions with node identification, a step limit and diagnostics for cycles without a wait.

**Acceptance**  Reproduce a door with a timer in code and in a graph. Both generate the same sequence of actions, and an invalid cycle points to the node before the game session starts.

**Depends on**  —  
**Directly unblocks**  [A04](CATALOGO.md#a04)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#W11) · [Index](#area0)


<a id="area25"></a>
## Studio

<a id="a01"></a>
### A01 · Manipulate position, rotation and scale in 3D space

P1 · Partial · Size L · editor

**Starting point**  Dragging moves the marker in one plane and only writes on release. A selection can contain several entities, but the gesture stores a single identifier.  
[`m11-m12/editor/studio/drag.go`](../m11-m12/editor/studio/drag.go)

**Work**  Draw axis and plane handles, rotation rings and uniform scale. Offer a local or global pivot and convert the result to the parent's space without transforming the child twice.

**Acceptance**  Move a selected parent and child under non-uniform scale. The child receives the displacement once, Esc cancels the gesture and undo restores both in one step. Test orthographic and perspective cameras when available.

**Depends on**  —  
**Directly unblocks**  [R23](CATALOGO.md#r23)  
**Matrix references**  M4a.15, M4b.2  
[Open in the dashboard](index.html#A01) · [Index](#area0)

<a id="a02"></a>
### A02 · Compare and apply prefab changes

P1 · Integrate · Size L · editor

**Starting point**  The document expands nested instances and keeps references to the base and to the touched fields. The artist needs to understand the effect that changing the source has on the other copies.  
[`m11-m12/editor/document/prefab.go`](../m11-m12/editor/document/prefab.go)

**Work**  Show the base, local value and resolved value for each property. Allow reverting a field, promoting a change to the base and reviewing the list of affected instances before writing.

**Acceptance**  Create three instances, one nested and one with a local exception. Promote the color of one, preserve the exception of the other and undo after reopening. A missing source produces a diagnostic without deleting the instance.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  M4a.1, M4b.4  
[Open in the dashboard](index.html#A02) · [Index](#area0)

<a id="a03"></a>
### A03 · Edit materials in a graph with a preview

P2 · Proposal · Size XL · editor + render

**Starting point**  The editor manages materials by GUID and separates linear color from displayed color. The engine already accepts material programs and shader reloading.  
[`m11-m12/editor/material/document.go`](../m11-m12/editor/material/document.go)

**Work**  Create typed nodes for texture, UV, parameter, blend and PBR outputs. Generate the program and a table that maps compiler errors to nodes. Keep the last valid version running.

**Acceptance**  Compare a sphere using the current material with the equivalent graph version. A cycle, a missing texture and a connection between incompatible types each point to their origin. Undo restores the appearance without a restart.

**Depends on**  —  
**Directly unblocks**  [R56](CATALOGO.md#r56)  
**Matrix references**  M4b.11  
[Open in the dashboard](index.html#A03) · [Index](#area0)

<a id="a04"></a>
### A04 · Draw logic graphs and debug connections in Studio

P2 · Proposal · Size L · editor

**Starting point**  Studio's live tools run bounded operations on the selection. This serves editor commands, whereas a game requires events, state and execution at every step.  
[`m11-m12/editor/README.md`](../m11-m12/editor/README.md)

**Work**  Create a searchable library of nodes, typed connections, comments and groupings. Keep positions and breakpoints separate from the compiled logic. Associate the game's execution trace with each node and port so that values can be inspected at every step.

**Acceptance**  Create a lever connected to two lamps. Change only the position of the nodes and compare the executable data before and after. Pausing at the second connection shows the state of the first lamp. Clicking the diagnostic of an invalid port selects the responsible node.

**Depends on**  [W11](CATALOGO.md#w11)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A04) · [Index](#area0)

<a id="a05"></a>
### A05 · Inspect dependencies before moving assets

P1 · Integrate · Size M · editor + assets

**Starting point**  The browser indexes paths, importers and GUIDs without running an import that would change the project. Materials, character parts and scenes can point to the same file by different means.  
[`m11-m12/editor/browser/browser.go`](../m11-m12/editor/browser/browser.go)

**Work**  Build forward and reverse indexes that include references by path. Display orphaned assets, consumers and broken references. Prepare a preview of the move with the affected files and links.

**Acceptance**  Move a texture used by two materials and a part used by two characters. Rebuild in a clean folder and compare the links. Interrupting before confirmation does not modify any files.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  M4b.3  
[Open in the dashboard](index.html#A05) · [Index](#area0)

<a id="b27"></a>
### B27 · Restore panels, docking and density across monitors

P1 · Integrate · Size M · editor + ui

**Starting point**  Studio organises panels. The schedule distinguishes resizing, persistence and drag docking.  
[`m11-m12/editor/layout/layout.go`](../m11-m12/editor/layout/layout.go)

**Work**  Move dividers, swap panels, save the arrangement and disconnect the monitor with the highest scale. Simulate an invalid layout file and recover the default.

**Acceptance**  No necessary panel becomes inaccessible. Content and cursor match at 100%, 150% and 200%. Reopening preserves the valid arrangement and offers restoration in one action.

**Depends on**  —  
**Directly unblocks**  [B46](CATALOGO.md#b46)  
**Matrix references**  U3, U11a, U20-restore, U11b, U20, U11c, M4a.4, M4a.16, M4b.7  
[Open in the dashboard](index.html#B27) · [Index](#area0)

<a id="b28"></a>
### B28 · Consolidate numeric editing, colour, dragging and commands

P1 · Partial · Size M · editor + ui

**Starting point**  The inspector and the controls depend on start, update, confirm and cancel events.  
[`m11-m12/editor/inspector`](../m11-m12/editor/inspector)

**Work**  Apply the same contract to a numeric field, a colour swatch and a dragged reference. Check keyboard, menu, Esc and loss of focus during the preview.

**Acceptance**  One hundred drag events generate one edit that is undone at once. Esc produces zero changes and a resource of the wrong type leaves the previous value. Menu and shortcut have the same effect.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  U14a, U13a, U13b, U15, U13c, M4a.7, M4b.3, M4b.11  
[Open in the dashboard](index.html#B28) · [Index](#area0)

<a id="b34"></a>
### B34 · Review resource and scene changes by author

P2 · Proposal · Size L · editor + tools

**Starting point**  Conflict resolution has local support. Teams also need to understand the impact before saving together.  
[`m11-m12/editor/document/git_conflict.go`](../m11-m12/editor/document/git_conflict.go)

**Work**  Display semantic entity changes, asset previews, source and dependents. Query the provider's state and block concurrent editing of a binary when there is an explicit reservation.

**Acceptance**  Two authors change independent scenes without undue blocking. A reserved binary is flagged and disconnected mode neither loses work nor publishes changes.

**Depends on**  [E07](CATALOGO.md#e07) · [B01](CATALOGO.md#b01)  
**Directly unblocks**  —  
**Matrix references**  M5.6  
[Open in the dashboard](index.html#B34) · [Index](#area0)

<a id="b46"></a>
### B46 · Check viewport selection, suspension and resumption

P1 · Validate · Size M · editor + render

**Starting point**  The viewport is used to select and inspect the scene. The historical package includes on-demand rendering.  
[`m11-m12/editor/studio`](../m11-m12/editor/studio)

**Work**  Overlap entities at different depths and move the camera with fractional scale. Leave the window idle, resume on an event, resize and measure the first frame.

**Acceptance**  ID readback picks the visible object under the cursor. Decoration does not change the selection. At rest there is no continuous redrawing without reason and the first event presents again.

**Depends on**  [B27](CATALOGO.md#b27)  
**Directly unblocks**  —  
**Matrix references**  M4a.5, M4a.6, M4a.8, M4b.1, M4b.9  
[Open in the dashboard](index.html#B46) · [Index](#area0)


<a id="area26"></a>
## UI

<a id="a35"></a>
### A35 · Connect the screen preview to game data and actions

P1 · Integrate · Size L · UI + editor

**Starting point**  Studio edits .screen files from the ui/screen package and uses sample values for names defined by the program. The gameui package has its own compiler for components and bindings.  
[`m11-m12/editor/docs/screens.md`](../m11-m12/editor/docs/screens.md)

**Work**  Define which controls and data can be shared between the two paths. Offer typed test data and an action log in the preview, without running external commands. Identify properties with no equivalent before exporting. Also build a drag-and-drop inventory without writing code.

**Acceptance**  Build a health meter and a pause menu with known data. Compare the preview's values, actions and focus with those of the game. Renaming a binding must identify the affected control and prevent a silent translation.

**Depends on**  [B16](CATALOGO.md#b16)  
**Directly unblocks**  [B17](CATALOGO.md#b17)  
**Matrix references**  GAMEUI-02  
[Open in the dashboard](index.html#A35) · [Index](#area0)

<a id="a36"></a>
### A36 · Verify navigation and legibility across screen combinations

P1 · Integrate · Size M · UI + QA

**Starting point**  The router restores focus, consumes input and allows motion to be reduced. Studio already tests how screens fit in three aspect ratios and in one expanded artificial language.  
[`gameui/router.go`](../gameui/router.go)

**Work**  Build tests for keyboard and controller traversal, text scale, state contrast and reduced motion. List items with no focus path or with a clipped label and attach one capture per failure. Distinguish the two screen systems in the report.

**Acceptance**  At 4 by 3, 16 by 9 and 21 by 9, open pause, enter the options and go back with expanded text. Focus returns to the previous item and the confirm key does not reach the game. An intentional contrast failure identifies the color pair.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  GAMEUI-02, GAMEUI-03, U12, U12-pad, M6.9  
[Open in the dashboard](index.html#A36) · [Index](#area0)

<a id="a37"></a>
### A37 · Inspect interactive panels inside the 3D scene

P2 · Integrate · Size M · UI + render

**Starting point**  The pass draws panels after tone mapping and checks each pixel against the scene depth. The implementation already allows a screen point to be probed.  
[`m11-m12/render/worldui/pass.go`](../m11-m12/render/worldui/pass.go)

**Work**  Display in Studio the area of each panel and the path between pixel, local coordinate and control. Distinguish an occluded panel, a disabled control and an input dispute between two panels in different views.

**Acceptance**  Place two panels behind a column and test the exposed area and the hidden one. The click reaches only the nearest visible panel. Repeat in two views with different scales and check the returned identifier.

**Depends on**  [B16](CATALOGO.md#b16)  
**Directly unblocks**  —  
**Matrix references**  GAMEUI-04  
[Open in the dashboard](index.html#A37) · [Index](#area0)

<a id="b16"></a>
### B16 · Assemble HUD and pause without Studio modules

P1 · Validate · Size M · gameui

**Starting point**  The game UI module exposes components and navigation. The distribution must stay independent of the tool.  
[`gameui/component.go`](../gameui/component.go)

**Work**  Create a minimal windowless application with HUD and menu, validate data paths and cycles between components. Reorder items without changing their identities.

**Acceptance**  Stable IDs preserve focus and state. The application compiles without depending on the editor. Nonexistent bindings and circular references fail with a location before the first frame.

**Depends on**  —  
**Directly unblocks**  [A35](CATALOGO.md#a35) · [A37](CATALOGO.md#a37) · [B17](CATALOGO.md#b17)  
**Matrix references**  GAMEUI-01, M3.10  
[Open in the dashboard](index.html#B16) · [Index](#area0)

<a id="b17"></a>
### B17 · Prove focus and action consumption during animations

P1 · Validate · Size M · gameui + input

**Starting point**  A router and navigation exist. A confirmation while the menu is closing may also reach the game.  
[`gameui/router.go`](../gameui/router.go)

**Work**  Open and close pause with keyboard and controller while the transition is in progress. Disconnect the controller and change the selected widget during the animation.

**Acceptance**  Focus returns to the nearest valid control. One command triggers one action. The button used to continue does not cause a jump or attack on the first game tick.

**Depends on**  [B16](CATALOGO.md#b16) · [A35](CATALOGO.md#a35)  
**Directly unblocks**  [B31](CATALOGO.md#b31) · [B47](CATALOGO.md#b47)  
**Matrix references**  GAMEUI-03, U2, U12, U16, U12-pad, M3.10  
[Open in the dashboard](index.html#B17) · [Index](#area0)

<a id="b29"></a>
### B29 · Validate metrics, bidirectional writing and fallback fonts

P1 · Partial · Size L · text + ui

**Starting point**  The schedule records a fix to cursor selection and caveats about visual movement for bidirectional text.  
[`m13-m16/trogon/docs/upstream/README.md`](../m13-m16/trogon/docs/upstream/README.md)

**Work**  Test Arabic with digits, accented Portuguese, composite emoji and Japanese. Share metrics among measurement, line breaking and drawing. Check movement, deletion and selection by visual cluster.

**Acceptance**  Text does not clip glyphs or split combinations. Cursor and selection match at fractional scales. Capture warm layout costs and demonstrate font reuse.

**Depends on**  [B05](CATALOGO.md#b05)  
**Directly unblocks**  [B30](CATALOGO.md#b30)  
**Matrix references**  M4-06, U8, U5, U9, U10, U10-editor, U10-game, U5-fix, M3.9, M4a.16, M6.4  
[Open in the dashboard](index.html#B29) · [Index](#area0)

<a id="b30"></a>
### B30 · Localise a game without rebuilding its scenes

P2 · Proposal · Size L · UI + tools

**Starting point**  The screens and the text provide the points of consumption. The proposed deliverable includes the whole translation cycle.  
[`gameui/gameui.go`](../gameui/gameui.go)

**Work**  Extract stable keys, context, variables and plurals. Import catalogues, detect missing arguments and create an expanded test language. Switch language at runtime with per-key fallback.

**Acceptance**  Portuguese, a right-to-left language and expanded text keep values, focus and navigation. An invalid translation points to the key and variable without leaving the screen empty.

**Depends on**  [B29](CATALOGO.md#b29)  
**Directly unblocks**  —  
**Matrix references**  U10, U10-editor, U10-game, M3.19, M6.4  
[Open in the dashboard](index.html#B30) · [Index](#area0)


<a id="area27"></a>
## VFX

<a id="a31"></a>
### A31 · Assemble effects with reusable emitters

P2 · Proposal · Size L · editor + VFX

**Starting point**  The CPU emitter generates camera-facing particles from the step, the identifier and the motion and appearance properties. The duration and the interpolated size have fixed rules.  
[`effects/emitter.go`](../effects/emitter.go)

**Work**  Create an editable asset with continuous or burst emission, source shapes, intervals, size and opacity curves, and a material per emitter. Show playback, pause and seek in a test scene. Keep the simple format as a preset.

**Acceptance**  Reproduce the steam example with the same values as the API. Combine a burst and continuous smoke. With the same seed and instant, saving and reopening generates the same positions, ages and counts.

**Depends on**  —  
**Directly unblocks**  [A32](CATALOGO.md#a32) · [A34](CATALOGO.md#a34)  
**Matrix references**  M3.12  
[Open in the dashboard](index.html#A31) · [Index](#area0)

<a id="a32"></a>
### A32 · Draw trails and ribbons along a trajectory

P2 · Proposal · Size L · VFX + render

**Starting point**  The current pass prepares independent quads with additive or transparency blending. A sword or projectile trail needs to connect points from successive samples.  
[`m11-m12/render/billboard.go`](../m11-m12/render/billboard.go)

**Work**  Add a drawing path for ribbons with width and color by age, a minimum distance between samples and texture along the path. Break the segment at teleports and limit the history per effect.

**Acceptance**  Draw a curve, a stop and a teleport. The trail does not create a bridge between the endpoints of the jump and disappears when it expires. Rotating the camera along the ribbon's axis does not generate invalid values.

**Depends on**  [A31](CATALOGO.md#a31)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A32) · [Index](#area0)

<a id="a33"></a>
### A33 · Soften the intersection of particles with the scene

P2 · Partial · Size M · render

**Starting point**  Particles can receive light and fog. Opaque geometry limits visibility, but the particle's own depth is not written for later effects.  
[`m11-m12/render/README.md`](../m11-m12/render/README.md)

**Work**  Read the opaque depth and compute the distance to the fragment in scene units. Expose the softening distance per material. Keep the option off for sprites that need sharp edges.

**Acceptance**  Pass a smoke cloud through a wall. Measure the gradual reduction of opacity in the configured range and confirm that the effect does not go through the wall. With zero distance, recover the previous image.

**Depends on**  —  
**Directly unblocks**  [R33](CATALOGO.md#r33) · [R61](CATALOGO.md#r61)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A33) · [Index](#area0)

<a id="a34"></a>
### A34 · Measure the feasibility of GPU simulation

P3 · Investigate · Size XL · VFX + render

**Starting point**  The CPU computes all particles at each sampling and adds one entry per particle to the frame packet. This path allows the sampling to be repeated without a GPU.  
[`effects/README.md`](../effects/README.md)

**Work**  Prototype updating, culling and counting in GPU buffers without a readback every frame. Compare with the CPU in identical scenes. Separate purely visual effects from any event that changes the simulation.

**Acceptance**  Record CPU time, GPU time, memory and data traffic at three emission volumes and two resolutions. Publish the break-even point or recommend keeping the CPU. Turning off the new path preserves the game state and replay.

**Depends on**  [A31](CATALOGO.md#a31) · [R04](CATALOGO.md#r04)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#A34) · [Index](#area0)


<a id="area28"></a>
## Life in the world

<a id="l01"></a>
### L01 · Choose features per campaign without changing existing games

Optional · P1 · Integrate · Size M · SDK + editor

**Starting point**  The native Pineford example offers four independent command-line options, off by default. All 16 combinations passed the state and reload test. Studio does not expose these options yet.  
[`village/main.go`](../village/main.go)

**Work**  Show routines, strolls, requests and persistent objects as independent choices. A game without options must continue along the original path. Identify the selection in the save and preserve the file if the selection is incompatible.

**Acceptance**  Test all 16 combinations in the integrated game. With everything off, the route, the data package and the reference cost are preserved. Enabling only objects requires neither characters nor an AI clock.

**Depends on**  —  
**Directly unblocks**  [L02](CATALOGO.md#l02) · [L03](CATALOGO.md#l03) · [L06](CATALOGO.md#l06) · [L07](CATALOGO.md#l07) · [L08](CATALOGO.md#l08) · [L11](CATALOGO.md#l11)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#L01) · [Index](#area0)

<a id="l02"></a>
### L02 · Give each resident a daily routine

Optional · P1 · Integrate · Size L · AI + editor

**Starting point**  Pineford displays four residents. Nia and Tom have work shifts, a break and rest. The game starts at eight o'clock and allows waiting four hours. The example uses routines written in Go.  
[`village/game.go`](../village/game.go)

**Work**  Edit schedules, workplace, rest and free time. Associate the resident's ID with the visible character and the game clock. Show the difference between traveling to work and already being at work.

**Acceptance**  Follow a resident for two days. They leave home, arrive at work, rest and return. The start of a work animation depends on arrival. An invalid schedule points to the time or destination.

**Depends on**  [L01](CATALOGO.md#l01)  
**Directly unblocks**  [L04](CATALOGO.md#l04) · [L05](CATALOGO.md#l05) · [L12](CATALOGO.md#l12)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#L02) · [Index](#area0)

<a id="l03"></a>
### L03 · Allow autonomous strolls between points of interest

Optional · P1 · Partial · Size L · AI + navigation

**Starting point**  The example already interpolates movement between cells and shows the characters in the village. The route depends on the seed and the visit. Agents do not yet negotiate passage with each other.  
[`village/view.go`](../village/view.go)

**Work**  Apply the permitted radius, preferences, costs, closed doors and local avoidance. Allow strolls without a schedule and a schedule without strolls.

**Acceptance**  Observe a free resident visit different places, go around a blocked passage or wait if all paths close. No position jumps and no passing through collisions. Repeat with a fixed seed.

**Depends on**  [L01](CATALOGO.md#l01)  
**Directly unblocks**  [L12](CATALOGO.md#l12)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#L03) · [Index](#area0)

<a id="l04"></a>
### L04 · Interrupt and resume activities in response to events

Optional · P1 · Partial · Size L · AI + gameplay

**Starting point**  The B key makes residents with routines seek shelter for 90 seconds. An event can carry over from one shift to another. The alarm is global and does not yet consider individual perception.  
[`village/game.go`](../village/game.go)

**Work**  Connect danger, calls for help and conversation to the character's senses. Give precedence to fleeing, expire stimuli, reserve shelter places and invalidate an activity whose target no longer exists.

**Acceptance**  Trigger an alarm at the end of the working day. Only those who perceive it seek shelter. When it ends, each resident follows the current shift. Save during the alarm and repeat without duplicating the reaction.

**Depends on**  [L02](CATALOGO.md#l02)  
**Directly unblocks**  [L12](CATALOGO.md#l12)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#L04) · [Index](#area0)

<a id="l05"></a>
### L05 · Share resources and opportunities among residents

Optional · P2 · Proposal · Size L · AI + gameplay

**Starting point**  The schedule has destinations but does not decide who uses a workbench, a bed or a chair that is already occupied.  
[`worlds/life/life.go`](../worlds/life/life.go)

**Work**  Declare usage positions, capacity and reservation deadlines. Score choices by need, preference and walking distance. Release the place if the resident gives up, disappears or is interrupted.

**Acceptance**  With two workers and one workbench, only one uses it. The other waits or finds an alternative. A save in the middle of the dispute keeps the same winner and allows the place to be reused.

**Depends on**  [L02](CATALOGO.md#l02)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#L05) · [Index](#area0)

<a id="l06"></a>
### L06 · Generate requests based on who is in the world

Optional · P1 · Partial · Size L · gameplay + quests

**Starting point**  In Pineford, E requests or delivers a letter. The map shows the recipient's position and the game grants one coin on delivery. The restart test verifies that the request and the reward persist.  
[`village/game.go`](../village/game.go)

**Work**  Separate offer, acceptance and refusal, store the dialogue in the journal and allow withdrawal. Add fetch and help templates with preconditions, eligible locations, alternatives and waiting time. Use the game's records if the other features are off.

**Acceptance**  Generate one delivery with stationary residents and another with strolls. Require presence at the recipient's current address, persist the acceptance, reward once and prevent repetition on the same day. With no candidate, explain the reason.

**Depends on**  [L01](CATALOGO.md#l01)  
**Directly unblocks**  [L12](CATALOGO.md#l12)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#L06) · [Index](#area0)

<a id="l07"></a>
### L07 · Simulate residents outside the visible region

Optional · P1 · Integrate · Size L · worlds + AI

**Starting point**  Advance skips idle periods and advances whole route segments up to the next decision. A test crosses midnight, an alarm and a shift change. The result matches advancing second by second.  
[`worlds/life/life.go`](../worlds/life/life.go)

**Work**  Integrate the record with the actual loading of terrains and interiors. Measure the pathfinding cost when advancing days and preserve decisions across region transitions.

**Acceptance**  Travel far away, sleep and return. Compare with continuous execution in short steps. Same destinations, requests and deadlines, with no duplicated residents. Record the cost for 100 and 1,000 people.

**Depends on**  [L01](CATALOGO.md#l01)  
**Directly unblocks**  [L12](CATALOGO.md#l12)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#L07) · [Index](#area0)

<a id="l08"></a>
### L08 · Keep every dropped object on the ground

Optional · P1 · Partial · Size L · gameplay + physics

**Starting point**  Pineford allows a lantern and a hammer to be dropped. The fall uses a vertical trajectory computed down to the ground. It is possible to save during the fall and recover the same image. There is no physical stacking and no interior.  
[`village/view.go`](../village/view.go)

**Work**  Connect the real inventory, throwing and physical rest. Record the final pose in the correct region. Add distinct interior spaces, scale, modifiers and objects in motion when saving. Avoid IDs tied to the lifetime of a scene.

**Acceptance**  Drop two items of the same type on different surfaces. Leave, let several days pass, restart and compare ID, state and pose. Picking up one leaves only the other. No time limit removes the player's objects.

**Depends on**  [L01](CATALOGO.md#l01)  
**Directly unblocks**  [L09](CATALOGO.md#l09) · [L10](CATALOGO.md#l10)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#L08) · [Index](#area0)

<a id="l09"></a>
### L09 · Restore each object once when returning to the region

Optional · P1 · Integrate · Size L · worlds + saves

**Starting point**  The example draws only the objects in the vicinity. TestRestart leaves that region, resumes a save in another process, returns and picks up one of the two tools. There is no duplication.  
[`village/game_test.go`](../village/game_test.go)

**Work**  Use the persistent ID to create or update a single entity. Store changes to objects that came from the scenery so that the original generation does not put them back on the ground. Reconcile boundaries, reloading and transfer to a container.

**Acceptance**  Take an original object from the table, drop it in the neighboring region, cross the boundary ten times and reopen the campaign. It never reappears on the table. The item exists once, at the destination or in the inventory.

**Depends on**  [L08](CATALOGO.md#l08)  
**Directly unblocks**  [L12](CATALOGO.md#l12)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#L09) · [Index](#area0)

<a id="l10"></a>
### L10 · Define who can pick up, store or claim objects

Optional · P2 · Proposal · Size L · gameplay + AI

**Starting point**  Physical possession is separate from ownership. The library does not choose permissions, punishments or the reaction of third parties.  
[`worlds/life/items.go`](../worlds/life/items.go)

**Work**  Let the game authorize or forbid collection by third parties. Exclude protected or quest items from cleanup and automatic collection. Separate explicitly abandoned objects from objects left temporarily.

**Acceptance**  Without authorization, a resident walks past a player's tool and it stays where it was. With explicit authorization, a single person picks up the tool. Reopening shows the correct carrier and owner.

**Depends on**  [L08](CATALOGO.md#l08)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#L10) · [Index](#area0)

<a id="l11"></a>
### L11 · Verify the complete save in the distributed game

Optional · P1 · Validate · Size M · QA + SDK

**Starting point**  Pineford writes the player's state, character positions, the inventory, requests and rewards to a temporary file before the swap. The tests reject a truncated file, a different seed or incompatible options.  
[`village/save.go`](../village/save.go)

**Work**  Write the optional section together with the game in a single recoverable operation. Include the clock, requests, inventory and entities. Simulate an interrupted write and a seed change. Do not alter the last valid copy.

**Acceptance**  Close the program and open it in another process. Compare position, IDs, requests and objects. A read failure leaves the current game intact. Also verify a campaign with only objects enabled.

**Depends on**  [L01](CATALOGO.md#l01)  
**Directly unblocks**  [L12](CATALOGO.md#l12)  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#L11) · [Index](#area0)

<a id="l12"></a>
### L12 · Prove a complete journey with events and objects

Optional · P1 · Validate · Size M · QA + gameplay

**Starting point**  A two-process test already combines an alarm, waiting, leaving the region, delivery and collection. The example started in Xvfb, and the image test with software Vulkan confirmed pixel equality when restoring the game. Validation on physical hardware and in a game session with audio is still missing.  
[`village/game_test.go`](../village/game_test.go)

**Work**  In an original village, follow a delivery, trigger an alarm, drop two tools and cross a boundary. Save, close, reopen and look for the recipient at the new location. Repeat with each option turned off separately.

**Acceptance**  Complete the delivery once and verify both objects. Pick up one, return after another journey and find only the other. Turning off any feature preserves the behaviors contracted by the remaining features.

**Depends on**  [L02](CATALOGO.md#l02) · [L03](CATALOGO.md#l03) · [L04](CATALOGO.md#l04) · [L06](CATALOGO.md#l06) · [L07](CATALOGO.md#l07) · [L09](CATALOGO.md#l09) · [L11](CATALOGO.md#l11)  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#L12) · [Index](#area0)


<a id="area29"></a>
## Audio

<a id="w35"></a>
### W35 · Measure spatial continuity of moving sources

P1 · Validate · Size M · audio3d

**Starting point**  The module already tests source passes and the Doppler effect. Continuous listening also depends on listener movement and on the boundaries between blocks.  
[`audio3d/flyby_test.go`](../audio3d/flyby_test.go)

**Work**  On the CPU, simulate approach, rest, departure, lateral pass, listener rotation and a teleport marked as a discontinuity. Vary the block size and compare gain, frequency and perceived position.

**Acceptance**  The frequency follows the predicted direction before and after the pass. Publish the largest jump between blocks, verify the absence of invalid values and confirm the direction of movement by listening.

**Depends on**  [W34](CATALOGO.md#w34)  
**Directly unblocks**  —  
**Matrix references**  NEXT-01  
[Open in the dashboard](index.html#W35) · [Index](#area0)

<a id="w36"></a>
### W36 · Combine rooms, obstruction and reverb in passages

P2 · Integrate · Size L · audio3d

**Starting point**  Waterworks organises the ambient sources, and the audio stack has geometry, rooms and effects. The transition between enclosed spaces brings these mechanisms together.  
[`waterworks/game/sound/scene.go`](../waterworks/game/sound/scene.go)

**Work**  Link openings to door state, smooth the direct gain and the reverb send, and invalidate paths when a room is unloaded. Keep the geometry calculation outside the audio output routine.

**Acceptance**  Record the same pump with the door open, closed and during the crossing. Verify the expected order of the gains, the absence of orphaned voices and no allocation in the mix after warm-up.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  M3.8  
[Open in the dashboard](index.html#W36) · [Index](#area0)

<a id="w37"></a>
### W37 · Create adaptive music and data-driven sound events

P2 · Proposal · Size L · mixer

**Starting point**  The game already defines sound events and the Mixer offers buses and effects. An interactive score needs to schedule changes in musical time.  
[`waterworks/game/sound/cues.go`](../waterworks/game/sound/cues.go)

**Work**  Define layers, tempo, bars, transitions and voice limits in a validated resource. Compile the changes before mixing and allow the state of the pumps to control the intensity.

**Acceptance**  Trigger the same event at three points in a bar. The layer enters at the configured boundary with the same sample index for different block sizes and respects the voice limit.

**Depends on**  —  
**Directly unblocks**  —  
**Matrix references**  Plan extension  
[Open in the dashboard](index.html#W37) · [Index](#area0)
