# Split view divider drag (U11a, local carry)

TrogonEngine/ui carries this change (d5c2ecb). The [SDK module](../../go.mod) and Waterworks pin the combined fork revision. A local `./presentation/ui` checkout in `go.work` takes precedence. See [fork dependencies](../guides/modules.md#fork-dependencies). It addresses [ui#275](https://github.com/gogpu/ui/issues/275).

## Problem

`splitview.(*Widget).GestureHitTest` returned the divider's drag recognizer for any press inside the widget. A drag that started anywhere in either panel, such as a tree selection, a scrollbar thumb or an edge resize, won the gesture arena and moved the divider.

## Patch

`GestureHitTest` returns the recognizer only when the press is on the divider, widened by 4 px of slop across its thickness. The press handler and the hover cursor use the same target, so what highlights is what drags. Before layout (empty bounds) nothing is offered. The public API is unchanged except the parameter name `pos` in the golden.

## Tests

`core/splitview/hittest_test.go` covers both panels, the divider, the slop on both sides, past the slop, a collapsed first panel, the vertical orientation, empty bounds, and a press in the slop against a press in a panel. The full CGO-free suite passes with `GOWORK=off`. Patch coverage is 19 of 19 statements (`-covermode=atomic -coverpkg=./...`). golangci-lint 2.12.2 could not run, because it was built with Go 1.26 and fails to typecheck the Go 1.27 standard library. `go vet` is clean.

## Editor use

The Trogon editor does not lay out its shell with `splitview` yet. `waterworks/cmd/editor/dock.go` drags its own three dividers, so no workaround depends on this patch. The roadmap's U11a refusal plan (build the shell from `splitview` and `tabview`) needs this fix.
