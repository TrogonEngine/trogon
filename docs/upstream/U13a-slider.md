# Slider release and pointer re-entry

The M4a inspector needs live preview during a drag, followed by a single undoable edit. The Waterworks editor implements this in [number.go](https://github.com/TrogonEngine/waterworks/blob/main/cmd/editor/number.go). This experiment connected a toolkit slider to the same edit command in a temporary test. It did not replace the editor's current controls or change the project's module versions.

## Reproduction on Linux

Use [ui at 680fdff](https://github.com/gogpu/ui/tree/680fdff770e7) with a horizontal slider, bounds 200 × 30, range 0–100, step 10, initial value 0. Record OnChange. Put the pointer at y 15 throughout.

1. Press the left button at x 100.
2. Leave at x 201, re-enter at x 199, then move to x 146 and x 400 with the left button held.
3. Release the left button at x 400.

On the pinned revision only 50 was recorded. MouseEnter had replaced the dragging state with hover. In a control run without leaving and re-entering, OnChange delivered 50, 80 and 100. Releasing the button emitted no further callback to delimit the edit.

## Experiment on 2026-12-12

The owner authorized Go UI improvements. [Draft ui#289](https://github.com/gogpu/ui/pull/289) keeps the dragging state on re-entry. The optional OnCommit reports the final snapped value once after release. A return to the starting value or a disabled slider on release does not commit.

The [upstream regression tests](https://github.com/TrogonEngine/ui/blob/608e6f4006c421d7a78314bd0574ecccb2658471/core/slider/commit_test.go) include keyboard edits and controlled values. A temporary module replacement and Go test overlay in cmd/editor passed the same pointer sequence through the slider. OnChange collected all three previews with revision zero. OnCommit applied a relative X offset of 1 m, advanced the document to revision one and a single Ctrl+Z restored the initial position and clean flag. The integration, TestInspectorDragIsOneStep and TestInspectorMixedValues passed with the race detector.

The Go UI build and tests passed on Linux along with lint, focused slider race tests and API tool tests. The API fixtures gain one exported function per platform. The proposal is awaiting upstream review.

## Text field focus loss

[Draft ui#291](https://github.com/gogpu/ui/pull/291) targets the same upstream revision. The [regression tests](https://github.com/TrogonEngine/ui/blob/1428762594933e0ba0a63a1412bcbd63e30c2f40/core/textfield/commit_test.go) separate live text changes, repeated submissions and the end of a valid edit. The field can report a commit on Enter or keyboard focus loss. The optional focus hook runs after the context lock is released. Tab updates the window context before the callback, so a callback that moves focus again can keep its new target.

In a cmd/editor test overlay, a temporary text field passed the expression `2,5*3` to the inspector's numeric editor. In the original UI, OnSubmit missed transfer to a second field, ReleaseFocus and Tab. Repeated Enter submitted twice. The first attempt to fix Tab also exposed a stale context from inside the callback.

The revised Go UI and a temporary module replacement passed six cases with the race detector on Linux. Five live previews produced one document revision on transfer, release, Tab, Enter or keypad Enter. Position X changed from −1.5 to 7.5. One undo restored the clean document. On Escape the host restored the original value using SetText and created no revision. The test used app.Window with injected input. It did not exercise OS window focus or an IME.

The build, full Go UI tests, focused race tests, lint and API checks passed locally. The second PR adds textfield.OnCommit, widget.FocusLossHandler and the text field's FocusLost method. The three API snapshots were regenerated and checked on Linux with Go 1.27.5. Both proposals are open upstream.

## Local carry

TrogonEngine/ui carries this change (608e6f4 and 1428762). The [SDK module](../../go.mod) replaces `github.com/gogpu/ui`. [Waterworks](https://github.com/TrogonEngine/waterworks/blob/main/go.mod) requires `github.com/trogonengine/ui` directly. Check the [fork paths](../modules.md#fork-dependencies) before adding a local UI checkout to `go.work`. On the pinned base, patch coverage is 22 of 22 statements for the slider and 72 of 74 for the text field (`-covermode=atomic -coverpkg=./...`). The two uncovered statements are defensive returns in `internal/focus/manager.go` and `widget/context.go`. The carry merge conflicted only in the API goldens, which were regenerated. The Trogon editor does not host `slider` or `textfield` yet: its inspector scrubbing and typed fields commit once through its own code (`waterworks/cmd/editor/number.go`, `fields.go`), so no workaround depends on these patches.
