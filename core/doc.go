// Package core is Tier 0 of the engine's dependency DAG: the microkernel that
// every other package builds on.
//
// It holds the [App], the [Plugin] contract, the capability resolver that
// orders plugins, the typed resource registry, the scheduler that orders
// each [Stage]'s [System] values and checks their declared access, the
// per-tick [EventBus], generational [Handle] values with their [Arena], and
// [TaskGroup], the only way code outside this package starts a goroutine.
// The frame driver calls [App.Frame] or its separate update and draw halves.
// [Clock] computes the ticks due. A custom [TickDriver] may run more or fewer.
// At the start of each tick [Input] turns the
// events window plugins, replays and agents pushed into that tick's
// [InputSnapshot]. [Pool] runs data-parallel loops, [DoQueue] runs
// work from other goroutines at the frame's safe point, and
// [ThreadExecutor] runs calls on one locked OS thread. The batch math
// kernels are in the subpackage vec.
//
// The determinism core: an App holds [World] values (edit or play mode,
// world-scoped resources, world hooks), a [SchemaRegistry] of component
// schemas with persistence classes, and per world a [CommandBus] that
// applies field-level command batches with authors atomically at a fixed
// point of the tick. [StateHasher] and [World.StateHash] give the state
// hash at a configurable cadence; [ReplayHeader] starts a replay file;
// [LockInstance] keeps one engine instance per project. The error policy
// and its [ErrorCode] values are in errpolicy.go. [NewRedactHandler] wraps
// a log handler so that tokens and other secrets never reach the log.
//
// Rules for this package:
//
//   - It imports the standard library only (and its own subpackages).
//   - Each host lists its plugins explicitly when creating an [App]. The
//     [Text] and [Array] tables are shared across the process.
//   - It never calls os.Exit or log.Fatal; failures are returned as errors.
package core
