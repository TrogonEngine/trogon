# Trogon Physics

Simulate rigid bodies and characters, and query collisions in 2D and 3D.

[Go packages](https://trogonengine.github.io/docs/guides/modules/#physics) · [All modules](https://trogonengine.github.io/docs/modules/) · [Changelog](https://trogonengine.github.io/docs/changelogs/physics/)

## Walk up a slope

Run this [example](example_ground_test.go) from the `physics` folder with Go 1.27 or later.

```sh
go test -v -run '^Example_terrain$' .
```

The character crosses two terrain chunks in 180 ticks. A downward ray finds the ground at a height of 1.75 metres on a 14-degree slope.

[Install](GETTING_STARTED.md#install) · [Terrain](GETTING_STARTED.md#terrain) · [Ragdolls](GETTING_STARTED.md#ragdolls)

## Wind, fabric, buoyancy and contact

Run the [dock example](example_dock_test.go) with `go test -v -run '^Example_dock$' .` from this module. A suspended cart breaks a load on impact and the pieces enter the water. The example uses the same world, collision masks, contact events and fixed clock as a game.

- [rigid](rigid/forces.go) reads a root body each tick. Apply wheel forces and pontoon lift before stepping. Use the ground-only ray mask and provide metres, seconds, kilograms and newtons. `Ocean.HeightAt` is a suitable surface callback when the ocean is on the same thread. The wheel contacts can drive visual suspension.
- [BreakBox](rigid/fracture.go) consumes a contact impulse after a tick. Give each fragment an unused ID. It creates physical bodies for a box split along one axis. The game provides the corresponding visible meshes. The original entity is destroyed on success.
- [marine](marine/sail.go) integrates longitudinal thrust and hull drag along a direction supplied by the pilot. Give it wind in world space. It subtracts boat velocity to obtain the apparent wind.
- [cloth](cloth/cloth.go) advances free points and projects constraints. Supply pinned vertices, links, tethers, collision capsules and a separation distance. Large nets use a spatial hash. Use bounded substeps.

These packages give the same bits on every processor, as rollback and replays need. `marine.Catenary`, `rigid.Debris.Append` and `rigid.Fragment.MeshData` are for drawing and do not.

## Advanced interactions

Use a fixed simulation clock. Read each root body after gameplay has updated its transform and before the physics step. A collider's offset moves its centre of mass. `Body.Point` includes the velocity due to rotation about that centre.

### Sails, waves and buoyancy

[The hull example with tests](marine_integration_test.go) drives a boat through a wave patch. The motion comes from pressure on moving triangles, buoyancy, keel drag and a submerged rudder. Steering is in radians. The hull points down local −Z and +Y is up.

1. Keep current and prior world positions of all cloth vertices, including pins. `cloth.Solver.Project` accepts a triangle list for vertex against face contact. Minimum separation should be smaller than the shortest rest edge. The solver reuses scratch memory. Assign one solver per concurrent net. Contact is discrete. A point can cross a face in a large step, and edge crossings are not solved.
2. Call `marine.SailLoad` on the final deformed panels. Pass the duration of one cloth step and the hull's world centre of mass. Combine multiple sails with `Load.Add`. For multiple substeps, average their loads over the physics tick.
3. Pass this load to `marine.Hull.Apply` on the fixed physics tick. Use the water renderer’s height sampler with a nil displacement callback, or supply `grid.HeightAt` and `grid.Displace` from a [RippleGrid](marine/ripple.go). Floating debris can call `Body.Displace` on the same grid.
4. After sampling **all** immersed bodies, advance the grid once with `grid.Step(dt)`. Sample the updated heights for the next tick or use them to displace water vertices. A patch has reflecting edges and solves linear surface waves. Choose a cell area larger than each pontoon's volume divided by its height. Spread large footprints across several samples.

[Runnable examples](marine/example_test.go) demonstrate relative wind and moving displacement.

### Driving

[Vehicle.Step](rigid/vehicle.go) uses the same wheel mounts and layers as Drive. Retain one `WheelState` per wheel across ticks, including spin speed and angle for checkpointing. Positive steering turns left. The wheelbase determines the inner and outer steering angles. Optional anti-roll bars link a pair of wheel indices. Torque and power limits apply per driven wheel, brake torque per wheel. Rays assume stationary ground. The [driving tests](vehicle_integration_test.go) exercise acceleration, braking, steering, grip and parking on a slope.

### Fracture

After a tick, call [rigid.Shatter](rigid/shatter.go) with a contact list, threshold in N·s, unused fragment IDs and an equal number of sites inside the source shape. Give positions relative to the collider centre in its local axes. The first qualifying enter event divides the solid into nearest-site cells. A nil result with no error means the threshold was not met. The function replaces the parent with dynamic bodies, preserving its collision filters and distributing mass by volume. It returns triangles in each fragment's new local frame. Use a separate material for triangles starting at `Fragment.Interior`.

Boxes, spheres and capsules support up to 64 sites. Round surfaces are faceted. Each collision proxy fits inside its shard, so visible edges may overlap after impact. A [rotating body test](shatter_integration_test.go) checks mass, momentum and the new colliders.

### Persistent mesh damage

Call [rigid.ShatterMesh](rigid/damage.go) between ticks. Supply an unscaled root with a solid collider, an outward-wound, closed convex triangle mesh, and 2 to 64 interior seeds in entity-local metres. The hull supports up to 128 distinct planes. Partition concave structures into convex parts before use. Static walls need a total debris mass. Dynamic bodies retain their own mass and motion. Proxies use inscribed boxes or spheres.

```go
damage, err := rigid.ShatterMesh(store, wall, mesh, contacts, 35, 80, ids, seeds, tick)
if err != nil { return err }
if damage != nil {
    // Retain damage with this cell and upload each piece once.
    for _, piece := range damage.Pieces {
        data := piece.MeshData()
        handle, err := renderer.CreateMesh(&data)
        if err != nil { return err }
        handles[piece.ID] = handle
    }
}
```

Each frame, call `piece.Append(packet, store, handles[piece.ID], exterior, cut)` for each piece. This reads the current physics transform, assigns motion IDs and selects the two materials. The generated mesh uses flat normals and planar UVs. Call `damage.AppendDust(packet, seed)` on fresh packets during the burst on a GPU emitter backend. Use a stable seed.

Before saving or unloading, call `damage.Capture(store)`. Serialize the record with the cell, for example with Go's JSON encoder. Keep the record after all debris is collected to retain the destroyed source ID. Release mesh handles on cleanup. When loading the intact scene, call `damage.Restore(store)` once and upload the saved fragment meshes again. A restore conflict leaves the intact source in place. The [save and reload test](damage_integration_test.go) exercises this sequence.

Run these checks from the physics module.

```sh
go test ./... -run 'Vehicle|RigidHull|Shatter|MeshDamage|Panel|Wave|SpatialContacts|Example'
go test ./cloth -bench Contacts10K -benchmem
```
