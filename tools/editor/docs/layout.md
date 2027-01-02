# Layouts in 2D and 3D

A layout is one logical interior from [worlds](https://github.com/TrogonEngine/trogon/tree/main/environment/worlds): rooms on a grid, doors, locked doors, keys, a spawn and an objective. The worlds solver proves the objective reachable. Package [layout](../layout) keeps the layout in a scene and projects it twice:

| Projection | Plane | Pieces |
| --- | --- | --- |
| 2D | XY, top-down: a room's X is X, its Z is Y | Walls and gates are `physics.collider` boxes (map2d tiles). Rooms, keys and the objective are box triggers (map2d goals). The player is a 0.6 m square `physics.character` |
| 3D | XZ, Y up | The same walls and gates 2.5 m high, a floor per room, triggers on the floor and a `physics.character` at spawn |

Each room owns its pieces: its own wall on every side, a 2 m doorway where there is a door, and a gate across the doorway where the door is locked. Piece IDs are derived from the host entity, the projection and what the room is. The layout itself is the opaque `worlds.layout` component on a host entity: seed, parameters, doors, keys, spawn, objective and locked rooms.

## In Studio

- Ctrl+R adds a layout to the scene in front, or lays it out again with the next seed the solver accepts (up to 32 tries). Either is one undo step.
- The 3D view shows the 3D projection and V the 2D one. Other entities show in both.
- The layout panel's −/+ buttons change the seed, size, room size, locks and loops, and regenerate. A click on one of these numbers lets you type it. When the solver finds no way, the panel shows its diagnostic and the scene does not change. Ctrl+R then tries the same parameters with the next seeds.
- Ctrl+L locks or unlocks the selected entity's room. Regeneration leaves a locked room's entities exactly as they are, hand edits included. The generator keeps that room's doors, locks, keys, spawn and objective there. Spawn, objective or keys generated into another locked room move to the nearest unlocked room, and rooms that lose their only door this way get a new one. The solver then checks that every room, key and the objective can be reached. A locked room cannot leave the grid or change size.
- F5 plays the route through the projection in front, on a copy of the scene. The route is a script of moves from room centre to room centre along the solver's walk, at 4 m/s and 60 ticks per second. The same script runs in both projections. Each tick it reads the pieces from the copy, sweeps the player's box against walls and closed gates, and records the room it enters, the keys it picks up (each opens its gates) and the objective. The panel shows both projections' last results and whether their checkpoints match.

## Projection selection

Every generated piece carries `map2d.projection`. The `space` flag selects XZ when true and top-down XY when false. Studio and the layout route check this component on the current store, including during Play. Ordinary untagged entities are visible in both views.

`map2d.Read` filters out XZ pieces before choosing the player, building collision masks or validating shapes. The side-view gravity route ignores both generated projections. Use `layout.NewRun` for the top-down route.

## Tests

- `layout/layout_test.go` covers 15 fixed seeds over three sizes. For each view it compares solid IDs and the full route result with a copy containing only that projection. It also compares the full XY map. Both projections record the solver's checkpoints in the same order. Without key 0 both stop at its gate.
- `map2d/projection_test.go` adds an XZ obstacle to a side-view scene, switches it to top-down XY and checks that gravity Play is unchanged.
- The same file moves a key and thickens the walls of a room, then locks it. It regenerates with new seeds and parameters. The room's entities stay byte-identical and everything else is replaced. Both projections still reach the objective. One undo restores the layout before each regeneration. Seeds that the solver rejects return a `worlds.Diagnostic` and leave the scene unchanged. So do too many locks and a grid without the locked room.
- [`studio/layout_test.go`](../studio/layout_test.go) does the same in Studio with keys and panel clicks. It also checks that Play changes neither the scene, its journal nor the session file, that Ctrl commands are refused during Play, and that a saved layout reopens locked in a fresh app.

## Not yet

- Rooms are boxes. They have no worlds module prefabs or meshes.
- Studio's 3D view draws each box to size but does not hide triggers.
