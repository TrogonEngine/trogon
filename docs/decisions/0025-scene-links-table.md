# 0025. Scene-qualified entity references as a links table

- **Status:** Decided
- **Date:** 2026-12-12
- **Decide by:** M4a.13 (schema kinds and component ID ownership)
- **Blueprint currently assumes:** references are `EntityRef{scene, uuid}` (blueprint §7 typed references, §9 moving an entity to another sub-scene, §15 deleting a referenced entity)

The full blueprint and records 0001–0024 are in the god3 repository's `docs/`. This record continues that numbering.

## Context

A field with `Reference: "entity"` stores one UUID, or an array of UUIDs. The blueprint says a reference names the scene too, so that a reference into another room still resolves, and a move to another room can be found and rewritten. Before this change, scene files had no way to say which scene a UUID lives in. The reference index found the owner by searching every indexed scene. That fails for a scene that is not indexed, and for a UUID held in two scenes.

## Options

### A. Bare UUIDs in fields, plus a per-file links table

- Field values do not change. Commands, the binary codec, arrays, merge and the state hash stay as they are.
- A scene or prefab gains a top-level `"links": {entity: scene GUID}` object. It lists only entities outside that file. A link to the file's own entity or instance is an error.
- Nothing is released, so the table goes straight into the current format: `schema_version` stays 1, with no migration and no compatibility path (pre-1.0 formats change in place).

### B. Store `{scene, uuid}` in every entity field

- Changes the JSON form, binary form and command values of every entity field and array element.
- Every reader and writer of entity fields, every merge rule and the state hash change too.

## Decision

A. The table gives each reference a scene without changing the field kinds the editor, commands and replay already check. One rewrite of a file's `links` covers every field and array element that names the entity.

## Evidence

- **What would settle it:** a move between rooms that keeps every reference resolvable, through undo, journal replay, save and merge.
- **Collected (2026-12-12, uncommitted in this tree):**
  - `contracts/world` `TestSceneLinks` and `TestRefIndexLinks`: canonical round trip, invalid links, bare references, resolving through a link, stale-link detection and `RelinkScene`.
  - `authoring/editor/workspace/document` `TestMoveLinks`: a move qualifies the moved entity's outside targets, links the room it left to its new room, and drops a link that became local. The rooms return to their original bytes on undo and come back on redo, journal replay, save and reopen.
  - `authoring/editor/workspace/merge` `TestLinksMerge`: links merge per entity, a concurrent change is a conflict, and a link that became local is dropped.
  - `cmd/scenefmt` `TestLinks`: `-check` fails a link to a scene among the files that does not hold the entity.
  - The waterworks scenarios, re-recorded, keep their ticks and state hashes. Recordings made before the game components were registered are refused for their old schema hash and are not converted.

## Consequences

- `world.SceneVersion` stays 1. Existing scene and prefab files are unchanged: a file without cross-scene references has no `links`.
- `Scene.Links`, `Document.Links`, `EntityTargets`, `QualifyLinks`, `RelinkScene`, `RefIndex.Resolve`, `RefIndex.Links` and `RefIndex.StaleLinks` are in `contracts/world`. `Expand` and remint keep links.
- `authoring/editor/workspace/document` writes links on snapshot from the room's links and from the hints carried by paste, move and merge records. `MoveTo` sets links on both rooms.
- Other scenes that refer to a moved entity keep their old link until the host relinks them: `RelinkScene` for a closed file (`RefIndex.StaleLinks` lists them), and `Document.Relink(index)` for an open one, which marks it dirty without an undo step (`TestRelinkOpenReferrer`). The waterworks editor relinks closed scenes on Save All.
- `scenefmt -check` verifies links across the files it is given.

## Links

- god3 `docs/blueprint/07-world-scenes-serialization.md`, `09-editor.md` and `15-edge-cases.md`
- god3 `docs/checklists/stage-a-milestones.md`, M4a.13
