# Undo inside a focused text field (U14b, local carry)

Status: carried on 2026-12-12 in the local clone `~/Documentos/TrogonEngine/ui`, branch `trogon/u14b-textfield-undo` (18c8d5e), off gogpu/ui 680fdff, and merged into `trogon/carry` with the U13a branches. The single branches are not pushed and nothing is filed; the owner files it after the usual policy and licence check. Since 2026-12-12 it is also in [TrogonEngine/ui `trogon/ime`](https://github.com/TrogonEngine/ui/tree/7583fa3af324), the single pushed carry branch (this carry plus the U7a IME commit). trogon and waterworks pin that commit with a version-specific `replace github.com/gogpu/ui v0.1.56-0.20261211114805-680fdff770e7 => github.com/trogonengine/ui v0.0.0-20261212234130-7583fa3af324`, so a `./ui` line in `go.work` still wins. Later carries go on top of `trogon/ime`, and only that replace line is bumped.

## Problem

`textfield` had no undo. Worse, the window's focus manager ran registered shortcuts before the focused widget saw the key, so an application that binds Ctrl+Z to document undo took Ctrl+Z away from a focused field.

## Patch

- `core/textfield/undo.go`: the field keeps its own history of text and selection, up to 100 states. Ctrl+Z undoes, and Ctrl+Y or Ctrl+Shift+Z redo. Undo restores the selection from before the edit, so typing over a selection and undoing brings the selection back. Text set from outside (`SetText` or a bound signal) starts a new history. The undo keys are consumed even when there is nothing to undo. Every edit goes through `notifyChange`, so paste, cut, deletion and future IME commits are recorded without separate hooks. The IME paths are untouched.
- `internal/focus/manager.go`: before matching shortcuts, the manager asks the focused widget's existing `widget.KeyGrabber`, as it already did for Tab. `textfield.Widget.GrabsKey` claims Z and Y. The doc comment on `KeyGrabber` describes the shortcut case. The only new public API is the `GrabsKey` method.

## Tests

`core/textfield/undo_test.go` covers the undo and redo order with cursor positions and OnChange, consumption with no history, an unfocused field, selection restore, discarding the redo branch, restarting after `SetText`, and the bound. `internal/focus/grab_shortcut_test.go` checks that a grabbed key skips shortcuts while other keys and an unfocused manager still reach them. `app/textfield_undo_test.go` drives a window with Ctrl+Z registered as a shortcut: Ctrl+Z in the focused field undoes the typing and never runs the shortcut, and with no field focused the shortcut runs. Patch coverage is 39 of 39 statements. The full suite passes on the branch and on `trogon/carry`. The API goldens gain one line per platform.

## Editor use

`waterworks/cmd/editor` draws its inspector fields itself (`field_edit.go`, `number.go`) and keeps their own undo, so Ctrl+Z in a focused field never reaches document undo today (TestInspectorFieldUndo). It does not host `textfield`, so there is no workaround to remove until the inspector moves to gogpu/ui widgets.
