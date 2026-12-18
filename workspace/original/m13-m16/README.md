# M13 through M16

This local workspace adds the SDK at `b263ee3` (alpha.15) to the [Studio and Render work](../m11-m12/README.md). The two workspaces share the edited Studio and Render sources. Changes are local. No installed editor or published SDK has been updated.

## M13 · Character animation and dialogue

![Studio showing Beacon and the character controls](beacon-1440.png)

From this directory, open the [skinned robot](../m11-m12/editor/docs/character-preview.md) with Go 1.27.

```sh
export GOWORK="$PWD/go.work" CGO_ENABLED=0
go run ../m11-m12/editor/cmd/editor -project ../m11-m12/editor/character/testdata -scene level.scene -character mesh.character
```

Press **C**. Try **F5** for the greeting, **Space** to pause, the arrow keys to step and **F5** to stop. **Enter** edits the selected line and **Ctrl+N** creates a new one. **Tab** switches fields. Press **Enter** to apply the edit or **Esc** to discard it. **Ctrl+Z** undoes an applied edit. **Ctrl+S** saves the preset.

Press **R** to [edit the rig](rig-960.png). Pick a joint on the model, nudge its rotation or position and audition the greeting. You can also edit [slots and attachment constraints](../m11-m12/editor/docs/characters.md#edit-the-rig). **Reset joint** removes that joint’s correction. **Esc** returns to the character view.

Press **I** for the [motion clip picker](clips-960.png). Select **Look around**, **Little hop** or **Double take** with the arrow keys. **F5** previews on a copy and stops playback. **Enter** attaches the motion to the line in one undo step. **Esc** cancels selection. [See the result at frame 12](motion-1440.png).

Press **K** to [edit body keys](keys-1440.png). Select **Head**, then **Page Down** to reach the key at 0.5 seconds on the greeting. Drag the time bar or use **Left/Right** to find a frame. Adjust yaw, pitch or roll to create a key at that time. Changes take effect immediately. **Ctrl+Z** undoes one change and **Esc** returns to the character view.

Apply **Little hop** and press **K**, then **I** to cycle through [translation and scale keys](translation-960.png). These tracks edit the copy saved with the line. The original glTF stays unchanged.

Press **F** to [edit face keys](face-1440.png). Choose **Speech** and press **Page Down** to reach the first viseme. Change its weight or mouth shape, then try **Gaze**, **Blinks** or an expression such as **Brow up**. Use **F5** to hear the edited performance and **Esc** to leave the timeline after playback stops.

Press **H** to [adjust the key light and ambient fill](lighting-960.png). Lighting affects the mesh preview for this session. **Default** restores the original lighting.

[Small-window key editor](keys-960.png) · [Dialogue form](dialogue-960.png) · [Authoring and playback](../m11-m12/editor/docs/characters.md)

The preview uses CPU shading, embedded base color textures, joint weights, morphs, gaze and body tracks. The importer supports self-contained glTF and GLB clips with linear or stepped joint motion. The preview composites translucent materials per pixel in linear color space under [bounded layer and image budgets](../m11-m12/editor/docs/character-preview.md#limits). The camera and rim light are fixed.

Studio played the sample greeting on a private Linux PipeWire sink. The sink monitor captured a peak of 22,051 on a signed 16-bit stream. Physical speaker output and perceived lip sync still need review.

## M14 · Multiplayer SDK

From this directory run `CGO_ENABLED=0 go run ./trogon/examples/multiplayer`. The example uses the [public networking packages](trogon/docs/multiplayer.md) and a simulated link. A separate consumer module reached tick 480 with matching state hash `b4e322e679b73090` after a 2.5 second outage, 100 ms round trip and 5% packet loss. The [loopback UDP check](trogon/docs/multiplayer.md#check-a-live-connection-between-processes) also ran with a native Linux amd64 host and a QEMU arm64 guest. Each session timed out, reconnected and matched 120 confirmed hashes through tick 480. Physical arm64 hardware and a link between machines still need testing. The host keeps command history throughout the match.

## M15 · Accessibility and stability

Press **Ctrl+Enter** to focus the Studio controls, **Tab** or **Shift+Tab** to move and **Enter** to activate a control. The [accessibility guide](../m11-m12/editor/docs/accessibility.md) describes what an embedding app can read. On Linux, pass `-atspi` to publish visible controls, including field values, to the accessibility bus. The bridge is off by default. The optional `-atspi-actions` flag allows bus clients to activate visible controls, including edits and saves. Enable actions only on a trusted bus. A native libatspi client activated a switch and checked disabled controls on a private test bus. Separate Studio tests cover real commands, dialogs, timeline scrubbing and stale requests. Visible controls inside the Screen designer and its preview now appear as read-only entries. Text field values and placeholders stay private. Custom canvas content, spoken output in Orca and native bridges on other operating systems still need work.

On Linux with a single Go processor, the SDK now waits for child exit through a pollable process descriptor when available. It still uses the standard process wait to collect status. The fallback handles systems without pidfds.

The [single-core measurements](single-core.json) pinned the unchanged `TestRunawayBuildKilled` to logical CPU 0 on Linux amd64. Four of five baseline runs missed the budget. All six runs with the fix passed. The median p99 of the simulated editor workload went from 17.38 ms to 1.36 ms. These values measure the frame loop during runaway child processes. They do not measure game rendering.

```sh
cd trogon/headless/child
CGO_ENABLED=0 go test -exec 'taskset -c 0' -short -count=6 -v -run '^TestRunawayBuildKilled$' .
```

## M16 · Release checks

From the directory containing this file run the commands below. Each command emits a JSON report and returns a failing exit code on errors. Tests must report an explicit pass, so a skipped or missing required test fails the check.

```sh
go test ./check
go run ./check
go run ./check -vulkan -matrix
TROGON_QEMU_AARCH64=qemu-aarch64-static go run ./check -vulkan -arm64 -udp -atspi
go run ./check -builds-only
```

On Windows use `go run ./check -dx12`. On macOS use `go run ./check -metal`. Each requires a real adapter for that backend and compares the output of both shader paths. Without the flags the portable shader tests still exercise HLSL and MSL generation.

Use `go run ./check -arm64 -udp` on an ARM64 host with `TROGON_QEMU_AARCH64` unset. The ARM64 checks include live input and recorded replay against a fixed polygon state hash. Setting the QEMU variable runs those tests under emulation and labels the result accordingly.

Use `-udp` for two local processes. Set `TROGON_QEMU_AARCH64` to a QEMU user-mode executable to run the guest as Linux arm64. Without it both processes use the host architecture. The Linux `-atspi` check requires [the private registry and Python bindings](../m11-m12/editor/docs/accessibility.md#testing-on-a-private-bus). Use `-builds-only` separately from runtime checks.

The [validation report](validation.json) covers Studio, shader module reuse, adapter limits, target shader generation, sparse morph indexing, post-process volumes, dynamic resolution, one-way platforms, convex polygons, rigid body simulation and replay, rig slots, joint offsets, motion import, translation, scale, body and face keys, preview lighting, transparency, accessible actions, multiplayer with an emulated arm64 guest, a private AT-SPI client, allocations, Linux process tests and Vulkan parity. The Vulkan checks used Mesa lavapipe and included the 2D map pixel comparison. The SDK allocation test now attributes the GPU fork's stacks to the GPU library. In isolated runs the software backend used 6,906,637 bytes per frame against 16,777,216 allowed. Vulkan used 17,640 against 100,000.

The [cross-build report](builds.json) covers the Studio command, SDK window command, [camera demo](../m11-m12/render/docs/post-processing.md) and multiplayer example on Linux, Windows and macOS for amd64 and arm64, plus js/wasm. It provides compile evidence only. Native device runs, browser playback and the [Waterworks frame-time comparison](../m11-m12/render/docs/native-shaders.md#waterworks-traversal) remain open before beta sign-off.
