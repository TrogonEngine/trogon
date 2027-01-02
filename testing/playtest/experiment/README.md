# Repeatable parameter sweeps

Run `experiment.Sweep` on an isolated game session. Implement `Probe[T]` to restore a checkpoint, configure one value and step until a terminal observation.

```go
samples, err := experiment.Sweep(ctx, experiment.Plan{
    Min: 20, Max: 55, MaxSteps: 300,
}, probe)
```

The runner repeats the inclusive range in reverse, compares hashes and observations, then restores the checkpoint. A blocked route is a valid result. Missing observations, errors, cancellation or failed restoration discard the run.

Keep callbacks bounded. The limits are 512 values and one million steps including repeats. See [Waterworks traversal](https://github.com/TrogonEngine/waterworks/tree/main/cmd/traversal).
