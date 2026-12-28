# Stream a bridge and a cave roof

A height field fills everything below the surface. To walk beneath a
bridge or a roof, lower the field first. A crossing adds finite solid
covers over the lower path. The same per-patch dimensions feed the
uploaded mesh, physics and surface queries.

~~~go
cfg := terrain.DefaultConfig()
cfg.Crossings = []worlds.Crossing{{
    Floor: procedural.Region{MinX: -5, MaxX: 5, MinZ: -20, MaxZ: 28},
    FloorCM: 100, TopCM: 500, ThicknessCM: 60,
    BankM: 8, ApproachM: 6,
    Covers: []worlds.Cover{{Start: -6, End: 6}, {Start: 12, End: 16}},
}}
plugin := terrain.NewPlugin(cfg)
~~~

For this example set the world's terrain component to `Roads = false`,
`PatchSize = 8`, `PhysicsDistance = 8` and `ViewDistance = 64`. Add a
terrain focus to the character. The SDK's `cmd/window -tour -tour-crossing`
uses this configuration, scripted visits and a navigation LevelPlan
for the descent from the bridge. It samples both banks at half-metre
intervals. The road planner still uses a single elevation per cell.
Supply separate surface grids and explicit accesses when routing across
levels.

## Coordinates and validation

* In this API the two corners of Floor are **inclusive sample coordinates**
  in metres. Here the floor extends along Z. Set AlongX to run along X.
  Each cover spans the width including the two sloped banks. Start and
  End are absolute coordinates along the floor. Leave an open gap between
  consecutive covers.
* Heights and thickness are in centimetres. A bank rises linearly over
  BankM metres, rounded down to whole centimetres. Zero uses a one-metre
  bank. ApproachM extends the flat top beyond each bank. At the open
  ends, the floor connects to the next unmodified terrain sample.
* Choose clearance and slope for your character. This example leaves
  3.4 m under the covers and rises 0.5 m per horizontal metre. The
  crossing validates positive clearance. It makes no assumptions about
  the bodies that will use it.
* The plugin copies the input layer. Overlaps, inverted bounds and
  invalid covers are rejected at app startup. Keep samples inside the
  terrain coordinate limit, elevations within ±10,000 m and the layer
  within 1,048,576 samples including approaches. Validation precedes
  sample generation.
* With generated roads, crossings update the network's lower elevation
  and mark the path. A conflict with a reserved corridor or prop causes
  Map.Err to report the offending location. Move the crossing or revise
  the placement layer. Save the crossing configuration with the project.
  Terrain components alone cannot recreate an app's plugin configuration.

## Which surface is under the player?

`Map.Height(x, z)` samples the lower terrain even outside the active
physics window. For a layered location, query the loaded surface from
just above the feet between ticks.

~~~go
origin := feet.Add(mgl32.Vec3{0, .2, 0})
hit, ok := m.SurfaceBelow(origin, 1)
if ok {
    fmt.Println(hit.Entity, hit.Point[1], hit.Normal)
}
~~~

A downward cast above the roof finds the deck. A cast inside the passage
finds the floor. A cast starting inside a solid has zero distance. For a
ceiling use an upward Space.RayCast with the terrain layer mask. The
surface ID belongs to one clipped piece and changes when crossing a
patch boundary. It repeats after eviction and reload of the same patch.

## Residency

A camera or mission request can warm samples. Only an active focus installs
collision. A patch owns its floor and clipped boxes together. On a refused
load the simulation discards the newly installed patches and keeps the
previous collision window for retry. A checkpoint restores the collision
geometry before the next tick. The visual upload budget is independent.
Each mesh contains its floor and covers in one upload. Crossing patches
and a neighbour ring retain full detail to keep the opening intact.

Run the [terrain tests](../terrain/crossing_test.go) from the worlds module.

~~~sh
go test -count=1 -v -run Crossing ./terrain
~~~
