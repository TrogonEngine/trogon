# Behaviour trees and senses

A behaviour tree says what an agent does now. In every tick it starts at the most important branch and falls back to the next one. The blackboard holds what the agent knows.

## A first tree

This dog eats when it is hungry and naps otherwise. Hunger interrupts the nap. It is a [tested example](behave/example_test.go).

```go
lib := behave.NewLibrary[*dog]()
lib.Condition("hungry", func(t behave.Tick[*dog]) bool { return t.Game.hunger > 2 })
lib.Action("eat", func(t behave.Tick[*dog]) behave.Status {
	if t.Game.hunger -= 2; t.Game.hunger > 0 {
		return behave.Running // call me again next tick
	}
	return behave.Success
})
tree, err := behave.Spec{Root: behave.Selector(
	behave.Interrupt(behave.If("hungry"), behave.Do("eat")).Named("meal"),
	behave.Do("wait", behave.With{"ticks": 100}).Named("nap"),
)}.Compile(lib)

state := tree.NewState(seed, id) // one for each dog
tree.Step(now, &state, rex)      // once in each fixed tick
```

Compile a tree once and share it. `*dog` is what your actions get as `t.Game`; use a type of your own.

## Trees or gameplay graphs

| Use | For |
| --- | --- |
| [Gameplay graphs](../../foundation/core/GUIDE.md#build-gameplay-in-go) | Doors, lifts, lamps and switches: a few rules on one entity that react to signals. They are scene data that Studio edits, and need no Go code |
| Behaviour trees | Agents that choose between several things to do, take time over them and get interrupted |
| [Scripts](../../foundation/core/script) | A fixed series of events, such as a tutorial or a cutscene |

They work together: let an action call `gameplay.TriggerSignal` to open a door.

## Nodes

| Type | Go | What it does |
| --- | --- | --- |
| `sequence` | `Sequence` | Runs its children in order until one fails |
| `selector` | `Selector` | Runs its children in order until one succeeds |
| `parallel` | `Parallel` | Runs all children in every tick until `need` of them succeed (0 is all) or too many fail. Then stops the others |
| `random` | `Random` | Runs one child, drawn by `weight` |
| `invert` | `Invert` | Swaps success and failure |
| `repeat` | `Repeat` | Runs its child again after each success, `times` times (0 is without end) |
| `cooldown` | `Cooldown` | Fails for `ticks` after its child ended |
| `limit` | `Limit` | Stops its child and fails after `ticks` |
| `guard` | `Guard`, `Interrupt` | Runs its child only while `when` holds |
| `action` | `Do` | Runs a registered action |
| `condition` | `If` | Asks a registered condition |

A selector does not look back at earlier children while a later one runs. A guard with `interrupt` changes that: as soon as its condition holds, it stops the later child and takes over. It must be a direct child of the selector. While its child cools down, or a condition at the start of its child fails, it does not interrupt.

`when` takes conditions joined by `sequence` (and), `selector` (or) and `invert` (not).

Every library has the actions `wait` (`ticks`, `spread`) and `set` (`key`, `value`), and the conditions `is` (`key`) and `compare` (`key`, `op`, `value`).

## The blackboard and arguments

Declare each entry with a type: `bool`, `int`, `float`, `point` or `entity`. An argument is a constant, or an entry after a dollar sign. A register function reads the arguments once, when the tree compiles, so a mistake shows before the game starts.

```go
lib.ActionWith("heal", func(a *behave.Args) behave.Task[*Guard] {
	amount := a.Input("amount", 1.0)       // a constant or "$entry", 1 by default
	total := a.Key[float64]("total")       // an entry to write to
	return behave.Task[*Guard]{
		Run: func(t behave.Tick[*Guard]) behave.Status {
			t.State.Set(total, t.State.Get(total)+t.Read(amount))
			return behave.Success
		},
		Stop: nil, // called when the action is interrupted
	}
})
```

All agents share the function, so keep nothing in its variables that changes. Outside the tree, `tree.Key[bool]("sees")` gives the key for `state.Get` and `state.Set`.

## Trees in files

`behave.Parse` reads the same tree from JSON. Unknown fields are errors.

```json
{
  "board": [{"name": "alarm", "type": "bool"}],
  "root": {"type": "selector", "children": [
    {"type": "guard", "interrupt": true,
     "when": {"type": "condition", "run": "is", "with": {"key": "$alarm"}},
     "children": [{"type": "action", "run": "eat"}]},
    {"type": "action", "name": "nap", "run": "wait", "with": {"ticks": 100, "spread": 50}}
  ]}
}
```

`Compile` reports all faults at once, each with the file, the node and the reason:

```text
dog.json: root.children[1] (nap): unknown argument "tick"; it takes spread, ticks
```

## Sight and hearing

[`sense`](sense) works on slices that the game owns. Fill in where each agent is, step, and read what it knows.

```go
sight, err := sense.NewSight(sense.Eyes{
	Range: 12, Angle: 2, Near: 1.5, // metres and radians
	Notice: 15, Forget: 120, // ticks
	Walls: wallLayers,
})
err = sight.Step(now, space, watchers, targets) // space is the physics.Space
if m, ok := watchers[i].Noticed(); ok {
	// m.Visible, m.At (seen last), m.Last (when)
}
```

- Keep watchers, targets and listeners in ascending order of ID. Step returns an error otherwise.
- Leave the layers of characters out of `Walls`, or an agent's own capsule blocks its eyes. The collider of a target or of the source of a sound does not hide it, nor does the floor or wall that it lies on.
- `Rays` limits the rays of a tick, 64 by default. Watchers take turns. With 1,000 watchers who all have a target in their cone, each gets a ray every 16 ticks, so notice and loss can come that much later. Watchers lose sight of a target as soon as it disappears, falls out of range or leaves the cone. Once the rays run out, only visible targets need these checks.
- `Hearing.Emit` queues a sound. `Carry` is how many metres it is heard in the open, and `Ears.Through` the share of it that is left behind a wall. `sense.SoundOf` makes one from an audio command that the game plays anyway.
- A listener keeps only the last noise. Copy what matters to the blackboard.

Copy the news to the blackboard before the trees step, as `perceive` in the [example](../../examples/guard/simulation.go) does.

## Walking

[`act.Register`](act/act.go) adds `go_to`, `chase`, `patrol`, `flee` and `look_around` to a library. The game's agent type returns its `act.Body` and the `act.Guide` of the level. An `act.Grid` or `act.Mesh` finds the routes.

In each tick call `Guide.Begin`, step the trees, then move the bodies with one of these:

- `Body.Advance` without physics.
- `Body.Velocity` as the horizontal velocity of a `physics.CharacterBody`. Write the new position back to `Body.At`.
- `Grid.Lead`, `nav.Crowd.Step`, `Agent.Advance` and `Grid.Follow`, for agents that walk around each other. Those that stand step aside for those that walk.

The `Guide` limits how many routes are searched in a tick, 16 by default. If more ask, each gets one before anybody gets a second. An agent that has to wait for its first route stands still. Use a `limit` node to bound a walk that another body can obstruct. Bodies walk straight across the links of a grid or mesh. That suits doors; exclude ladders and jumps with the profile. In a crowd, agents do not avoid each other while they cross a link over blocked ground. A walk that starts in the middle of a link, on a cell that closed or in a forbidden area first goes straight to the nearest end or open ground.

An action also fails when its search runs out. For long detours on large grids raise `Grid.Limit`, or `Mesh.Query.Limit` on a mesh.

On a mesh, routes follow the height of its polygons, so `Body.Advance` takes a body over hills. The mesh itself only [approximates the ground](../navigation/GUIDE.md#navigation-meshes).

### When a door closes

Keep the grid from immediately before each `WithDoor` call. After installing the new grid and before stepping the trees, check each body that uses this ground. For example, with an `*act.Grid` called `ground` and a slice of bodies:

```go
before := ground.Grid
closed, err := before.WithDoor(tick, cells, false)
if err != nil {
    return err
}
ground.Grid = closed
for i := range bodies {
    if hit, stopped := ground.RecheckDoors(before, &bodies[i]); stopped {
        fmt.Printf("body %d tick %d door %v region %v\n", i, hit.Tick, hit.Cell, hit.Region)
    }
}
```

Only a newly blocked cell on the remaining walk stops the body. The report identifies the first such cell and its region before closure. The next tree step requests a replacement under the usual search budget. Record `Body.Planned` and a copy of `Body.Route` after that step to inspect the detour. If the budget runs out, the body waits and retries. A patrol with no way around fails. Recheck each door event during replay, in the same order. Link changes need separate handling.

Run `go test -v ./simulation/ai/act -run TestPatrolRecheckDoors` from the repository root to replay a mid-patrol closure twice, print the replacement routes, compare state hashes and check every movement against the closed grid.

## Save, hash and roll back

`behave.State`, `act.Body`, `sense.Watcher` and `sense.Listener` hold no hidden state. Save them together with `Guide.Round`, `Guide.Full`, `Sight.Next`, `Hearing.Queue` and `Hearing.Next`, between two ticks.

- `CopyFrom` copies without allocating, for a rollback checkpoint. In an app, register it with `World.SetCheckpointCapture`.
- `Hash` feeds a `core.StateHasher`. In an app, register it with `World.AddStateHashSource`.
- `State.MarshalBinary` and `Tree.Load` are for saves. Load returns `behave.ErrTree` if the tree has changed since; start such an agent with a new state.

Draw random numbers from `Tick.Rand`, or from `Tick.RunRand` for a number that stays the same while the action runs.

## See what an agent does

`tree.Running(&state)` returns the active path, such as `guard > chase > chase`. `tree.Dump(&state)` adds the status and the blackboard. Name the nodes to make both easier to read.

## Cost

On an i7-12700, one tick of 1,000 agents with a tree of 15 nodes takes about 0.1 ms and allocates nothing. The whole tick of 1,000 guards in the example, with senses and routes, takes 0.2 to 0.3 ms. Searches on a grid allocate.

```sh
go test -run '^$' -bench . ./simulation/ai/behave ./simulation/ai/sense ./examples/guard
```

Not built: cover points, squads, a Studio window for trees, and actions that take ladders and jumps.
