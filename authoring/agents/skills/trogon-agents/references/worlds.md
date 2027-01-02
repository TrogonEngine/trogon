# Scoped engine sessions

For a host configured by the project, use its socket, agent ID and token **path** with `mcp-bridge -socket SOCKET -agent ID -token-file FILE`. Keep token contents out of commands and reports. For a disposable empty simulation, use `bash tools/agent-lite.sh 0` from the SDK as the stdio server with the intended Go wrapper directory first on PATH. Choose 1–5 for limited software captures. This launcher grants simulation and read access plus optional capture. It cannot edit project documents.

## Inspect and simulate

- Start with `help` and `{"op":"guide"}`. Check actual scopes, supported operations and limits. A provisional list requires reconnection and fresh discovery. Query `help` with `{"op":"features","kind":"component","query":"light"}`. Inspect `schema.components` and `schema.commands` as data. MCP uses a group name and `op`, e.g. `{"name":"world","arguments":{"op":"list"}}` for `world.list`.
- Choose a returned world. Read `world.tree`, `entity.find`, `entity.get` and `selection.get` as needed. Distinguish the human's selection from the agent's own. Use `world.navigation` for reachability or `viewport.describe` for geometry before capturing pixels.
- For an empty lite host, create an owned `ws:` world with `world.create`. To test an edit scene separately, use `workspace.fork` if granted. Compare `sim.state_hash` around exact `sim.step` calls and `sim.snapshot`/`sim.restore`. Inspect `workspace.diff`. Discard disposable workspaces when finished. Merging back changes the authored document.

## Review a modification

1. Read the current document and entity revisions. For an advertised recipe such as `warm-lamp`, call `cmd` with `{"op":"preview","world":"edit:room","recipe":"warm-lamp","position":[3,2.8,-1]}` using the actual world. Examine `preview.diff`. On `unchanged` stop. For an authorized edit send the returned `apply` object unchanged. Re-preview after a revision change.
2. For custom edits use `cmd.batch` with `dry_run:true`, a fresh UUID per new entity and the supported preconditions. Verify touched fields, units and identities before applying the matching atomic batch. Give each actual write a unique idempotency key and keep the same key for an identical retry. If the outcome is unknown, read state before deciding whether to retry.
3. Inspect `world.diff` and `world.diagnostics`, then capture or test the result. Saving an edit document is separate. `doc.save` requires file and edit access, a matching content hash and no outstanding human edits. Preserve any conflicting local changes.
4. For a review workflow use `authoring/agents/review`. Recompare stale proposals against current state, resolve field conflicts and obtain approval on the new digest. The desk holds the result in memory. See `authoring/agents/review/README.md` for saving and per-author undo.

Use the method table in `authoring/agents/docs/agent-api.md` for argument shapes. The live guide determines what this session can do.
