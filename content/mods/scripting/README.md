# Gameplay scripts

Place `game.tmod` beside `mod.json`. The game's `mods schema` command lists
available events, fields and actions. This example uses the starter's
`tick` event to set a walking speed and a sprint speed.

```go
func speedFor(base, bonus number) number {
    result := base + bonus
    return clamp(result, 1, 12)
}

func tick() {
    bonus := 0
    if shift { bonus = 3 }
    speed = speedFor(4, bonus)
}
```

Use `:=` to declare a local in a block. Update writable values with `=`,
`+=`, `-=`, `*=` or `/=`. A local lasts
until the closing brace. It cannot shadow a visible value. The initializer
can be any numeric expression. Only a top-level `var name = number` with a
numeric literal initializer persists in the playthrough's private state.

A helper has named `number` parameters, a `number` result and one final
`return`. Parameters are passed by value. Helpers can call each other in
any declaration order. A helper only sees its parameters and locals.
Pass event fields and private values explicitly. Keep `subject("owner:id")`
checks and game actions in the event handler.

- `abs(x)` returns the absolute value.
- `round(x)` rounds to the nearest integer, with ties away from zero.
- `floor(x)` rounds down and `ceil(x)` rounds up.
- `snap(x, step)` rounds to the nearest multiple of a positive step.
- `lerp(a, b, t)` interpolates from a to b. Values of t outside 0 to 1 extrapolate.
- `min(a, b)` and `max(a, b)` select the lesser or greater value.
- `clamp(value, low, high)` limits a value to the inclusive range.
  Inverted bounds fail the handler.

Arithmetic uses finite 64-bit floating-point numbers. Zero is false.
Comparisons return 0 or 1. The logical operators `&&` and `||` short-circuit.
Division by zero, overflow, invalid bounds or a rejected action argument
discard the handler's field changes, private writes and action requests.

For errors tied to a source operation, use
`loc, ok := errors.AsType[*scripting.SourceError](err)`. When `ok` is true,
`loc.Line` and `loc.Column` give the one-based line and byte column in the
original file. A failing helper points to the operation inside the helper.
The first failure wins even if later statements also fail.

After a tick, use `for id, err := range bindings.NewFaults` to report each
newly paused instance once. `bindings.Fault(id)` remains available while
the instance is paused. A successful reload clears its error.

## Move an entity

In Studio, [attach a script](../../../docs/guides/studio-tools.md#move-an-object-during-play)
using the Inspector. The `gameplay.script` component stores the authored
path, for example `scripts/lift.tmod`. The starter runs visual graphs and
then entity scripts before transform propagation. A Go system that also
writes transforms can use `Before: []string{"gameplay.run"}` to run first.

Custom scene players using `project.ReadSaved` and `Saved.Play` can include
`store.NewPlugin()`, `gameplay.Plugin{Before: []string{scripting.UpdateSystem}}`
and `scripting.NewPlugin()`. The scene loader compiles each referenced
file once and binds the instances on Play. For a custom world without
scene files, use the explicit API below.

The optional Go plugin drives local positions in play worlds. Run the
[lift demo](../../../examples/tmod/main.go) from the repository root with
`CGO_ENABLED=0 go run ./examples/tmod`. The game embeds
[`lift.tmod`](../../../examples/tmod/lift.tmod) and compiles it once.

```go
var speed = 2

func update() {
    x += speed * dt
}
```

Register `store.NewPlugin()` and `scripting.NewPlugin()` in the app.
For a live entity with a transform, bind its stable ID between ticks.

```go
script, err := scripting.CompileEntity(source)
if err != nil {
    return err
}
scripts := w.MustResource[*scripting.Bindings]()
return scripts.Attach(id, script)
```

Each attachment has its own private variables. All handlers can read and
write local `x`, `y` and `z`. Only the required `update` handler can read
`dt`, the fixed tick duration in seconds. The plugin runs before
`world.propagate`. Order other transform writers relative to
`scripting.UpdateSystem`. For example, add
`gameplay.Plugin{Before: []string{scripting.UpdateSystem}}` to let a
visual graph move an entity before its script reads the new position
in the same tick.

- `Attach` runs optional `init` once. A failed update pauses only that
  entity. Inspect the error with `scripts.Fault(id)`.
- The game controls source loading and reload timing. Compile a replacement
  and call `scripts.Reload(id, next)`. Matching private names keep their
  values. New names use their defaults. The optional `reload` handler runs
  once. A successful reload clears the fault. A failed reload preserves
  the old program, state and position.
- Call `scripts.Detach(id)` before removing the entity to run optional
  `destroy`. World shutdown also detaches live bindings. The plugin drops
  stale handles on the next tick, even if the ID has been reused.

The world state hash includes script identity, fault status and private
values. Saving these values to disk is up to the game.

To schedule updates yourself, call `script.Attach(&position)` with a
`[3]float32` position. Use the returned entity's `Update(&position, dt)`,
`Reload(next, &position)` and `Detach(&position)` methods. Go callers pass
`dt` as a `time.Duration`.

## Limits

| Resource | Maximum |
|---|---|
| Source | 16 KiB |
| Parsed syntax tree, including the implicit package clause | 512 nodes, 32 levels |
| Top-level private variables | 16 |
| Names of private variables, locals, helpers and parameters | 64 bytes each |
| Parameters per helper | 8 |
| Simultaneously active helper calls | 8 |
| Live numeric slots across the event and active helpers | 64, including game fields, private variables, parameters and locals |
| Expanded syntax per handler or helper | 2,048 body nodes, counting both branches and each called helper body at every call site |
| Game action requests per handler invocation | 16 |

The compiler checks unused helpers too. Recursive calls, loops, imports,
native code, file access and networking are unavailable. For action targets
and save integration, see the [mod author guide](../GUIDE.md).
