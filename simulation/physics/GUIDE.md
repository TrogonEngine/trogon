# Colliders, bodies and joints

Collision queries, characters and rigid bodies in 3D, plus a separate 2D library. Other modules use it through the [physics contract](https://github.com/TrogonEngine/trogon/tree/main/foundation/core/contracts/physics) in Core.

## Install

```sh
go get github.com/trogonengine/trogon@latest
```

Needs Go 1.27 or later.

## 3D

Add `physics.NewPlugin()` to a Core app. An entity with a `physics.collider` (box, sphere, capsule, or a mesh's `hull` or `compound` of hulls) and a `physics.body` is dynamic: it falls, slides, bounces, stacks and sleeps. Static, kinematic and mesh colliders and characters block it. A world's `physics.Space` has its gravity, impulses, contact events and `Refused`, the bodies it could not simulate and why. Nothing resists rolling, so raise `angular_damping` on balls that should come to rest and sleep soon.

### Convex hulls and compounds

Use [NewConvexHull](convex.go) for a solid collision proxy with 4 to 64
distinct local points spanning three dimensions. Build it once and share
it across placements. The constructor handles unordered vertices,
duplicates and interior points. A flat or non-finite input returns an error.

Group hulls in a [Compound](convex_query.go) to preserve gaps. Each
`ConvexPart` has its own rotation about its local origin and a position
in the compound. Pass the compound's world position and rotation to
`Overlap` along with the space returned by `physics.SpaceOf(w)`, a
`physics.Filter` and a result slice. The [sled example](example_convex_test.go)
checks two runners against terrain.

Queries append unique entity IDs in stable order. The same entity may
touch several parts or mesh triangles. Touching without penetration
doesn't count. Reuse the result buffer with `hits[:0]` between calls.
`ConvexPart.Penetration` also compares two hulls directly, returning
the direction and depth needed to separate the first from the second.
Use the same coordinate frame for both parts.

#### Rigid-body contacts

Register the compound on a solid box collider by stable entity ID before
the next physics step. Use unit scale and place the parts in metres
relative to the collider centre. The plugin copies the placements.

```go
half, err := physicsplugin.SetCompound(space, entityID, parts)
if err != nil {
    return err
}
collider.HalfExtents = half
```

The [ramp example](example_convex_test.go) shows a sliding crate.
A dynamic box or compound meets each part of another registered box,
whether static, kinematic or dynamic. The solver uses the contact
points and normals for separation, linear and angular response, friction,
bounce, sleeping and contact events. Ray casts, overlap queries and
trigger tests against registered targets also use the parts.

The enclosing box supplies broad-phase bounds. The solver distributes the
body's mass among the parts by volume. It rotates about their common centre
of mass and uses the full inertia tensor, including products of inertia for
tilted or off-axis parts. Overlapping regions count once per part. Prefer
non-overlapping pieces when matching the mass of a solid object.

Use `props, err := parts.MassProperties(mass)` to inspect the volume, local
centre and inertia. For attachments, add `props.Center` to the local
`body.Center` returned by `rigid.Read` before computing point velocities.

Capsules, sphere and box casts, characters, terrain and meshes meet the
individual solids. CCD advances each candidate pair using its separating
plane and a bound on rotational speed. It uses the solver's contact skin,
the shortest interpolated rotation between tick poses and up to 64 steps
per pair. Keep hulls simple. A box too small to contain the parts falls
back to ordinary box contacts and queries.

To save geometry in scenes and binary world files, attach the authored
component to the collider entity. It stores each hull's input points,
position and rotation. The next physics step rebuilds the registration
on load or when the component changes.

```go
shape, half, err := parts.Authored()
if err != nil {
    return err
}
value, err := store.Add(entity, physicsplugin.CompoundShapeComponentID)
if err != nil {
    return err
}
*value.(*physicsplugin.CompoundShape) = shape
collider.HalfExtents = half
```

Changing a registration wakes bodies and rebuilds contacts on the next
step. [RemoveCompound](compound.go) restores ordinary box contacts.
The next step drops registrations for missing entities, missing colliders,
triggers and non-box shapes. Remove a registration explicitly before
reusing the same ID within a tick. Runtime registrations participate in
checkpoints and state hashes. Only the authored component goes into
world files. Remove that component to clear an authored registration.

### Terrain

Terrain is a set of grounds: grids of heights that gameplay adds and removes around the players, apart from the entities. Grounds that share their edge samples have no seam.

```go
err := space.SetGround(chunk, physics.Ground{ // also replaces it; RemoveGround takes it away
	Origin: mgl32.Vec3{64, 0, 0}, Spacing: 1, Width: 33, Depth: 33,
	Heights: heights, // row by row along X, kept: do not change them afterwards
	Layer:   1,
})
```

Characters, bodies and every query see a change at once, and bodies over it wake. A ground is solid from its surface down without end, so whatever gets below comes up again, and a cave needs a place with no ground over it. Where no other ground joins on, its sides are walls. What a query costs depends on the cells near it, not on the size of the ground. Grounds are in checkpoints and in the state hash, not in world files. See the [example](example_ground_test.go).

See the [ground implementation](ground.go) for collider lifetime and replacement rules.

## Joints

A `physics.joint` connects its entity to another one, or to the world when `other` is zero. One of the two is a rigid body; the rest, static, kinematic, a character or an empty entity, holds it and may carry it along. An entity has one joint, so a body that needs more has them on the entities at their other ends, or on child entities of its own.

| Kind | Leaves free | Limits | Motor or spring |
|---|---|---|---|
| `fixed` | nothing | | |
| `ball` | turning | `swing` cone, `min`–`max` twist about `axis` | |
| `hinge` | turning about `axis` | `min`–`max` angle | speed or position |
| `slider` | moving along `axis` | `min`–`max` way | speed or position |
| `distance` | all but the distance | `min`–`max`: a rod when equal, else a rope | spring to `length` |

```go
hinge := physics.DefaultJoint()
hinge.Kind, hinge.Anchor, hinge.Axis = physics.JointHinge, mgl32.Vec3{-0.5, 0, 0}, mgl32.Vec3{0, 1, 0}
hinge.Limited, hinge.Min, hinge.Max = true, 0, math.Pi/2
hinge.Motor, hinge.Target, hinge.MaxForce = physics.MotorSpeed, 1.5, 40 // rad/s, N·m
err := hinge.Attach(door, world.IdentityGlobal())                       // at rest as they are now
```

Springs and position motors take a `frequency` and a `damping` ratio, whatever the masses. Over `break_force` or `break_torque` a joint sets `broken` and is in `Space.Breaks` for that tick; clear `broken` to mend it. The two ends pass through each other unless `collide` is set. Joined bodies sleep and wake together. `Space.RefusedJoints` has the joints that could not be solved and why.

Joints are a little soft: a chain stays within 1% of its length with a weight of ten links at its end, and stretches more beyond that. Ball joints have no friction, so give the parts of a ragdoll some `angular_damping`. Where more than two joints meet in a body, they close more slowly. See the [example](example_joint_test.go).

## Ragdolls

Package [ragdoll](ragdoll) lets a character fall like a person: it hands its pose to jointed bodies, and takes it back when it gets up. A character is an entity with a `physics.ragdoll`, and the entities of its joints below it, whatever moves them. A `ragdoll.Doll` says which joints have a body, how heavy it is and how far it bends. `Humanoid` makes one for a person from the rest pose and the names of the joints; for any other skeleton, say it bone by bone. What does not hold together is refused by the joint's name.

```go
person, err := ragdoll.Humanoid(joints) // or ragdoll.Doll{...}
plugin := ragdoll.NewPlugin(ragdoll.Config{
	Dolls:  map[string]ragdoll.Doll{"person": person},
	Joints: jointsOf,                    // the entities, in the order of the doll
	After:  []string{"characters.perform"}, // what writes their transforms
})

dolls, _ := ragdoll.Of(w)
err = dolls.Fall(guard, ragdoll.Blow{Impulse: push, Point: hit})
if dolls.Asleep(guard) {
	lie, err := dolls.Rise(guard, time.Second) // back or face; ErrNoRoom, ErrNoGround: it stays down
}
```

The bodies begin with the speeds of the bones. While the character is down, its joints and its root follow them, and its `physics.character` collides with nothing. To get up, the root stands on the ground under the pelvis, or a step aside, and the pose blends into what the animation writes. `Put` stands it elsewhere at once. A query that hits a body finds the character in its `physics.ragdoll_part`. The root has the same scale on every axis, from 0.01 to 100. See the [example](example_ragdoll_test.go).

A person let go lies still after two to three seconds on flat ground. On a slope of 30 degrees it takes four as a rule, but one that rolls can take more than 15. At rest a joint is as a rule within 0.05 rad of its limits; a hard landing bends it further for a moment.

## 2D

Package [flat](flat) is 2D physics on the XY plane for side-view and top-down games: collision, characters and rigid bodies. It is a library, without a plugin or components: the game owns a `flat.Space` and a slice of `flat.Character`, and calls `Step` once a tick.

```go
var space flat.Space
err := space.Add(tile)                           // circles, capsules, boxes, convex polygons
err = space.Move(lift.ID, position, rotation)    // carries and pushes during the next step
hero.Velocity[1] -= gravity * dt                 // gravity stays with the game
err = space.Step(dt, characters)                 // OnFloor, OnWall, OnCeiling, Velocity
hit, ok := space.RayCast(origin, dir, 50, mask)  // also Cast, RayCastAll, CastAll, Overlap
events := space.Events()                         // trigger enter, stay, exit; also Crushed
```

Characters slide, climb slopes and steps, snap to the floor, ride and get pushed by moving colliders, and pass one-way platforms from below or on `DropThrough`. Movement is swept, moving colliders included, so speed does not cause tunnelling. Results depend on IDs, not on the order of calls, and a step allocates nothing once its buffers have grown. See the [example](flat/example_test.go).

```go
err := space.SetGravity(mgl32.Vec2{0, -9.81})     // for bodies only; zero until set
err = space.AddBody(crate)                        // from DefaultBody: 1 m, 100 kg
err = space.ApplyImpulseAt(crate.ID, push, point) // also forces, torques, SetVelocity
err = space.AddJoint(hinge)                       // Pin, Distance (rope, spring), Slider
crate, ok := space.Body(crate.ID)                 // position, velocities, Sleeping
hits := space.Contacts()                          // enter, stay, exit, with the impulse
```

Bodies have mass, friction, restitution and damping, stack, fall asleep and wake. They collide with everything above: moving colliders and one-way platforms, triggers report them, and fast ones do not pass thin walls. Characters stop bodies, push them with at most `Push` newtons, and ride on them. A space without bodies costs and does what it did before. See the [example with bodies](flat/body_example_test.go).

A tile map (`map2d.Tilemap` from core, as Studio paints it) collides through `flat.Tiles`. Every cell with a tile on a shown layer marked `Solid` is solid; the solid cells become as few static boxes as a greedy merge finds, so a 512 by 512 map of ground is a few thousand boxes, not 262,144. `Sync` again after the map changes: only the boxes that differ are removed and added, and a box's ID comes from the map's ID and its cells, so a map gives the same space however it was edited. On isometric maps the shapes are parallelograms, and on hexagonal ones each solid cell is a shape of its own.

```go
tiles := flat.Tiles{ID: mapEntity}                // Collider sets layers and one-way
changed, err := tiles.Sync(&space, tilemap, mgl32.Vec2{x, y}) // each tick; cheap when unchanged
```

## Test

```sh
GOWORK=off CGO_ENABLED=0 go test -short ./...
```

## Releases and license

Trogon is before 1.0, so a release can change an API or a file format in place. The engine modules share one [version](../../VERSION) and tag. See the [release policy](https://trogonengine.github.io/docs/trogon/versions/).

[GPL v3](../../LICENSE).
