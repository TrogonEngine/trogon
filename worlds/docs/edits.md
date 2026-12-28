# Save edits to a generated world

A project keeps its edits alongside the seed and generator settings. Generate the network, identify the source by its permanent name or original scatter site, and save the desired result. The layout can change underneath the edits. Keep the full edit list when saving again, including any records with conflicts.

## Move a destination, remove a tree and plant another

This example uses a default road generator `roads`, seed 42 and a context `ctx`. Heights come from the new ground. Coordinates are absolute integer metres.

~~~go
base, err := roads.Generate(ctx, 42, 1)
if err != nil { return err }
revision := base.Revision()
edits := worlds.Edits{
    {ID: worlds.LandmarkID("landmark/0"), Revision: revision,
        Action: worlds.Move, At: procedural.Cell{X: -30, Z: 17}},
    {ID: base.PropID(0), Revision: revision, Action: worlds.Delete},
    {ID: worlds.ExtraID("grove"), Revision: revision, Action: worlds.Add,
        Asset: "tree", At: procedural.Cell{X: 36, Z: -55}, Yaw: 90},
}
data, err := edits.Encode()
if err != nil { return err }
// Store data in the project or save slot.
~~~

Use `base.PropID(i)` when a player selects a tree in `base.Props`. Save the returned string. A later road change can reorder the array. A prop move uses the same ID and action as a landmark move, and preserves its asset and orientation. One edit per ID is allowed. To move an extra, update its addition. To undo an edit, remove its record and regenerate.

## Reopen the project

~~~go
edits, err := worlds.DecodeEdits(data)
if err != nil { return err }
n, err := roads.GenerateEdited(ctx, seed, workers, edits)
if err != nil { return err }
for _, c := range n.Conflicts() {
    log.Printf("%s from %s on %s: %s", c.Edit.ID,
        c.Edit.Revision, c.CurrentRevision, c.Reason)
}
~~~

The generator fingerprints the original destinations, paths, props, stamps and reserved cells. It rechecks records against the new output on every load. Landmark names survive seed changes. A generated tree belongs to its original seed, asset and metre cell. Added objects use game-assigned names. The ID of a generated placement is separate from the runtime entity ID.

1. The generator makes all landmark moves at once and checks occupancy, dry ground and reachability. It routes and grades the roads again and validates the walk. If the combined routes fail the walk check, it keeps the original network and reports the rejected moves.
2. It scatters trees outside the new road corridors. A changed road can remove a tree that an edit refers to. The conflict includes the original record so restoring the earlier generator or undoing the road move can make the edit valid again.
3. Deletions free cells first. The remaining placements happen at once, so one can go where another leaves, and two can change places. Of two that want the same cell, the first by ID gets it. Water, reserved road corridors, missing sources, occupied targets and cells outside the region produce conflicts. A rejected move leaves the source in place. A malformed layer or duplicate ID returns an error before generation.

## Run it in a game

Set `cfg.Edits = edits` before calling `terrain.NewPlugin(cfg)`. The plugin copies the edits for the lifetime of the app. Register each drawable asset in `cfg.Props`. The plugin logs conflicts. Inspect them via the network returned by `terrain.Map.Network()`. Use that same edited network to bake navigation. Physics and rendering both read the new road stamps.

The default configuration keeps live props across focus changes. For scenery that can be recreated from the layer, set `cfg.StreamProps = true`. Only patches around active terrain foci within PhysicsDistance project props. They unload once every focus is a patch further away than that, so stepping to and fro over a patch border leaves them alone. Camera and mission prefetch never spawn colliders. This mode needs a focus and positive PhysicsDistance. A prop destroyed only in the live store can return when the patch reloads. Save explicit exclusions and store any mutable gameplay state separately.

[The tests](../terrain/edits_test.go) empty the projected region, return, restore a snapshot and start again from the saved layer alone. The [generator tests](../edits_test.go) also exercise a changed generator, conflicting edits, cancellation and different worker counts.

## Landscape layers

Set `terrain.Config.Landscape` to an ordered slice of `worlds.Stroke`. The plugin copies its inputs. Disable, remove or reorder strokes to regenerate the surface without modifying the seed. Use one point for a round brush or several control points for a Catmull-Rom spline. X, Z, spacing and radius use whole metres. Y is in centimetres.

- Sculpt adds a height offset with a softer edge. RoadSpline grades to the control heights and paints the path biome. RiverSpline cuts below the zero-height water surface. Water is drawn wherever the ground lies below that surface, so a deep Sculpt pit fills too. Ground of the path biome stays dry.
- PaintBiome changes the material classification. The texture baker blends adjacent biome colours. Plant paints assets on a regular grid with a positive spacing. An empty asset erases vegetation. Register the named prop in the plugin configuration.
- The layer affects generated samples, collision, drawing and the network of `Map.Network()`: its ground, landmark heights and props. Its roads stay where they were, so close a road that a river cuts. Strokes crossing a covered passage are rejected to preserve clearance. The compile limit is 4,194,304 brush sample visits. These are programmatic brushes.

## Layered ground and tracks

Set `cfg.Ground = terrain.CoastalGround()` before `terrain.NewPlugin(cfg)` to enable eight starting layers. The biome layers are followed by mud, scree and snow. Extra layers use optional slope, altitude and moisture thresholds. The material baker generates albedo, height/roughness and normal maps for each patch. Density can be 4, 8, 16 or 32 texels per metre. Start with 8 and check texture memory before raising it.

Use `Plugin.PaintGround` with `terrain.Paint` records. Each record specifies XZ endpoints, radius in metres, opacity in [0, 1] and a zero-based layer. Equal endpoints create a footprint. The old surface stays visible during regeneration. New tracks wait while ground that is not drawn yet uploads. Save `Plugin.GroundStrokes()` with the scene and restore it as `cfg.Ground.Strokes` to reproduce tracks across sessions. Strokes change appearance only. The game owns persistence and how long to retain a track.

For a prop with a UV/tangent vertex layout, `Map.BlendGround` returns a mesh with the base vertices tinted towards the local biome colour. Pass the world transform and the height of the blend in metres. This uses the base biome and the prop's vertex density. It does not change collision or sample live track colours.
