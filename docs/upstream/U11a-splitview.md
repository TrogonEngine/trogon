# Split view divider drag (U11a, local carry)

Status: carried on 2026-12-12 in the local clone `~/Documentos/TrogonEngine/ui`, branch `trogon/u11a-splitview-divider` (d5c2ecb), off gogpu/ui 680fdff. The workspace uses it through `go.work` and the branch `trogon/carry`. The single branches are not pushed and nothing is filed; the owner files it. Since 2026-12-12 it is also in [TrogonEngine/ui `trogon/ime`](https://github.com/TrogonEngine/ui/tree/7583fa3af324), the single pushed carry branch (this carry plus the U7a IME commit). trogon and waterworks pin that commit with a version-specific `replace github.com/gogpu/ui v0.1.56-0.20261211114805-680fdff770e7 => github.com/trogonengine/ui v0.0.0-20261212234130-7583fa3af324`, so a `./ui` line in `go.work` still wins. Later carries go on top of `trogon/ime`, and only that replace line is bumped. It fixes the existing issue [ui#275](https://github.com/gogpu/ui/issues/275), filed by another user, so a PR would reference that issue.

## Problem

`splitview.(*Widget).GestureHitTest` returned the divider's drag recognizer for any press inside the widget. A drag that started anywhere in either panel, such as a tree selection, a scrollbar thumb or an edge resize, won the gesture arena and moved the divider.

## Patch

`GestureHitTest` returns the recognizer only when the press is on the divider, widened by 4 px of slop across its thickness. The press handler and the hover cursor use the same target, so what highlights is what drags. Before layout (empty bounds) nothing is offered. The public API is unchanged except the parameter name `pos` in the golden.

## Tests

`core/splitview/hittest_test.go` covers both panels, the divider, the slop on both sides, past the slop, a collapsed first panel, the vertical orientation, empty bounds, and a press in the slop against a press in a panel. The full CGO-free suite passes with `GOWORK=off`. Patch coverage is 19 of 19 statements (`-covermode=atomic -coverpkg=./...`). golangci-lint 2.12.2 could not run, because it was built with Go 1.26 and fails to typecheck the Go 1.27 standard library. `go vet` is clean.

## Editor use

The Trogon editor does not lay out its shell with `splitview` yet. `waterworks/cmd/editor/dock.go` drags its own three dividers, so no workaround depends on this patch. The roadmap's U11a refusal plan (build the shell from `splitview` and `tabview`) needs this fix.
