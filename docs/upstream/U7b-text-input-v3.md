# Wayland text-input-v3 (U7b, local carry)

Status: carried on 2026-12-12 as branch `trogon/ime` (0b65157) of [TrogonEngine/gogpu](https://github.com/TrogonEngine/gogpu/tree/trogon/ime): one commit on `main` 7893937 (v0.56.0 plus 11 commits). `trogon/go.mod` and `waterworks/go.mod` pin it with `replace github.com/gogpu/gogpu v0.56.0 => github.com/trogonengine/gogpu v0.56.1-0.20261212234130-0b6515722c3d`; in the workspace the `./gogpu` clone wins. Nothing is filed upstream. The owner files it after the usual policy and licence check.

## Problem

gogpu's IME contract (gpucontext v0.32.1, ADR-045) has Windows and macOS backends. On Linux, `IMECapabilities` is 0 and no composition events arrive, so a Wayland input method (fcitx5, IBus, KWin's virtual keyboard) can only deliver committed text through key events, with no preedit, cancel or candidate window position.

## Patch

- `internal/platform/wayland/libwayland_text_input.go`: binds `zwp_text_input_manager_v3` and the seat's `zwp_text_input_v3` through libwayland (goffi). It sends enable, disable, set_surrounding_text (up to 4000 bytes, with a pinned buffer), set_text_change_cause, set_content_type, set_cursor_rectangle and commit, and decodes enter, leave, preedit_string, commit_string, delete_surrounding_text and done. `registry.go` names the interface, and `libwayland.go` keeps the objects and destroys them in `Close`.
- `internal/platform/ime_textinput.go`: a platform-independent state machine, `textInputV3`. The `IMEController` calls record the wanted state from any goroutine and wake the event loop. `syncIfDirty` sends only what changed, followed by one commit, on the Wayland thread. It re-enables after every enter, as the protocol requires. Content purpose and hint values are the wire values. The surrounding text is clipped to 4000 bytes around the cursor, on character boundaries. The text-change cause is `input_method` after an IME edit and `other` otherwise. Events are double-buffered until done, then applied in protocol order: a delete ends any composition and emits `OnIMEDeleteSurrounding`; a commit emits start if needed, then `OnIMECompositionEnd`; an empty preedit cancels (`OnIMECanceled`); a new preedit emits start if needed, then a deduplicated `OnIMECompositionUpdate`. A cancel request emits `OnIMECanceled` and disables and re-enables the input. Leave cancels any composition and emits `OnIMEDisabled`.
- `internal/platform/ime_wayland_linux.go`: the Wayland window implements `IMEController` through it. `platform_linux.go` binds it after the seat and syncs it before and after each dispatch. Without the global, every call does nothing and the capabilities are 0.
- Debug logs (`GOGPU_LOG=debug`): enter, leave, sync, done and the cursor rectangle sent.

## Tests

`ime_textinput_test.go` drives the state machine with a fake connection: enabling needs focus and a request; composition with start, update, end and deduplication; cancel and focus loss; delete surrounding; invalid surrounding; preedit cursor mapping (hidden, invalid, selection); clipping; and the content type mappings. `ime_wayland_linux_test.go` checks the window controller with and without text input. `libwayland_text_input_test.go` covers the listener callbacks and bounded C string reads. From unit tests, patch coverage is 365 of 428 statements (85.3%), or 329 of 394 lines (83.5%) counting partly covered lines as misses. By file: the state machine 99.5%, the window 100% and the libwayland binding 79.5%. The rest are binding setup, FFI requests and teardown, which need a live display. Adding a coverage-instrumented `examples/ime-check` run in the nested KWin below (preedit, cancel, delete, commit, then closed by KWin) gives 409 of 428 statements (95.6%) and 373 of 394 lines (94.7%). The full gogpu suite passes under `-race`, including `TestFFIPointersArePinned`. golangci-lint was not run because the installed binary cannot type-check Go 1.27.

## Live check

Under a nested `kwin_wayland --virtual --no-lockscreen` whose input method is `trogon/tools/fakeim` (a scripted `zwp_input_method_v1` client), gogpu's `examples/ime-check` and the Trogon editor composed きゅう and 給水, cancelled, then composed and committed 給水ポンプ. The input method received surrounding text and content type, and its commit_state serials matched. Moving the editor between a scale 1 and a scale 2 output kept the logical cursor rectangle unchanged (x=788, y=440, 2 by 20), with a 2880 by 1800 framebuffer at scale 2. After the second output was disabled, the window returned to scale 1 and composition still committed.

## Engine use

- `core`: `InputCompose` with `ComposeBegin`, `ComposeRune`, `ComposeEnd`, `ComposeCancel` and `ComposeDelete` codes, plus `ComposeEvents` and `Composition`. The composition is recorded and replayed like any other input. The committed text follows as `InputText`.
- `core/contracts/platform.TextInput` is the optional window interface: `SetTextInput`, `SetTextInputArea` (framebuffer pixels), `SetTextInputSurrounding` and `CancelComposition`.
- `render/window` binds the gogpu IME events to core input and implements `TextInput` with the App's `IMEController`.
- `waterworks/cmd/editor` (`ime.go`) composes into inspector fields and the hierarchy filter. The preedit is underlined and the field is unchanged until the commit. A delete followed by a commit is one undo step. The caret area is converted from overlay layer pixels to framebuffer pixels.
- `trogon/plugins/text/shape` falls back to an installed CJK font (fontconfig, or `TROGON_CJK_FONT`) for Han, kana and Hangul. Collections (`.ttc`) are skipped.

## Upstream steps

1. The libwayland binding and window wiring, with the state machine and its tests.
2. Set Linux `DefaultIMECapabilities` once the binding is in.
3. X11 (U7c) waits on the owner's decision.
