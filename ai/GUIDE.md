# Behaviour trees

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
| [Gameplay graphs](../core/GETTING_STARTED.md#build-gameplay-in-go) | Doors, lifts, lamps and switches: a few rules on one entity that react to signals. They are scene data that Studio edits, and need no Go code |
| Behaviour trees | Agents that choose between several things to do, take time over them and get interrupted |
| [Scripts](../core/script) | A fixed series of events, such as a tutorial or a cutscene |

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

## Save, hash and roll back

`behave.State` holds no hidden state. Save it between two ticks.

- `CopyFrom` copies without allocating, for a rollback checkpoint. In an app, register it with `World.SetCheckpointCapture`.
- `Hash` feeds a `core.StateHasher`. In an app, register it with `World.AddStateHashSource`.
- `State.MarshalBinary` and `Tree.Load` are for saves. Load returns `behave.ErrTree` if the tree has changed since; start such an agent with a new state.

Draw random numbers from `Tick.Rand`, or from `Tick.RunRand` for a number that stays the same while the action runs.

## See what an agent does

`tree.Running(&state)` returns the active path, such as `guard > chase > chase`. `tree.Dump(&state)` adds the status and the blackboard. Name the nodes to make both easier to read.

## Cost

On an i7-12700, one tick of 1,000 agents with a tree of 15 nodes takes about 0.1 ms and allocates nothing.

```sh
go test -run '^$' -bench . ./ai/behave
```
