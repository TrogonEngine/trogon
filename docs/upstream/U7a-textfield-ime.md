# IME composition in textfield (U7a, local carry)

TrogonEngine/ui carries this change (7583fa3). The [SDK module](../../go.mod) and Waterworks pin the combined fork revision. A local `./presentation/ui` checkout in `go.work` takes precedence. See [fork dependencies](../guides/modules.md#fork-dependencies).

## Problem

gogpu/ui ignored the IME contract: `app/event_bridge.go` wired only key presses, releases and committed text. `textfield` had no preedit, the platform never learned where the caret was, and nothing cancelled a composition when focus moved.

## Patch

- `event/ime.go`: `IMEEvent`, carried on the existing `TypeText`, for composition start, update (text, cursor and selection as UTF-8 byte ranges), end (committed text), canceled, disabled and delete-surrounding.
- `widget/ime.go`: the `IMEClient` interface (`IMEInput`, `TakeIMECancel`) and `IMEInput` (purpose, hints, surrounding text and caret area) that a focused widget reports.
- `core/textfield/ime.go`: the preedit is shown at the caret in place of any selection, with a 1 px underline and a 2 px underline under the converted clause. The value is unchanged and no callbacks fire while composing. A hidden IME cursor draws no caret. A commit replaces the selection as one undo step and one change notification. Cancel and disabled drop the preedit. Delete-surrounding removes whole characters only. Escape, blur and `CancelComposition` request a platform cancel. Password fields use the Password purpose with hidden and sensitive hints and never send surrounding text. Email and number fields use their own purposes.
- Small hooks: `core/textfield/widget.go` (composed display, caret, scrolling to the preedit caret, `paintIME`), `core/textfield/event.go` (Escape during composition, the `IMEEvent` case), `app/window.go` (routing to the focused widget, `syncIME` after events, frames and draws) and `app/app.go` (`attachIMEBridge` and `findIMEController`).
- `app/ime_bridge.go`: maps the platform callbacks to `IMEEvent`, and enables, disables, places and cancels through the platform's `IMEController`, sending only changes. Without a controller nothing is called.

## Tests

`event/ime_test.go`, `core/textfield/ime_test.go` and `app/ime_bridge_test.go`. They cover 「きゅうすい」 then 「給水ポンプ」 as one edit, a cursor in the middle, a hidden cursor, cancel, disabled, delete-surrounding, a replaced selection, focus loss, controller calls on focus, blur and caret moves, and routing from a fake event source. Patch coverage is 351 of 351 statements. `go test -race` passes for `app`, `core/textfield`, `event` and `widget`, and the full module suite passes.

## Notes

- The Trogon editor and game do not host `presentation/ui/app` or `textfield`. The editor composes through `core.InputCompose` (see [U7b](U7b-text-input-v3.md)).
- Once a text field has been focused, IME is disabled while a widget that does not implement `IMEClient` has focus. Inside ui only `textfield` takes text.
- Clicking inside the field during a composition moves the preedit with the caret instead of committing it. `Window.Close` does not disable IME. Theme painters draw a neutral grey underline until they implement `PaintComposition`.
- The add-block session's undo and commit code in `textfield` is used unchanged. Commits go through `notifyChange`, which records one undo step.
