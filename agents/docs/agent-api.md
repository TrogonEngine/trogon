# Agent API reference

Generated from `contracts/agent` and `agentapi/testdata/api-blueprint.json` (a copy of the blueprint's §10 method table) by

```sh
go test -tags agentapi ./agentapi -run TestAPIReferenceCurrent -update-reference
```

Do not edit it by hand: `TestAPIReferenceCurrent` fails when it differs from what the code generates.

API version 0.1.0. Every call is one JSON-RPC 2.0 request line; open a session first with `session.open`.

## Introspection (M2)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `schema.components` | read |  | JSON Schema of every component: fields, kinds, ranges, units, persistence classes.<br>`{}` |
| `schema.commands` | read |  | JSON Schema of cmd.batch commands.<br>`{}` |

## Query (M2)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `world.tree` | read |  | Entities in UUID order, paginated, with a component mask and a byte cap.<br>`{"world":"edit:room1","limit":10}` |
| `world.list` | read |  | Live worlds with their mode and revision.<br>`{}` |
| `world.diagnostics` | read |  | What the world kept or repaired instead of failing: orphaned prefab overrides, re-homed children, keep_world shear.<br>`{"world":"edit:room1"}` |
| `logs.tail` | read |  | Recent engine log records, oldest first, secrets masked; poll on with next_cursor.<br>`{"level":"warn"}` |

## Query (M5.1)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `entity.get` | read |  | One entity's fields, by UUID: every component's, or those of a component mask.<br>`{"world":"edit:room1","entity":"00000000-0000-7000-8000-0000000000a1","components":["world.transform"]}` |
| `entity.find` | read |  | Find entities by name (part of it, any case), components (with) and world-space bounds, combined; UUID order, paginated.<br>`{"world":"edit:room1","name":"lamp","with":["gfx.light"],"bounds":{"min":[-4,0,-3],"max":[4,3,3]},"components":["world.transform"],"limit":20}` |
| `perf.stats` | read |  | Frame times, ticks, allocations, GC, draw and memory counters of the running engine; frames: n adds the newest n frames.<br>`{"frames":60}` |

## Change tracking (M2)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `world.revision` | read |  | The world's revision: the number of batches applied.<br>`{"world":"edit:room1"}` |
| `world.diff` | read |  | What changed since a revision, with the author of each change.<br>`{"world":"edit:room1","since":0}` |

## Transactions (M2)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `cmd.batch` | edit:<doc> or sim | yes | Apply commands atomically: all or nothing, one attributed step; preconditions, dry_run, idempotency_key.<br>`{"world":"edit:room1","label":"lamp","dry_run":true,"commands":[{"op":"spawn","entity":"00000000-0000-7000-8000-000000000001","name":"lamp"}]}` |

## Documents (M5.1)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `doc.save` | edit:<doc> or sim | yes | Save an open edit document to its file (needs edit:<doc> and files), if its content hash still matches and the human has no unsaved edits.<br>`{"world":"edit:room1","hash":"0000000000000000000000000000000000000000000000000000000000000000"}` |
| `scene.reload` | edit:<doc> or sim | yes | Read an open edit document's file again after it changed on disk (needs edit:<doc> and files); conflict if it has unsaved changes.<br>`{"world":"edit:room1","hash":"0000000000000000000000000000000000000000000000000000000000000000"}` |
| `assets.reload` | files | yes | Import changed asset sources again and swap them into the running engine: the named ones, or all.<br>`{"assets":["00000000-0000-7000-8000-0000000000a1"]}` |

## Assets (M4b.10)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `assets.list` | files |  | List indexed sources in path order, filtered by GUID, path prefix or importer.<br>`{"prefix":"meshes/","limit":20}` |
| `assets.move` | files | yes | Move an asset and its sidecar within the source root, preserving its GUID.<br>`{"asset":"00000000-0000-7000-8000-0000000000a1","to":"meshes/b.glb"}` |
| `assets.delete` | files | yes | Archive an unreferenced source and its sidecar under the asset root.<br>`{"asset":"00000000-0000-7000-8000-0000000000a1"}` |
| `assets.duplicate` | files | yes | Copy a source asset to a new path with a new GUID; a scene or prefab copy gets new entity IDs.<br>`{"asset":"00000000-0000-7000-8000-0000000000a1","to":"meshes/copy.glb"}` |

## Grounded vision (M2)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `viewport.capture` | capture |  | PNG of the world from the session's camera; low resolution by default, crop supported; screen draws a .screen file of the project over it.<br>`{"world":"edit:room1","width":32,"height":18,"with_ids":true}` |
| `viewport.describe` | read |  | Visible entities with screen boxes, depth and occlusion, as JSON. Prefer it to a capture.<br>`{"world":"edit:room1"}` |

## Simulation (M2)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `sim.reset` | sim | yes | Return a workspace to where its simulation started: the state before its first tick.<br>`{"world":"ws:play"}` |
| `sim.step` | sim | yes | Run exact ticks in a workspace and return the tick and state hash.<br>`{"world":"ws:play","ticks":2}` |
| `sim.run_until` | sim | yes | Run ticks until a predicate over entity fields holds, at most max_ticks.<br>`{"world":"ws:play","max_ticks":2}` |
| `sim.inject_input` | sim | yes | Queue input events for the next tick, tagged as agent input.<br>`{"world":"ws:play","events":[{"kind":"press","code":4}]}` |
| `sim.query` | sim |  | Read entities' fields in a workspace at the current tick, and test a predicate.<br>`{"world":"ws:play"}` |
| `sim.snapshot` | sim |  | Keep a checkpoint of the workspace (entities and tick) on the server; returns its ID.<br>`{"world":"ws:play"}` |
| `sim.restore` | sim | yes | Return the workspace to a checkpoint: the same inputs then give the same state hashes.<br>`{"world":"ws:play","snapshot":"none"}` |
| `sim.state_hash` | sim |  | The workspace's state hash now.<br>`{"world":"ws:play"}` |

## Scenarios (M5.4)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `test.save` | files | yes | Save a scenario to the corpus after it passes and fails under its own mutation; replace overwrites.<br>`{"name":"refgame.r7.walk120","scenario":{}}` |
| `test.run` | read |  | Run saved scenarios by name, or one inline scenario, as the Go runner does; check_fault also runs each mutation.<br>`{"names":["refgame.r7.walk120"]}` |

## Workspaces (M2)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `world.create` | edit:<doc> or sim | yes | Create a named world: edit:<doc>, ws:<id> (your workspace) or pie.<br>`{"world":"ws:play","seed":3}` |
| `world.destroy` | edit:<doc> or sim | yes | Destroy a world you created.<br>`{"world":"ws:none"}` |

## Workspaces (M5.2)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `workspace.fork` | edit:<doc> or sim | yes | Copy an edit world into a new workspace ws:<id> you own; the edit world is not touched.<br>`{"world":"edit:room1","workspace":"ws:fork"}` |
| `workspace.merge` | edit:<doc> or sim | yes | Land a forked workspace's authored changes in its edit world as one attributed undo step, or get the conflict list.<br>`{"world":"ws:fork","idempotency_key":"m1"}` |
| `workspace.diff` | read |  | The authored and editor fields a forked workspace changed since its fork.<br>`{"world":"ws:fork"}` |
| `workspace.discard` | edit:<doc> or sim | yes | Destroy a workspace you own.<br>`{"world":"ws:fork"}` |

## Jobs (M5.1)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `job.status` | read |  | Poll a job of your session by its ID; its result, or its error, is there for 10 minutes after it ends.<br>`{"job":"job-1"}` |
| `job.cancel` | read |  | Stop a job of your session and its workers; a job that has ended is left as it is.<br>`{"job":"job-1"}` |

## Sessions (M2)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `session.open` | open |  | Open a session: agent_id and token. Returns scopes, limits and the API version.<br>`{"agent_id":"a","token":"<token>","api_version":"<version>"}` |
| `session.close` | session |  | Close the session; its leases and workspaces are released.<br>`{}` |
| `session.list` | read |  | Sessions connected now (presence).<br>`{}` |

## Sessions (M5.8)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `session.resume` | open |  | Reattach a session after a lost connection, within 60 s, with the resume token session.open returned; each token resumes once.<br>`{"agent_id":"a","token":"<token>","resume":"none"}` |

## History (M5.3)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `history.undo` | edit:<doc> or sim | yes | Take back one agent batch of an edit world, if every field it wrote still holds what it left.<br>`{"world":"edit:room1","revision":1}` |
| `history.revert_session` | edit:<doc> or sim | yes | Take back, as one step, an agent session's batches still in effect; others' work stays.<br>`{"world":"edit:room1","session":1}` |

## Farm and diagnostics (M5.5)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `sim.farm` | read |  | Run one scenario (saved name or inline) over many seeds in parallel worker processes; per-seed cases in seed order. At most max_farm_seeds; each seed is charged its ticks. With job: true it answers at once with a job to poll (job.status).<br>`{"name":"slice","seeds":[1,2,3,4],"workers":2}` |

## Farm and diagnostics (M5.1)

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `perf.hitch` | read |  | The report saved around the last frame hitch; with trace: true its execution trace (go tool trace), in chunks.<br>`{"trace":true,"offset":0}` |

## Outside the table

| Method | Scope | Mutates | Description and example |
|---|---|---|---|
| `help.guide` | open |  | Concise, versioned guide: units, axes, naming, error codes, how to test. Read it first.<br>`{}` |
| `selection.get` | read |  | Your selection in a world, the human's (what "this" means to them) and other agents', with names and world bounds.<br>`{"world":"edit:room1"}` |
| `selection.set` | read |  | Select entities by UUID, by a pixel (at) or by a rectangle (rect) of your viewport; the editor shows the human a halo around them. Changes no world.<br>`{"world":"edit:room1","at":[160,90],"width":320,"height":180}` |
| `selection.transform` | edit:<doc> or sim | yes | Move, rotate and scale your selection (or the entities named) in world space as one undo step; send an idempotency_key, since a retry would move it twice.<br>`{"world":"edit:room1","translate":[0,1,0],"scale":[2,2,2],"idempotency_key":"k1"}` |
| `audio.listen` | read |  | Run one scenario (saved name or inline) with its sound rendered offline, and report by tick: which game events made a sound, how late and whether it was heard, masked, too quiet or missing; every voice; and the level, onsets and spectrum of the mix. from, to, rows and buckets narrow it.<br>`{"name":"slice","from":1,"to":600}` |
| `audio.clip` | files |  | Measure a WAV or Ogg Vorbis file of the asset root: length, loudness, silence, clipping, onsets, spectrum, and tempo when it is regular. It measures sound and does not recognise it.<br>`{"path":"sounds/door.ogg"}` |
| `files.changes` | files |  | Files of the asset root added, edited or deleted since a cursor (without one, since the engine started), one row per file; poll on with next_cursor, or let wait_ms wait for the next change.<br>`{"under":"scenes","wait_ms":10000}` |
| `files.history` | files |  | Every recorded change to the asset root's files with its time, newest first, for all files or those under a path. Each row has the version that files.read and files.restore take.<br>`{"under":"scenes/room1.scene","limit":20}` |
| `files.read` | files |  | Read a text file as it was at a version, or just before it (before). Needs a host that keeps file contents (-agent-file-history).<br>`{"path":"scenes/room1.scene","version":"k3v9x2m4q7ab.12","before":true}` |
| `files.restore` | files | yes | Roll the files under a path, or all, back to a version, or to just before it (before): write older contents back, bring back deleted files, delete files added since. Try dry_run first. The restore is recorded too, so it can be undone.<br>`{"under":"scenes/room1.scene","version":"k3v9x2m4q7ab.12","before":true,"dry_run":true}` |
| `play.look` | read |  | The running game as its player sees it: what it is about, its actions, its state now and what happened since your last call. picture adds a PNG (needs capture).<br>`{}` |
| `play.do` | sim | yes | Play: each step holds or taps actions by name for exact ticks, or until the state meets a test. It can also move sticks and the mouse, and type. Stops at the first event named in stop. film: n adds one PNG with a picture every n ticks. The game waits between your calls.<br>`{"steps":[{"hold":["right"],"ticks":120,"until":{"at":"/player/x","op":"ge","value":3}},{"tap":["use"]}],"stop":["hit"]}` |
| `play.mark` | sim |  | Keep the state of the game, to try something and come back; the oldest of too many is dropped.<br>`{}` |
| `play.back` | sim | yes | Return the game to a mark, let go of everything and play one tick.<br>`{"mark":"m1"}` |
| `play.try` | sim | yes | Play each of several plans from here and tell how each ended. The game is then back where it was, one tick with nothing held later; play the plan you like with play.do.<br>`{"plans":[{"steps":[{"hold":["left"],"ticks":60}]},{"steps":[{"hold":["right"],"ticks":60}],"stop":["hit"]}],"see":["/player/hp"]}` |
| `play.save` | sim | yes | Save what you played since the game started as a test in the project, without what play.back undid. expect says what must be true at the end, and is true now.<br>`{"name":"win","expect":[{"at":"/won","op":"eq","value":true}]}` |
| `play.release` | sim | yes | Stop playing: the game runs on and takes the person's keys again. Closing the session does this too.<br>`{}` |
