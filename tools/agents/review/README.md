# Concurrent scene proposals

A `Desk` holds one scene and the proposals against it. Authors, whether agents or people, propose an edited scene together with the digest of the scene they read. The desk writes no files. Save `Scene()` yourself.

- `Propose(author, title, base, edited)` lists field-level changes. If the scene has already moved past `base`, the proposal is stale from the start.
- `Approve(actor, id, proposal.Approval{Digest})` accepts the comparison the reviewer saw. `Apply` changes the scene only when it still has the proposal's base digest. Otherwise it returns `ErrStale`. Applying one proposal makes every other proposal on that digest stale and voids its approval.
- `Compare(actor, id, choices)` merges the author's edit into the current scene using the editor's structural merge and gives the proposal a new digest. A conflict lists the base value, the current value and the proposed value. Pick `merge.Ours` or `merge.Theirs` per path. A proposal with conflicts left, or with no changes left, cannot be approved.
- `Cancel` withdraws an open or approved proposal and leaves the scene byte for byte unchanged.
- `Undo(actor, author)` reverts that author's latest applied proposal and nothing else. If a later change touched the same field, it returns `ErrOverlap` with the paths and the later proposals.
- `Audit()` returns the append-only trail. Each event has the step, author, actor, base, result and scene digests, and a time from the clock passed to `New`.

Run `CGO_ENABLED=0 go test ./review` from the agents root. Tests use the scenes in `testdata`. They clear `PATH` and fail on any HTTP request.
