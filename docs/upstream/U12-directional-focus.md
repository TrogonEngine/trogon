# Directional focus and focus scopes (U12, local carry)

TrogonEngine/ui branch `feat/u12-directional-focus` carries two commits on 588d65e. Neither feature exists in gogpu/ui `main`.

## Directional focus (f825ace)

`(*focus.Manager).Move(dir)` focuses the nearest widget up, down, left or right. Widgets in the same row or column win; otherwise the lowest `13*gap² + offset²` does, and ties follow tab order. `SetDirectionalNavigation(true)` maps the arrow keys to `Move`, but only those no widget consumed. It is off by default. `Window.FocusManager()` returns the manager.

## Scopes (60039ff)

`SetScope(w, Scope{Trap, Wrap})` groups a subtree. `Trap` keeps Tab and directional moves inside while focus is there, and `Wrap` continues from the far end of a row or column. Scopes nest, and `EnterScope` returns to the last focused widget. Tab now starts from the context's real focus, such as after a click.

## Limits

A trap applies once focus is inside it, and a click can leave it. Dialogs, menus and other overlays are not wired to scopes. Focusing a widget that is scrolled out of view does not scroll to it. The host maps gamepad input to `Move`.

## Tests

Patch coverage is 277 of 278 lines, with tie-breaks, trapping, nesting, wrapping and restore on re-entry. The integration branch also checks that an arrow key that moved focus is reported as consumed (U2).
