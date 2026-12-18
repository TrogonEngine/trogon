# Fork review · B33

The dependency and consumer runs here use [the route comparison build](../output/integration/A12/selection.json) from before the RSS monitor. The [SDK calendar](../integrated/trogon/docs/upstream/README.md) describes upstream work. The [audit](../output/integration/B33/accepted-tests/audit.json) records 38 rows, both selected dependency graphs and the names and results of focused Go tests. The [historical comparison](../output/integration/B33/pairs/pairs.json) gives the full parent, implementation and test-source commit IDs, test paths and content hashes. The two experiments answer different questions.

* All 13 carried rows passed the focused tests in both current selections. The same runs covered slider and text commits, the Vulkan heap calculation, Arabic shaping and mixed-direction text.
* Of 19 historical comparisons, five reproduced failing assertions on the parent. The other 14 identified a missing API at compile time. All 19 passed on the change revision. Each comparison used the same test source on both sides. Some parents predate many other local fixes. No comparison here substitutes an upstream release into the current product.
* The [Studio](../output/integration/B33/studio-a12.log) and [Waterworks](../output/integration/B33/waterworks-a12.log) UI tests passed against the current selections. The [platform report](../output/integration/B33/verified/tests.json) covers 399 tests per Linux configuration. [Four macOS and eleven Windows tests](../output/integration/B33/verified/cross.json) were linked for amd64. They still need native execution.

## Conditions for dropping local changes

These are suggested reviewers by subsystem. Individual assignment and approval are open. For each row, test a candidate without the local patch in a disposable copy, record the exact dependency graph and require all named tests in both configurations plus both consumers. Verify any native behavior on the affected platform. A merged issue, an API name or a successful dry run alone does not clear a row. No pins changed.

| Row | Suggested reviewer | Additional behavior to verify on candidate |
| --- | --- | --- |
| U1 | Desktop renderer | Loading a host render target preserves existing pixels |
| U2 | UI events | Handled keys report consumption to the game |
| U3 | UI layout | Nested boundaries preserve screen origin and resize at the correct scale |
| U9 | UI text | Offscreen text fits its measured size |
| U10 | UI fonts | The registered theme family actually paints |
| U12 | UI focus | Directional navigation moves between eligible controls |
| U16 | UI timing | Frames and events use the supplied clock |
| U11a | Studio panels | A press in divider hit slop starts a drag |
| U14b | Text editing | Undo and redo restore text and intercept the right keys |
| U7a | Text editing | Routed IME preedit and commit produce one undoable edit |
| U7b | Wayland | Native focus switches and text-input-v3 delivery work with an IME |
| U5-fix | Canvas text | Empty glyphs remain cached across frames |
| U19 | Platform input | Layout changes update labels on a private X server and the target desktop |
| U13a | Studio controls | Slider drags and field edits commit once per intended boundary |
| U22 | Vulkan | Device-local budget math passes and agrees with a supported device query |
| U8 and caret | Text shaping | Check the filed measurement reproduction, Arabic shaping and mixed-direction visual caret order |
| Metal patch | GPU backend | Run native callback lifetime tests including repeated deletion and address reuse on macOS |

The Arabic shaping test covers only part of U8. The GPU selections differ and both contain the Metal change according to the patch reversal dry run. Native Metal behavior, remaining calendar investigations and removal trials remain open.

## Reproduce offline

Use a populated module cache and the local Git histories. Pick fresh output directories. The platform tests need local sockets and the X11 tests use Xvfb.

```sh
python3 -B plano-trogon/platform_lineage.py /tmp/trogon-platform
python3 -B plano-trogon/forks.py /tmp/trogon-forks --x11
python3 -B plano-trogon/fork_pairs.py /tmp/trogon-pairs --x11
cd integrated
GOWORK="$PWD/go.work" CGO_ENABLED=0 go test -short -count=1 ./editor-src/studio ./editor-src/uiscreen ./editor-src/ui/...
cd consumers/waterworks
GOWORK="$PWD/../go.work" CGO_ENABLED=0 go test -short -count=1 ./cmd/editor ./cmd/game ./game/ui/...
```

The historical runner extracts Git archives into temporary directories. For the unavailable canvas pseudo-version it substitutes the exact archived revision in that temporary module. U19 takes the test from a later revision and runs it on both sides of the implementation.
