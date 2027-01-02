# Pathfinding and crowds

Find paths across grids and steer crowds along them. Areas can cost more, doors can close, and links cover jumps, ladders and teleports, on grids and on meshes. The same input gives the same result to the last bit.

## Install

```sh
go get github.com/trogonengine/trogon@latest
```

Needs Go 1.27 or later. The package name is `nav`.

## Route a guard across a wall

Run this [example](example_test.go) from the repository root with Go 1.27 or later.

```sh
go test -v -run '^Example$' ./simulation/navigation
```

The guard avoids expensive mud and jumps over the wall. The return path is unreachable because the jump only goes one way.

## Find a path

This room has a wall down column 2. Its only opening is at row 2. Closing that cell changes the route for the next search and leaves the original grid available to searches already in progress.

```go
package main

import (
	"fmt"

	"github.com/trogonengine/trogon/simulation/navigation"
)

func main() {
	wall := nav.Rect{Min: nav.Cell{X: 2}, Max: nav.Cell{X: 2, Z: 1}}
	room, err := nav.Bake(5, 3, 0, []nav.Rect{wall})
	if err != nil {
		panic(err)
	}
	closed, err := room.WithDoor(10, []nav.Cell{{X: 2, Z: 2}}, false)
	if err != nil {
		panic(err)
	}
	start, goal := nav.Cell{}, nav.Cell{X: 4}
	fmt.Println(room.Find(start, goal).Partial)   // false
	fmt.Println(closed.Find(start, goal).Partial) // true
}
```

The [example](example_test.go) adds mud, a jump and an agent that walks the path.

## What to call

| To | Call |
| --- | --- |
| Find a path, or the way to the closest cell in reach | `Grid.Find` |
| Make the grid of terrain, with its cliffs and water | `BakeTerrain` |
| Open and close doors | `Grid.WithDoor` |
| Price ground per agent, or forbid it | `Grid.WithAreas`, `NewProfile`, `Grid.Query` |
| Add jumps, ladders and teleports, one-way or both ways | `Grid.WithLinks`, `Grid.WithLink`; `Path.Hops` says where to play the action |
| Join two rooms by a doorway or a link | `Stitch`, `Bridge` |
| Plan across overlapping surfaces | `NewLevelPlan`, `SetRoom`, `SetAccess`, `Find` |
| Learn why a path falls short | `Path.Failure` |
| Spread a search over several ticks | `Grid.Search`, then `Search.Step(n)`; the path is the one `Query` gives |
| Keep the fewest waypoints, in continuous coordinates | `Grid.Smooth` |
| Walk many agents around each other | `NewCrowd`, `Crowd.Step` |
| Bake a navigation mesh from level geometry | `BakeMesh`; `colliders.Solid` and `colliders.Ground` convert physics colliders |
| Re-bake the tiles a moved collider reaches | `Mesh.Rebake` |
| Find a path, cast a ray or snap a point on a mesh | `MeshQuery.Find`, `MeshQuery.Raycast`, `Mesh.Nearest` |
| Join ground on a mesh by jumps, ladders and doors | `Mesh.WithLinks`, `Mesh.WithLink`; `MeshPath.Hops` says where to play the action |
| Reuse recent corridors | `NewPathCache`, `MeshQuery.Cache` |
| Save a mesh and load it | `Mesh.MarshalBinary`, `Mesh.UnmarshalBinary` |

## Grids and costs

Each grid covers one elevation on the XZ plane. [`Bake`](grid.go) takes width, height, clearance and solid rectangles. Coordinates start at zero and include both corners of a rectangle. Clearance expands obstacles along both axes, clipped to the grid.

Every `With` method returns a new grid. `WithDoor` updates only the listed cells. Use a tick at least as large as the last door or link update. To recheck a segment after a door changes, call `Grid.Clear` on the new grid. It checks both neighbours at an exact corner. For continuous positions use `Grid.ClearLine`. To identify a new obstruction, call `closed.ClosedSince(room, from, to)` with the grids from immediately after and before the change. The report names the first newly blocked cell, its previous region and the update tick. The [AI guide](../ai/GUIDE.md#when-a-door-closes) shows how to stop and reroute a patrol.

A step costs the mean of its two cells, one on plain ground. `Path.Cost` measures the original route before smoothing. `Grid.Find` charges every area like plain ground. Use `Grid.Query` for agent-specific costs.

## When a route falls short

- Check `Path.Partial` and `Path.Failure` before following a route. A blocked start or an endpoint outside a single grid gives no waypoints. For an agent that stands on a blocked cell, or in the middle of a link, start from the cell that `Grid.WayOut` returns. For an unreachable goal, `Grid.Find` can return a usable prefix. To request that behaviour with `Grid.Query`, set `Closest`.
- Searches expand at most 20,000 nodes by default. Raise `Query.Limit` for costly areas on large grids. Search memory is pooled and follows the ground a search covers, not the size of the map. Above 262,144 cells, `Find` and other `Closest` queries still search up to the limit for an unreachable goal. Without `Closest`, `Grid.Query` fails at once, as on smaller grids.
- [`Stitch`](stitch.go) joins adjacent door cells in world coordinates. `Bridge` joins nonadjacent cells by a link. Both rooms share one search budget. Keep the start in the first room and the goal in the second. If the second room has a zero `Grid` or the goal lies outside it, `Seam.Find` stops at the exit if it can reach it.

## Overlapping surfaces

A [LevelPlan](levels.go) keeps each grid on a named surface within a region. It never joins the two cells directly above one another unless you give it an explicit access. Use a plan per trip, from one goroutine.

~~~go
road := nav.LevelID{Region: "river", Level: "road"}
deck := nav.LevelID{Region: "river", Level: "deck"}
query := nav.LevelQuery{
    Start: nav.LevelPoint{Surface: road}, Goal: nav.LevelPoint{Surface: deck},
    HeightCM: 180, MaxStepCM: 35,
}
plan, err := nav.NewLevelPlan(query, []nav.Access{{
    From: nav.LevelPoint{Surface: road, Cell: nav.Cell{X: 3}},
    To: nav.LevelPoint{Surface: deck, Cell: nav.Cell{X: 3}},
    Kind: "stairs", TwoWay: true, Cost: 4, StepCM: 18, ClearanceCM: 210,
}})
if err != nil { return err }
if err := plan.SetRoom(road, roadRoom); err != nil { return err }
before := plan.Find() // stops before the stairs if the deck is absent
if err := plan.SetRoom(deck, deckRoom); err != nil { return err }
after := plan.Find() // reuses the walk on the road
~~~

Use world cells for access endpoints and local cells when baking each room. The game supplies grids for the agent's footprint, step and headroom, plus the largest step and minimum overhead clearance along each connection. Use the same cell scale across levels. A two-way access assumes the same limits and price in both directions. For different costs, define two one-way accesses.

Walk each leg on its own surface and take only its indicated exit. A final exit of −1 means stop. When the reason is `Unloaded`, request `Missing` and replan after loading. A partial route never charges for or traverses the missing connection. Call `SetRoom(id, nav.Room{})` to unload a surface. Replace a room after a door or terrain change, or call `SetAccess(index, false)` to close a connection. Call `Find` again before moving. Start a new plan if the agent moved or its profile changed.

The planner compares complete routes by cost, preferring earlier discoveries on ties. Without a complete route it can return the cheapest reachable frontier whose remaining levels are connected ignoring grid obstacles. Each call limits new grid expansions. When they run out it returns the cheapest complete route found until then, or none. The plan caches walks between endpoints, which can take quadratic space in the number of endpoints in a room. Use a small set of relevant regions. [Tests](levels_test.go) exercise alternate exits, reloading and impassable stairs.

## Crowds

The caller owns the [agents](crowd.go) and moves them by the `Velocity` that `Crowd.Step` picks. Positions and radii are in cells. Centres stay on open cells, so bake the clearance from walls into the grid; `Radius` only counts towards other agents. An agent that waits at a link reports `AtLink` until `Resume`, and one without progress reports `Stuck`. Agents who share a goal fill the road up to it: `Arrived` means at the end, or up against others who arrived there before, so a goal with many agents has a queue, not `Stuck` ones. Agents at rest step aside for those who want through, and one carried away from its goal walks back, so `Arrived` can turn into `Moving` again. Set `Agent.Profile` to the profile of its route, so that the agent keeps off the same ground as the route does. Walls stop a crowded agent, areas do not: others may push it into a forbidden one, and a fast agent with little `Acceleration` may swing into one in a turn. Results are the same to the last bit whatever the order of the agents, and a copy of the agents is a checkpoint.

### Larger crowds

Pass an existing `*core.Pool` to `nav.NewCrowd(nav.CrowdConfig{Pool: pool})` to plan velocities in parallel. Create the pool once with `core.NewPool` in your plugin’s `Init`, using a task group from `app.NewTaskGroup`. Leave `Pool` nil for serial planning. Keep calling `Step` once per tick with the full crowd. Workers read the same positions, and `Step` applies all decisions in ID order before it returns. Each worker keeps its own scratch space for neighbours and detours.

The [crowd demo](../../cmd/internal/crowd) starts with 100 people. Change the number with `-crowd-size`. Each walker needs a free starting cell on the roads, so the limit depends on the seed. If the roads fill up, the startup error reports their capacity. Use `-system-workers 1` to compare with serial steering.

```sh
go run ./cmd/window -crowd -crowd-size 200 -seed 42
go run ./cmd/window -crowd -crowd-size 300 -seed 1
```

Run the same 200-person scene without a window to compare one worker with four. The benchmark measures steering and movement alone at 200, 1,000 and 4,000 agents. A fixed iteration count keeps the routes and ticks identical.

```sh
go test -count=1 -run '^TestLargeCrowd$' -v ./cmd/internal/crowd
go test -run '^$' -bench '^BenchmarkCrowdPool$' -benchtime=120x -count=3 -benchmem ./simulation/navigation
```

### Opposing pedestrians

For walking on plain ground, use `Grid.PedestrianTrail` with the agent’s radius. Plan every participant this way. Continue calling `Crowd.Step` and advancing the agents, including the people in line.

```go
path := grid.Find(person.Position.Cell(), destination.Cell())
if path.Partial {
    return fmt.Errorf("walk to %v failed (%v)", destination, path.Failure.Reason)
}
route, err := grid.PedestrianTrail(path, person.Position, destination, person.Radius)
if err != nil {
    return err
}
person.Follow(route)
```

The planner looks for straight, one-cell-wide passages with room for a turn at both ends. Each approach needs two open rows of three cells across the path. The waiting bay sits to one side of the opening to keep the exit clear. Other stretches use ordinary steering. This planner accepts radii above zero and up to 0.45 cells, leaving room to turn. A normal queue keeps its place without stalling. A closure on the approach, crossing or exit lets the stall timer run so the caller can replan when the agent reports `Stuck`. So does someone in the passage who cannot make way. Use `Smooth` for links and weighted ground. The grid still defines clearance from walls. For extra separation between neighbours set `CrowdConfig.Padding` in cells per agent.

The front of the longest-waiting line enters first, with ties broken by stable ID. Up to four people follow in a group. An opposing line ready at handover gets the next turn. A closed cell blocks admission, and so does an occupant at a link or one who walks there without a `PedestrianTrail`. Those at rest in the passage step ahead of whoever enters. A person may spend considerable time waiting at a busy passage. `Agent.Waiting` counts seconds in the approach queue, and `Agent.Batch` records the position in the active group. Save both with the route and the other agent fields. Recheck connectivity if the grid changes, and let a queue resume when temporary obstacles move.

## Navigation meshes

A [Mesh](navmesh.go) covers the ground of a 3D level with convex polygons, for one size of agent. [`BakeMesh`](navmesh.go) builds it from `Solid`s: boxes, spheres, capsules, convex solids, triangle meshes and height fields, each placed by a `Transform`. The [colliders](colliders/colliders.go) package makes them from the static colliders and grounds of the physics contract. Mesh, hull and compound colliders need the vertices and triangles of their mesh asset. `colliders.Solid` returns false for what is left out: triggers, kinematic colliders, and those three without a usable mesh.

~~~go
mesh, err := nav.BakeMesh(nav.MeshConfig{
    Bounds:   nav.Bounds{Min: nav.Vec3{Y: -1}, Max: nav.Vec3{X: 64, Y: 8, Z: 64}},
    CellSize: 0.1, CellHeight: 0.1,
    AgentRadius: 0.3, AgentHeight: 1.8, MaxClimb: 0.35, MaxSlope: math.Pi / 4,
}, solids)
if err != nil { return err }
query := nav.MeshQuery{Profile: guard, Cache: nav.NewPathCache(64)}
path := query.Find(mesh, from, to)
if path.Partial {
    return fmt.Errorf("no way to %v (%v)", to, path.Reason)
}
walk(path.Points) // corners, both ends included
~~~

The bake works as Recast does. It voxelizes the solids, then keeps the tops that are flat enough, have room above for the agent and lie beyond its radius from any edge. A step no higher than `MaxClimb` joins two tops; anything higher is a wall or a drop. Heights are whole layers of `CellHeight`, tops rounded up and the climb down, so choose a `CellHeight` that divides `MaxClimb` and the heights of the steps. The remaining ground splits into regions, and their simplified outlines become polygons of up to six corners. Where a polygon would lie more than `MaxClimb` and a layer above or below the ground, as on a round hill, it is split into smaller ones. Walls keep the agent's radius from solids, give or take a cell and `MaxEdgeError` cells. A mesh face counts as ground on the side from which its corners turn counter-clockwise, as in glTF. Give a solid an `Area` to price its top through a `Profile`, or mark it `Unwalkable` to keep agents off it.

The mesh is baked in square tiles of `TileSize` cells. When a collider moves, is added or is removed, call `Rebake` with all the solids and the bounds of the change: before and after a move. It rebuilds only the tiles in reach and returns a new mesh, leaving the old one as it was. The same solids and configuration bake the same bytes of `MarshalBinary` on every processor, and a rebaked tile matches a fresh bake.

`MeshQuery.Find` snaps both ends to the mesh within `Extents`, runs A* over the polygons, and pulls a string through the corridor. Corners of the path touch walls and polygon corners. They are the corners seen from above, so a straight walk between them can pass through a hill. Set `Bends` to add a point wherever the mesh under the path bends. A path that cannot reach the goal ends at the closest point of the polygons the search reached; `Reason` says why, and is `Forbidden` only if ground closed to the profile leads to the goal. Searches take their ends to the nearest square metre of a large polygon, so an agent takes the door beside it. A `PathCache` reuses the corridor for any two points on the same squares, until a tile the search touched is rebaked. It reuses a path that did not reach its goal only for that very goal. A query reuses its memory, so a warm one allocates nothing. Use one query per goroutine.

`UnmarshalBinary` loads a mesh from the bytes of `MarshalBinary` without the solids, and refuses damaged bytes. A loaded mesh gives the same paths and can be rebaked.

### Jumps, ladders and doors

A [`MeshLink`](meshlinks.go) leads from one place of the mesh to another where no ground does. It has the fields of a grid's `Link`: a `Kind` that the game defines, both ends, a `Cost`, `TwoWay` and `Disabled`. Here the ends are points in metres, and the cost is in metres of plain ground.

~~~go
mesh, err = mesh.WithLinks([]nav.MeshLink{
    {Kind: "jump", From: ledge, To: yard, Cost: 3},
    {Kind: "door", From: hall, To: cellar, Cost: 2, TwoWay: true, Disabled: true},
})
if err != nil { return err }
mesh, err = mesh.WithLink(1, true) // the door opens; nothing is baked
if err != nil { return err }

path := query.Find(mesh, from, to)
for _, hop := range path.Hops {
    play(hop.Kind, path.Points[hop.Step], path.Points[hop.Step+1])
}
~~~

Between `Points[Step]` and `Points[Step+1]` the agent takes the link. It walks straight between all other points. `NewProfile` names the kinds that an agent cannot take.

- For a door, bake the level with the door shut and put a link across it. The ends go where an agent stands before and behind the door, at least its radius away.
- The ends snap to the closest ground, up to two agent radii and a cell to the side and half the agent's height up or down. `Mesh.LinkEnds` returns where they landed, or false when an end has no ground or both share a polygon. `Mesh.WayOut` returns the end by which an agent gets back from the middle of a link.
- `Rebake` keeps the links and looks for their ground again. `MarshalBinary` includes them.
- A `PathCache` drops the paths that a change to a link can affect. `WithLinks` makes it drop them all, so set the links once and use `WithLink` while the game runs.
- A link that costs less than the walk between its ends, such as a teleport, makes every search on the mesh look at more polygons, even while it is disabled.
- `Raycast` and `Neighbours` ignore links.

Not yet built: obstacles that move without a rebake; a detail mesh, so heights inside a polygon are only approximate; and crowds on meshes.

## Test

```sh
GOWORK=off CGO_ENABLED=0 go test -short ./...
```

## Releases and license

Trogon is before 1.0, so a release can change an API or a file format in place. The engine modules share one [version](../../VERSION) and tag. See the [release policy](https://trogonengine.github.io/docs/trogon/versions/).

[GPL v3](../../LICENSE).
