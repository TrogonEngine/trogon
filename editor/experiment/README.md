# Repeatable simulation experiments

Use `experiment.Sweep` to compare integer settings from one checkpoint.
The game supplies the controller and decides what counts as success. The
runner verifies that a repeat of each trial produces the same simulation
hashes and terminal observation.

## Probe contract

1. Create an isolated session and play to the decision point. Keep an
   immutable checkpoint including the simulation clock and any game state.
2. Implement `Probe[T]`. `Restore` rewinds the session. `Configure` changes one
   candidate setting and resets any counters your probe uses. `Step` submits
   one tick of input and returns a comparable observation when finished.
3. Call the runner with an inclusive range in the game's own units.

```go
samples, err := experiment.Sweep(ctx, experiment.Plan{
    Min: 20, Max: 55, MaxSteps: 300,
}, probe)
```

Only completed trials produce samples. The runner repeats values in reverse
order, checks each tick, then restores the starting checkpoint. It discards
partial evidence on errors, cancellation or an unsuccessful final restore.
A terminal observation can encode a failed gameplay goal. For example, a
probe can report a blocked route after 300 ticks. Failure to report **any**
observation by the step limit aborts the experiment.

Run at most 512 values and one million total steps including repeats.
Cancellation is cooperative between callbacks. Keep callbacks bounded and
run the probe on its own session rather than the active play window.

The Waterworks example lives in `cmd/internal/traversal` and its JSON
command in `cmd/traversal`.
