# Plan traceability

[Plan](PLANO.md) · [Catalogue](CATALOGO.md) · [Dashboard](index.html)

The link shows where to investigate and how to prove the result. The criterion on the original line still applies in full. One task can contribute to more than one result. The prerequisites below are those of the source. In the catalogue, dependencies show the technical order of the proposed activities.

## SDK queue

| Source | Required result | Module | Original prerequisites | Tasks |
|---|---|---|---|---|
| [M3-01](../m13-m16/trogon/docs/roadmap.md#L19) | Reproduce the first divergence from the sample project | waterworks | — | [W01](CATALOGO.md#w01) |
| [M3-02](../m13-m16/trogon/docs/roadmap.md#L20) | Measure input to presentation in the three rooms | render | — | [R03](CATALOGO.md#r03) · [R02](CATALOGO.md#r02) |
| [M3-03](../m13-m16/trogon/docs/roadmap.md#L21) | Reproduce the positioning failure in isolation | physics | — | [W02](CATALOGO.md#w02) |
| [M3-04](../m13-m16/trogon/docs/roadmap.md#L22) | Recover physical audio when switching devices | waterworks | — | [W34](CATALOGO.md#w34) |
| [M3-05](../m13-m16/trogon/docs/roadmap.md#L23) | Reconcile the 64-character test with the actual capacity | animation | — | [B06](CATALOGO.md#b06) |
| [M3-06](../m13-m16/trogon/docs/roadmap.md#L24) | Explain why the patrol is blocked after the door change | navigation | — | [W27](CATALOGO.md#w27) |
| [M3-07](../m13-m16/trogon/docs/roadmap.md#L25) | Repeat a nightly failure from a report | trogon | — | [W03](CATALOGO.md#w03) · [W08](CATALOGO.md#w08) |
| [M4-01](../m13-m16/trogon/docs/roadmap.md#L31) | Reconcile changes and preserve both conflicting candidates | core | — | [B01](CATALOGO.md#b01) |
| [M4-02](../m13-m16/trogon/docs/roadmap.md#L32) | Recover unsaved edits across several rooms | editor | M4-01 | [B02](CATALOGO.md#b02) |
| [M4-03](../m13-m16/trogon/docs/roadmap.md#L33) | Cancel and repeat the background import | assets | — | [B03](CATALOGO.md#b03) |
| [M4-04](../m13-m16/trogon/docs/roadmap.md#L34) | Isolate the preview from the document being edited | editor | M4-02, M4-03 | [B04](CATALOGO.md#b04) |
| [M4-05](../m13-m16/trogon/docs/roadmap.md#L35) | Complete rooms 4 to 6 in Studio and check repeatability | waterworks | M4-04 | [W04](CATALOGO.md#w04) |
| [M4-06](../m13-m16/trogon/docs/roadmap.md#L36) | Separate text composition from shortcuts | editor | — | [B05](CATALOGO.md#b05) · [B29](CATALOGO.md#b29) |
| [M8-01](../m13-m16/trogon/docs/roadmap.md#L48) | Cross contiguous terrains with a character and a rigid body without rebuilding the level | physics | — | [W40](CATALOGO.md#w40) · [W24](CATALOGO.md#w24) |
| [M8-02](../m13-m16/trogon/docs/roadmap.md#L49) | Reproduce the set of loaded terrains after restoring | worlds | M8-01 | [W40](CATALOGO.md#w40) · [W18](CATALOGO.md#w18) |
| [M8-03](../m13-m16/trogon/docs/roadmap.md#L50) | Switch terrain detail without opening cracks | worlds | M8-02 | [B07](CATALOGO.md#b07) |
| [M8-04](../m13-m16/trogon/docs/roadmap.md#L51) | Respect step height and reach every landmark | navigation | — | [W40](CATALOGO.md#w40) · [B13](CATALOGO.md#b13) |
| [M8-05](../m13-m16/trogon/docs/roadmap.md#L52) | Change the seed or range in the inspector and undo | editor | M8-03 | [B08](CATALOGO.md#b08) |
| [M8-06](../m13-m16/trogon/docs/roadmap.md#L53) | Match the tour hashes when headless, windowed and after restoration | trogon | M8-03, M8-04 | [W40](CATALOGO.md#w40) · [B07](CATALOGO.md#b07) |
| [M9-01](../m13-m16/trogon/docs/roadmap.md#L63) | Instantiate the parts and weights of a reproducible character | characters | — | [B18](CATALOGO.md#b18) |
| [M9-02](../m13-m16/trogon/docs/roadmap.md#L64) | Plant the feet without modifying the physical body | animation | M8-01, M9-01 | [B19](CATALOGO.md#b19) · [A24](CATALOGO.md#a24) |
| [M9-03](../m13-m16/trogon/docs/roadmap.md#L65) | Scale joints, triangles and updates with distance | render | M9-01 | [R66](CATALOGO.md#r66) · [B06](CATALOGO.md#b06) |
| [M9-04](../m13-m16/trogon/docs/roadmap.md#L66) | Reach the destinations with one hundred agents on the navigation mesh | navigation | M8-04 | [W29](CATALOGO.md#w29) · [B20](CATALOGO.md#b20) |
| [M9-05](../m13-m16/trogon/docs/roadmap.md#L67) | Transfer the pose to the articulated body and resume the animation | physics | M8-01, M9-01 | [W26](CATALOGO.md#w26) |
| [M9-06](../m13-m16/trogon/docs/roadmap.md#L68) | Review speech and movement in the crowd of one hundred people | trogon | M9-02, M9-03, M9-04 | [B20](CATALOGO.md#b20) · [W38](CATALOGO.md#w38) |
| [M10-01](../m13-m16/trogon/docs/roadmap.md#L97) | Compare per-tick states across architectures | trogon | — | [E14](CATALOGO.md#e14) · [E18](CATALOGO.md#e18) |
| [M10-02](../m13-m16/trogon/docs/roadmap.md#L98) | Transport authenticated and encrypted commands under network failures | netcode | — | [B22](CATALOGO.md#b22) · [E20](CATALOGO.md#e20) |
| [M10-03](../m13-m16/trogon/docs/roadmap.md#L99) | Measure prediction, correction and step repetition | netcode | M10-01, M10-02 | [B23](CATALOGO.md#b23) · [E17](CATALOGO.md#e17) |
| [M10-04](../m13-m16/trogon/docs/roadmap.md#L100) | Join late and resume the session with a synchronization check | netcode | M10-03 | [E15](CATALOGO.md#e15) · [E16](CATALOGO.md#e16) · [E18](CATALOGO.md#e18) |
| [M10-05](../m13-m16/trogon/docs/roadmap.md#L101) | Converge across architectures with 100 ms of delay and 5% loss | trogon | M8-06, M10-04 | [B24](CATALOGO.md#b24) · [E15](CATALOGO.md#e15) |
| [LAB-01](../m13-m16/trogon/docs/roadmap.md#L120) | Reuse a scenario in another project | playtest | — | [W05](CATALOGO.md#w05) |
| [LAB-02](../m13-m16/trogon/docs/roadmap.md#L121) | Locate the first change before the objective fails | editor | LAB-01 | [W06](CATALOGO.md#w06) |
| [LAB-03](../m13-m16/trogon/docs/roadmap.md#L122) | Inspect suggestions from Codex and Claude Code without automatic execution | agents | LAB-01 | [W07](CATALOGO.md#w07) |
| [LAB-04](../m13-m16/trogon/docs/roadmap.md#L123) | Compare competing proposals on a changed scene | agents | M4-01, LAB-03 | [W39](CATALOGO.md#w39) · [B01](CATALOGO.md#b01) |
| [LAB-05](../m13-m16/trogon/docs/roadmap.md#L124) | Export a reproducible regression with no private data | playtest | LAB-02, M3-07 | [W08](CATALOGO.md#w08) |
| [NEXT-01](../m13-m16/trogon/docs/roadmap.md#L130) | Measure source continuity with a moving listener | audio3d | — | [W35](CATALOGO.md#w35) |
| [NEXT-02](../m13-m16/trogon/docs/roadmap.md#L131) | Run 2D alongside 3D with isolated projections | render | — | [A06](CATALOGO.md#a06) · [A12](CATALOGO.md#a12) |
| [NEXT-03](../m13-m16/trogon/docs/roadmap.md#L132) | Edit, save, play and undo the 2D map | editor | NEXT-02, M4-04 | [A08](CATALOGO.md#a08) · [A09](CATALOGO.md#a09) · [A12](CATALOGO.md#a12) |
| [NEXT-04](../m13-m16/trogon/docs/roadmap.md#L133) | Reproduce the package bytes in two clean paths | assets | M4-03 | [E08](CATALOGO.md#e08) · [E11](CATALOGO.md#e11) |
| [NEXT-05](../m13-m16/trogon/docs/roadmap.md#L134) | Update two consumers and restore the previous version | trogon | LAB-01 | [E05](CATALOGO.md#e05) |
| [NEXT-06](../m13-m16/trogon/docs/roadmap.md#L135) | Check the Linux SDK distribution on a clean machine | trogon | NEXT-05 | [E12](CATALOGO.md#e12) |
| [NEXT-07](../m13-m16/trogon/docs/roadmap.md#L136) | Link each support statement to a piece of evidence | trogon | — | [E27](CATALOGO.md#e27) |
| [PROCEDURAL-01](../m13-m16/trogon/docs/roadmap.md#L144) | Reuse typed spatial nodes and reject cycles | procedural | — | [B09](CATALOGO.md#b09) |
| [PROCEDURAL-02](../m13-m16/trogon/docs/roadmap.md#L145) | Regenerate only the dependent region without leaving partial work | procedural | PROCEDURAL-01 | [W16](CATALOGO.md#w16) |
| [PROCEDURAL-03](../m13-m16/trogon/docs/roadmap.md#L146) | Investigate a branch beside the view and undo the generation | editor | PROCEDURAL-01, M4-04 | [B10](CATALOGO.md#b10) · [W15](CATALOGO.md#w15) |
| [PROCEDURAL-04](../m13-m16/trogon/docs/roadmap.md#L147) | Compare a proposed edit using fixed seeds | agents | PROCEDURAL-02, PROCEDURAL-03, LAB-03 | [B11](CATALOGO.md#b11) |
| [WORLDS-01](../m13-m16/trogon/docs/roadmap.md#L155) | Generate terrain and biomes without seams | worlds | PROCEDURAL-02 | [B12](CATALOGO.md#b12) · [B07](CATALOGO.md#b07) |
| [WORLDS-02](../m13-m16/trogon/docs/roadmap.md#L156) | Reach landmarks by road on one hundred seeds | worlds | WORLDS-01, LAB-01 | [B13](CATALOGO.md#b13) |
| [WORLDS-03](../m13-m16/trogon/docs/roadmap.md#L157) | Publish only interiors with a solvable objective | worlds | PROCEDURAL-01, LAB-01 | [B14](CATALOGO.md#b14) |
| [WORLDS-04](../m13-m16/trogon/docs/roadmap.md#L158) | Keep the locked room on the same route in 2D and 3D | editor | WORLDS-03, PROCEDURAL-03, NEXT-03 | [B15](CATALOGO.md#b15) |
| [GAMEUI-01](../m13-m16/trogon/docs/roadmap.md#L166) | Lay out game components without the editor | gameui | — | [B16](CATALOGO.md#b16) |
| [GAMEUI-02](../m13-m16/trogon/docs/roadmap.md#L167) | Create health and inventory on the canvas and test screen aspect ratios | editor | GAMEUI-01, M4-04 | [A35](CATALOGO.md#a35) · [A36](CATALOGO.md#a36) |
| [GAMEUI-03](../m13-m16/trogon/docs/roadmap.md#L168) | Animate, navigate and restore focus without leaking actions | gameui | GAMEUI-02 | [B17](CATALOGO.md#b17) · [A36](CATALOGO.md#a36) |
| [GAMEUI-04](../m13-m16/trogon/docs/roadmap.md#L169) | Activate a 3D panel exactly once and respect occlusion | render | GAMEUI-01 | [A37](CATALOGO.md#a37) |
| [CHARACTERS-01](../m13-m16/trogon/docs/roadmap.md#L177) | Reimport parts with compatible identity and pose | characters | — | [A15](CATALOGO.md#a15) · [B21](CATALOGO.md#b21) |
| [CHARACTERS-02](../m13-m16/trogon/docs/roadmap.md#L178) | Combine body, eyes, face and speech with a maximum error of one animation frame | characters | CHARACTERS-01 | [A20](CATALOGO.md#a20) · [A21](CATALOGO.md#a21) · [W38](CATALOGO.md#w38) · [B18](CATALOGO.md#b18) |
| [CHARACTERS-03](../m13-m16/trogon/docs/roadmap.md#L179) | Measure GPU cost and review crowd appearance transitions | render | CHARACTERS-01, M3-05 | [R66](CATALOGO.md#r66) · [B06](CATALOGO.md#b06) |
| [CHARACTERS-04](../m13-m16/trogon/docs/roadmap.md#L180) | Reopen a character, listen to the dialogue and undo the part swap | editor | CHARACTERS-02, CHARACTERS-03, M4-04 | [B21](CATALOGO.md#b21) · [A21](CATALOGO.md#a21) |

## External dependencies

The [list of changes](../m13-m16/trogon/docs/blueprint/13-roadmap.md) collects needs by library. The [local schedule](../m13-m16/trogon/docs/upstream/README.md) details separate uses of some of them. The dates are provisional indications of need. Track all of them in [B33](CATALOGO.md#b33). A fix closed upstream still requires checking the version the game consumes.

| Schedule | Goal | Package | Recorded status | Stated date | Related tasks |
|---|---|---|---|---|---|
| [U0](../m13-m16/trogon/docs/upstream/README.md#L17) | UI version compatible with the pinned modules | M3.1 | Done on the schedule | 2026-12-14 | [E03](CATALOGO.md#e03) |
| [U19](../m13-m16/trogon/docs/upstream/README.md#L18) | Key label according to the active layout | M3.2 | Carried in the fork | 2026-12-21 | [B05](CATALOGO.md#b05) · [B31](CATALOGO.md#b31) |
| [U24](../m13-m16/trogon/docs/upstream/README.md#L19) | Alternative to refused pointer capture | M3.2 | Done on the schedule | 2026-12-21 | [B32](CATALOGO.md#b32) |
| [U8](../m13-m16/trogon/docs/upstream/README.md#L20) | Measurement by the same glyph shaper used for drawing | M3.9 | Filed | 2027-01-11 | [B29](CATALOGO.md#b29) |
| [U1](../m13-m16/trogon/docs/upstream/README.md#L21) | Composition in the host program's frame | M3.10 | Carried in the fork | 2027-01-18 | [R12](CATALOGO.md#r12) |
| [U2](../m13-m16/trogon/docs/upstream/README.md#L22) | Event consumption and focus query | M3.10 | Carried in the fork | 2027-01-18 | [B17](CATALOGO.md#b17) |
| [U3](../m13-m16/trogon/docs/upstream/README.md#L23) | Origin, scale and size of the GPU view | M3.10 | Carried in the fork | 2027-01-18 | [B27](CATALOGO.md#b27) |
| [U5](../m13-m16/trogon/docs/upstream/README.md#L24) | Cost of reading font tables and outlines | M3.10 | Done on the schedule | 2027-01-18 | [E29](CATALOGO.md#e29) · [B29](CATALOGO.md#b29) |
| [U9](../m13-m16/trogon/docs/upstream/README.md#L25) | Line breaking based on real metrics | M3.10 | Carried in the fork | 2027-01-18 | [B29](CATALOGO.md#b29) |
| [U10](../m13-m16/trogon/docs/upstream/README.md#L26) | Font family and fallback fonts | M3.10 | Carried in the fork | 2027-01-18 | [B29](CATALOGO.md#b29) · [B30](CATALOGO.md#b30) |
| [U12](../m13-m16/trogon/docs/upstream/README.md#L27) | Directional navigation, scope and controller | M3.10 | Carried in the fork | 2027-01-18 | [B17](CATALOGO.md#b17) · [A36](CATALOGO.md#a36) |
| [U16](../m13-m16/trogon/docs/upstream/README.md#L28) | Replaceable clock in tests | M3.10 | Carried in the fork | 2027-01-18 | [W01](CATALOGO.md#w01) · [B17](CATALOGO.md#b17) |
| [U11a](../m13-m16/trogon/docs/upstream/README.md#L29) | Resizing of docked panels | M4a.4 | Carried in the fork | 2027-03-15 | [B27](CATALOGO.md#b27) |
| [U14a](../m13-m16/trogon/docs/upstream/README.md#L30) | Menu item shortcut | M4a.4 | Planned | 2027-03-15 | [B28](CATALOGO.md#b28) |
| [U6](../m13-m16/trogon/docs/upstream/README.md#L31) | Tree cache and navigation after expansion | M4a.6 | Planned | 2027-03-29 | [A39](CATALOGO.md#a39) |
| [U19-editor](../m13-m16/trogon/docs/upstream/README.md#L32) | Key label according to the active layout | M4a.16 | Planned | 2027-03-29 | [B05](CATALOGO.md#b05) · [B31](CATALOGO.md#b31) |
| [U20-restore](../m13-m16/trogon/docs/upstream/README.md#L33) | Monitors, restoration and full screen | M4a.16 | Planned | 2027-03-29 | [B32](CATALOGO.md#b32) · [B27](CATALOGO.md#b27) |
| [U10-editor](../m13-m16/trogon/docs/upstream/README.md#L34) | Font family and fallback fonts | M4a.16 | Planned | 2027-03-29 | [B29](CATALOGO.md#b29) · [B30](CATALOGO.md#b30) |
| [U13a](../m13-m16/trogon/docs/upstream/README.md#L35) | End of drag and confirmation | M4a.7 | Filed | 2027-04-12 | [B28](CATALOGO.md#b28) |
| [U13b](../m13-m16/trogon/docs/upstream/README.md#L36) | Numeric field | M4a.7 | Planned | 2027-04-12 | [B28](CATALOGO.md#b28) |
| [U14b](../m13-m16/trogon/docs/upstream/README.md#L37) | Undo with focus in text | M4a.7 | Carried in the fork | 2027-04-12 | [B05](CATALOGO.md#b05) |
| [U7a](../m13-m16/trogon/docs/upstream/README.md#L38) | Composition in the text field | M4a.7 | Carried in the fork | 2027-04-12 | [B05](CATALOGO.md#b05) |
| [U7b](../m13-m16/trogon/docs/upstream/README.md#L39) | Input method on Wayland | M4a.7 | Carried in the fork | 2027-04-12 | [B05](CATALOGO.md#b05) · [E23](CATALOGO.md#e23) |
| [U15](../m13-m16/trogon/docs/upstream/README.md#L40) | Drag and drop in the window | M4b.3 | Planned | 2027-05-24 | [B28](CATALOGO.md#b28) |
| [U13c](../m13-m16/trogon/docs/upstream/README.md#L41) | Color picker | M4b.3 | Planned | 2027-05-24 | [B28](CATALOGO.md#b28) |
| [U11b](../m13-m16/trogon/docs/upstream/README.md#L42) | Workspace persistence | M4b.7 | Planned | 2027-06-14 | [B27](CATALOGO.md#b27) |
| [U22](../m13-m16/trogon/docs/upstream/README.md#L43) | Graphics memory budget and usage | M4b.8 | Draft | 2027-07-05 | [R19](CATALOGO.md#r19) · [R66](CATALOGO.md#r66) |
| [U10-game](../m13-m16/trogon/docs/upstream/README.md#L44) | Font family and fallback fonts | M6.4 | Planned | 2027-09-06 | [B29](CATALOGO.md#b29) · [B30](CATALOGO.md#b30) |
| [U12-pad](../m13-m16/trogon/docs/upstream/README.md#L45) | Directional navigation, scope and controller | M6.5 | Planned | 2027-09-13 | [B17](CATALOGO.md#b17) · [A36](CATALOGO.md#a36) |
| [U19-labels](../m13-m16/trogon/docs/upstream/README.md#L46) | Key label according to the active layout | M6.5 | Planned | 2027-09-13 | [B05](CATALOGO.md#b05) · [B31](CATALOGO.md#b31) |
| [U20](../m13-m16/trogon/docs/upstream/README.md#L47) | Monitors, restoration and full screen | M6.8 | Planned | 2027-09-13 | [B32](CATALOGO.md#b32) · [B27](CATALOGO.md#b27) |
| [U21](../m13-m16/trogon/docs/upstream/README.md#L48) | Presentation mode and refresh rate | M6.8 | Planned | 2027-09-13 | [B32](CATALOGO.md#b32) · [R03](CATALOGO.md#r03) |
| [U23](../m13-m16/trogon/docs/upstream/README.md#L49) | Reading and writing the pipeline cache | M6.7 | Planned | 2027-09-27 | [R16](CATALOGO.md#r16) |
| [U5-fix](../m13-m16/trogon/docs/upstream/README.md#L50) | Cost of reading font tables and outlines | M7.2 | Carried in the fork | 2027-10-25 | [E29](CATALOGO.md#e29) · [B29](CATALOGO.md#b29) |
| [U22-budget](../m13-m16/trogon/docs/upstream/README.md#L51) | Graphics memory budget and usage | M7.2 | Planned | 2027-10-25 | [R19](CATALOGO.md#r19) · [R66](CATALOGO.md#r66) |
| [U7c](../m13-m16/trogon/docs/upstream/README.md#L52) | XIM composition on X11 | Later | Deferred | - | [B05](CATALOGO.md#b05) · [E23](CATALOGO.md#e23) |
| [U11c](../m13-m16/trogon/docs/upstream/README.md#L53) | Docking by dragging | Later | Deferred | - | [B27](CATALOGO.md#b27) |
| [U18](../m13-m16/trogon/docs/upstream/README.md#L54) | Accessible tree and adapters | Later | Deferred | - | [A38](CATALOGO.md#a38) · [A39](CATALOGO.md#a39) · [A40](CATALOGO.md#a40) · [A41](CATALOGO.md#a41) |

## Technical record from M3 to M7

Use this as an index for re-evaluating decisions. The source is historical. The old deadlines and plugin names were not adopted. The link shows the closest task for checking the original scope, including details that did not become a current requirement. M3.1 and M3-01 belong to separate lists.

| Historical package | Topic to check | Where to review |
|---|---|---|
| [M3.1](../migration/god3-final/docs/blueprint/13-roadmap.md#L252) | Decisions and dependency versions | [E03](CATALOGO.md#e03) · [B33](CATALOGO.md#b33) |
| [M3.2](../migration/god3-final/docs/blueprint/13-roadmap.md#L253) | Input, camera and routes | [B31](CATALOGO.md#b31) · [B32](CATALOGO.md#b32) · [W01](CATALOGO.md#w01) |
| [M3.3](../migration/god3-final/docs/blueprint/13-roadmap.md#L254) | Pushers, sensors and interaction queries | [B44](CATALOGO.md#b44) · [W22](CATALOGO.md#w22) |
| [M3.4](../migration/god3-final/docs/blueprint/13-roadmap.md#L255) | Scripts, asynchronous work and resumption | [B43](CATALOGO.md#b43) · [W10](CATALOGO.md#w10) |
| [M3.5](../migration/god3-final/docs/blueprint/13-roadmap.md#L256) | Skin and animation import | [A15](CATALOGO.md#a15) · [A19](CATALOGO.md#a19) |
| [M3.6](../migration/god3-final/docs/blueprint/13-roadmap.md#L257) | Events and GPU deformation | [B06](CATALOGO.md#b06) · [B18](CATALOGO.md#b18) |
| [M3.7](../migration/god3-final/docs/blueprint/13-roadmap.md#L258) | Navigation and partial results | [W27](CATALOGO.md#w27) · [W28](CATALOGO.md#w28) |
| [M3.8](../migration/god3-final/docs/blueprint/13-roadmap.md#L259) | Audio and occlusion between rooms | [W34](CATALOGO.md#w34) · [W36](CATALOGO.md#w36) |
| [M3.9](../migration/god3-final/docs/blueprint/13-roadmap.md#L260) | Text composition and atlas | [B29](CATALOGO.md#b29) |
| [M3.10](../migration/god3-final/docs/blueprint/13-roadmap.md#L262) | Integration of UI, input and drawing | [B16](CATALOGO.md#b16) · [B17](CATALOGO.md#b17) |
| [M3.11](../migration/god3-final/docs/blueprint/13-roadmap.md#L263) | Subscenes and transition through doors | [W19](CATALOGO.md#w19) · [B43](CATALOGO.md#b43) |
| [M3.12](../migration/god3-final/docs/blueprint/13-roadmap.md#L264) | CPU particles and sorting | [A31](CATALOGO.md#a31) · [R58](CATALOGO.md#r58) |
| [M3.13](../migration/god3-final/docs/blueprint/13-roadmap.md#L265) | Graphics profiles and HDR environment | [B45](CATALOGO.md#b45) · [R65](CATALOGO.md#r65) |
| [M3.14](../migration/god3-final/docs/blueprint/13-roadmap.md#L271) | Automatic route and measurement noise | [R02](CATALOGO.md#r02) · [W01](CATALOGO.md#w01) · [B42](CATALOGO.md#b42) |
| [M3.15](../migration/god3-final/docs/blueprint/13-roadmap.md#L272) | Gameplay and initial rooms | [W01](CATALOGO.md#w01) · [W02](CATALOGO.md#w02) |
| [M3.16](../migration/god3-final/docs/blueprint/13-roadmap.md#L251) | Material and skin stability | [B45](CATALOGO.md#b45) |
| [M3.17](../migration/god3-final/docs/blueprint/13-roadmap.md#L267) | Scenarios and replay format | [W05](CATALOGO.md#w05) · [W08](CATALOGO.md#w08) |
| [M3.18](../migration/god3-final/docs/blueprint/13-roadmap.md#L266) | Settings persistence | [B47](CATALOGO.md#b47) |
| [M3.19](../migration/god3-final/docs/blueprint/13-roadmap.md#L261) | Text and pluralization | [B30](CATALOGO.md#b30) |
| [M3.20](../migration/god3-final/docs/blueprint/13-roadmap.md#L273) | First external test | [B38](CATALOGO.md#b38) |
| [M3.21](../migration/god3-final/docs/blueprint/13-roadmap.md#L268) | File rules and local review | [E07](CATALOGO.md#e07) · [E33](CATALOGO.md#e33) · [B42](CATALOGO.md#b42) |
| [M3.22](../migration/god3-final/docs/blueprint/13-roadmap.md#L269) | Scheduled trials and approvals | [W03](CATALOGO.md#w03) · [E06](CATALOGO.md#e06) |
| [M3.23](../migration/god3-final/docs/blueprint/13-roadmap.md#L270) | Dependencies and fork maintenance | [B33](CATALOGO.md#b33) |
| [M4a.1](../migration/god3-final/docs/blueprint/13-roadmap.md#L424) | Instantiate a prefab and verify batch limits | [A02](CATALOGO.md#a02) · [B42](CATALOGO.md#b42) |
| [M4a.2](../migration/god3-final/docs/blueprint/13-roadmap.md#L425) | Room and level documents | [B02](CATALOGO.md#b02) |
| [M4a.3](../migration/god3-final/docs/blueprint/13-roadmap.md#L426) | Model, journal, undo and conditional writing | [B01](CATALOGO.md#b01) · [B02](CATALOGO.md#b02) |
| [M4a.4](../migration/god3-final/docs/blueprint/13-roadmap.md#L427) | Main window | [B27](CATALOGO.md#b27) |
| [M4a.5](../migration/god3-final/docs/blueprint/13-roadmap.md#L428) | Camera and scene view | [B46](CATALOGO.md#b46) |
| [M4a.6](../migration/god3-final/docs/blueprint/13-roadmap.md#L429) | Hierarchy | [A39](CATALOGO.md#a39) · [B46](CATALOGO.md#b46) |
| [M4a.7](../migration/god3-final/docs/blueprint/13-roadmap.md#L430) | Inspector and text | [B05](CATALOGO.md#b05) · [B28](CATALOGO.md#b28) |
| [M4a.8](../migration/god3-final/docs/blueprint/13-roadmap.md#L431) | On-demand drawing | [B46](CATALOGO.md#b46) |
| [M4a.9](../migration/god3-final/docs/blueprint/13-roadmap.md#L432) | Rooms 4 and 5 and carried object | [W04](CATALOGO.md#w04) · [W19](CATALOGO.md#w19) |
| [M4a.10](../migration/god3-final/docs/blueprint/13-roadmap.md#L433) | Replay in the editor | [W06](CATALOGO.md#w06) |
| [M4a.11](../migration/god3-final/docs/blueprint/13-roadmap.md#L434) | Recovery from the journal | [B02](CATALOGO.md#b02) |
| [M4a.12](../migration/god3-final/docs/blueprint/13-roadmap.md#L435) | Structural conflicts | [B01](CATALOGO.md#b01) |
| [M4a.13](../migration/god3-final/docs/blueprint/13-roadmap.md#L436) | Schemas and ID ownership | [E07](CATALOGO.md#e07) · [B42](CATALOGO.md#b42) |
| [M4a.14](../migration/god3-final/docs/blueprint/13-roadmap.md#L437) | Read model for the panels | [A39](CATALOGO.md#a39) |
| [M4a.15](../migration/god3-final/docs/blueprint/13-roadmap.md#L438) | Subscenes and hierarchy | [W19](CATALOGO.md#w19) · [A01](CATALOGO.md#a01) |
| [M4a.16](../migration/god3-final/docs/blueprint/13-roadmap.md#L439) | Linux desktop integration | [B27](CATALOGO.md#b27) · [B29](CATALOGO.md#b29) · [B32](CATALOGO.md#b32) |
| [M4b.1](../migration/god3-final/docs/blueprint/13-roadmap.md#L529) | Selection by ID | [B46](CATALOGO.md#b46) |
| [M4b.2](../migration/god3-final/docs/blueprint/13-roadmap.md#L530) | Manipulators and snapping | [A01](CATALOGO.md#a01) |
| [M4b.3](../migration/god3-final/docs/blueprint/13-roadmap.md#L531) | Asset browser, thumbnails and pickers | [A05](CATALOGO.md#a05) · [B28](CATALOGO.md#b28) |
| [M4b.4](../migration/god3-final/docs/blueprint/13-roadmap.md#L532) | Prefab overrides and copying | [A02](CATALOGO.md#a02) |
| [M4b.5](../migration/god3-final/docs/blueprint/13-roadmap.md#L533) | Preview and recovery after failure | [B04](CATALOGO.md#b04) · [B41](CATALOGO.md#b41) |
| [M4b.6](../migration/god3-final/docs/blueprint/13-roadmap.md#L534) | Background conversion | [B03](CATALOGO.md#b03) · [E09](CATALOGO.md#e09) |
| [M4b.7](../migration/god3-final/docs/blueprint/13-roadmap.md#L535) | Studio restart and recovery | [B02](CATALOGO.md#b02) · [B27](CATALOGO.md#b27) |
| [M4b.8](../migration/god3-final/docs/blueprint/13-roadmap.md#L536) | Room 6 and graphics budget | [W04](CATALOGO.md#w04) · [R19](CATALOGO.md#r19) |
| [M4b.9](../migration/god3-final/docs/blueprint/13-roadmap.md#L537) | Selection and overlays | [B46](CATALOGO.md#b46) |
| [M4b.10](../migration/god3-final/docs/blueprint/13-roadmap.md#L538) | Asset transactions | [B03](CATALOGO.md#b03) · [E07](CATALOGO.md#e07) |
| [M4b.11](../migration/god3-final/docs/blueprint/13-roadmap.md#L539) | Material documents | [A03](CATALOGO.md#a03) · [B28](CATALOGO.md#b28) |
| [M4b.12](../migration/god3-final/docs/blueprint/13-roadmap.md#L540) | Game isolation | [B04](CATALOGO.md#b04) |
| [M5.1](../migration/god3-final/docs/blueprint/13-roadmap.md#L619) | Running-editor API and performance | [B41](CATALOGO.md#b41) · [R05](CATALOGO.md#r05) |
| [M5.2](../migration/god3-final/docs/blueprint/13-roadmap.md#L620) | Comparing and discarding changes | [W39](CATALOGO.md#w39) · [B01](CATALOGO.md#b01) |
| [M5.3](../migration/god3-final/docs/blueprint/13-roadmap.md#L621) | Authorship and reversal of proposals | [W39](CATALOGO.md#w39) |
| [M5.4](../migration/god3-final/docs/blueprint/13-roadmap.md#L622) | Scenarios and captures through the API | [W06](CATALOGO.md#w06) · [W08](CATALOGO.md#w08) |
| [M5.5](../migration/god3-final/docs/blueprint/13-roadmap.md#L623) | Helper processes and protection checks | [B41](CATALOGO.md#b41) · [B42](CATALOGO.md#b42) |
| [M5.6](../migration/god3-final/docs/blueprint/13-roadmap.md#L624) | Scene merging and auditing | [B01](CATALOGO.md#b01) · [B34](CATALOGO.md#b34) |
| [M5.7](../migration/god3-final/docs/blueprint/13-roadmap.md#L625) | Rooms 7 and 8 | [B40](CATALOGO.md#b40) |
| [M5.8](../migration/god3-final/docs/blueprint/13-roadmap.md#L626) | Agent control and reconnection | [B41](CATALOGO.md#b41) |
| [M5.9](../migration/god3-final/docs/blueprint/13-roadmap.md#L627) | Queue fairness and limits | [B41](CATALOGO.md#b41) |
| [M5.10](../migration/god3-final/docs/blueprint/13-roadmap.md#L628) | API compliance and documentation | [B42](CATALOGO.md#b42) |
| [M6.1](../migration/god3-final/docs/blueprint/13-roadmap.md#L718) | Incremental package and cold start | [E08](CATALOGO.md#e08) · [E11](CATALOGO.md#e11) |
| [M6.2](../migration/god3-final/docs/blueprint/13-roadmap.md#L719) | Package, signing and failures | [E11](CATALOGO.md#e11) · [E33](CATALOGO.md#e33) · [E30](CATALOGO.md#e30) |
| [M6.3](../migration/god3-final/docs/blueprint/13-roadmap.md#L720) | Saves and reference cases | [W12](CATALOGO.md#w12) · [B43](CATALOGO.md#b43) |
| [M6.4](../migration/god3-final/docs/blueprint/13-roadmap.md#L721) | Localization and fonts | [B29](CATALOGO.md#b29) · [B30](CATALOGO.md#b30) |
| [M6.5](../migration/god3-final/docs/blueprint/13-roadmap.md#L722) | Controls and remapping | [B31](CATALOGO.md#b31) |
| [M6.6](../migration/god3-final/docs/blueprint/13-roadmap.md#L724) | First run and preferences | [B47](CATALOGO.md#b47) |
| [M6.7](../migration/god3-final/docs/blueprint/13-roadmap.md#L726) | Pipeline preparation and cache | [R16](CATALOGO.md#r16) · [R17](CATALOGO.md#r17) |
| [M6.8](../migration/god3-final/docs/blueprint/13-roadmap.md#L723) | Desktop integration | [B32](CATALOGO.md#b32) |
| [M6.9](../migration/god3-final/docs/blueprint/13-roadmap.md#L725) | In-game accessibility | [B47](CATALOGO.md#b47) · [A36](CATALOGO.md#a36) |
| [M6.10](../migration/god3-final/docs/blueprint/13-roadmap.md#L727) | Second external test | [B39](CATALOGO.md#b39) |
| [M6.11](../migration/god3-final/docs/blueprint/13-roadmap.md#L728) | Integrity and reproducibility | [E08](CATALOGO.md#e08) · [E11](CATALOGO.md#e11) |
| [M7.1](../migration/god3-final/docs/blueprint/13-roadmap.md#L822) | Extended trial | [E28](CATALOGO.md#e28) |
| [M7.2](../migration/god3-final/docs/blueprint/13-roadmap.md#L823) | Allocations, pauses and graphics memory | [E29](CATALOGO.md#e29) · [R19](CATALOGO.md#r19) |
| [M7.3](../migration/god3-final/docs/blueprint/13-roadmap.md#L824) | Profile-guided optimization | [E29](CATALOGO.md#e29) |
| [M7.4](../migration/god3-final/docs/blueprint/13-roadmap.md#L825) | Generated inputs and determinism | [E31](CATALOGO.md#e31) · [E14](CATALOGO.md#e14) |
| [M7.5](../migration/god3-final/docs/blueprint/13-roadmap.md#L826) | Browser, audio and persistent data | [E26](CATALOGO.md#e26) |
| [M7.6](../migration/god3-final/docs/blueprint/13-roadmap.md#L827) | Project template | [B48](CATALOGO.md#b48) |
| [M7.7](../migration/god3-final/docs/blueprint/13-roadmap.md#L828) | Budgets and handheld | [B49](CATALOGO.md#b49) · [R02](CATALOGO.md#r02) |
| [M7.8](../migration/god3-final/docs/blueprint/13-roadmap.md#L829) | Compatibility and publishing | [E35](CATALOGO.md#e35) · [E27](CATALOGO.md#e27) |
| [M7.9](../migration/god3-final/docs/blueprint/13-roadmap.md#L830) | Windows and macOS acceptance | [E24](CATALOGO.md#e24) · [E25](CATALOGO.md#e25) · [R08](CATALOGO.md#r08) · [R09](CATALOGO.md#r09) |
| [M7.10](../migration/god3-final/docs/blueprint/13-roadmap.md#L831) | Guides and public compatibility | [B48](CATALOGO.md#b48) · [E05](CATALOGO.md#e05) |
