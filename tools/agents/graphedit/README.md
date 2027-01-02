# Procedural graph edit proposals

A graph uses the editor's `.procgraph` field names without subgraphs or units: top-level constants and calls of `scatter`, `thin`, `exclude` and `place:ASSET` from [Trogon Procedural](https://github.com/TrogonEngine/trogon/tree/main/environment/procedural), a cell size and a region.

- `ParseProposal(data, graph)` or `Propose(edit, graph)` checks an edit before anything runs. An edit names the digest of the graph it was made against, its author, new constant values (`set`) and new pin sources (`connect`). Validation rejects stale edits, unknown nodes and pins, parameters outside the bounds the procedural ops enforce (`ParamRange`), and graphs the procedural compiler refuses, such as type mismatches and cycles. Each `Rejection` names the nodes at fault.
- `Bench.Compare(ctx, graph, proposal)` runs both graphs cell by cell on eight fixed seeds. For each seed it reports the changed cells and, for each output, counts, additions, removals and digests. The result does not depend on the worker count. Cancelling returns a cancelled comparison with no rows and leaves the graph, the bench's cached runs and any scene untouched.
- A `Proposal` is inert. `Approve(Approval{Digest}, graph)` returns the edited graph's bytes only for the previewed digest and only while the graph is unchanged. The caller saves or applies them.

Tests replay the edits in `testdata/proposals` against `testdata/grove.json` and compare with the goldens in `testdata/compare`. They clear `PATH` and fail on any HTTP request. Run `go test -run CompareGolden -update ./graphedit` to rewrite the goldens.
