# Run scenarios and compare replays

Replay scenarios against your game and learn the first step, tick and state hash where one fails. Or [let the computer play](#let-the-computer-play) a level and report where players get lost. It needs no window, renderer or engine.

[Documentation](https://trogonengine.github.io/docs/playtest/) · [All modules](https://trogonengine.github.io/docs/modules/) · [Changelog](https://trogonengine.github.io/docs/changelogs/playtest/)

## Install

```sh
go get github.com/trogonengine/trogon@latest
```

Needs Go 1.27 or later.

## Run a scenario

Give a `Suite` a parser and a simulator. Your game supplies both.

```go
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"

	"github.com/trogonengine/trogon/testing/playtest"
)

type route struct{ Steps, Goal int }

func main() {
	suite := playtest.Suite[route]{
		Parse: func(r io.Reader) (route, error) {
			var s route
			dec := json.NewDecoder(r)
			dec.DisallowUnknownFields()
			if err := dec.Decode(&s); err != nil || dec.Decode(new(json.RawMessage)) != io.EOF {
				return route{}, errors.New("expected one route")
			}
			if s.Steps < 1 || s.Steps > 1000 || s.Goal < 1 {
				return route{}, errors.New("invalid route length or goal")
			}
			return s, nil
		},
		Simulate: func(_ context.Context, s route, c *playtest.Case) error {
			for x := range s.Steps { // run your game here
				c.Step, c.Tick, c.Action = x+1, uint64(x+1), "walk"
			}
			if s.Steps < s.Goal {
				return errors.New("the goal was not reached")
			}
			return nil
		},
	}
	result, _, err := suite.RunData(context.Background(), "corridor", []byte(`{"Steps": 3, "Goal": 4}`))
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(result.Evidence())
}
```

The run completes with a failed case. The printed record names `corridor`, step 3, tick 3 and the failure `the goal was not reached`. Change `Goal` to 3 to see a passing case.

## Read the results

- `Suite.RunData` takes one scenario as bytes. For files, `Files(dir)` lists the names without `.json`, sorted by name. `Suite.Run` reports cases in the order requested, including duplicates.
- Check both the returned error and each result. Invalid requests and cancellation stop a run. A malformed scenario or failed simulation sets `Case.Failure` and lets the suite continue. Simulation error messages appear in the report, so leave private data out.
- The runner caps each scenario at 1 MiB. Your parser must validate the entire input and bound the work. `Case.ScenarioHash` identifies the validated bytes. The simulator supplies the game state hash in [`Case.Hash`](evidence.go) and records the one-based step as it starts each action.
- An optional `CheckFault` runs after a successful baseline. Apply the mutation to a disposable copy because both callbacks receive the same parsed scenario. Check `Fault.Status` separately from `Case.Failure`.

## Try the Lamps example

Run this command from the repository root.

```sh
GOWORK=off go run ./example/lamps/cmd/lamps-playtest \
  -scene example/lamps/testdata/scene.json \
  -dir example/lamps/testdata/scenarios -scenario porch
```

[`porch`](example/lamps/testdata/scenarios/porch.json) waits five ticks and toggles the porch light, ending at step 2, tick 6. Omit `-scenario porch` to run all three cases. One fails on purpose. [`storm`](example/lamps/testdata/scenarios/storm.json) reports `expected lit cellar` at step 5, tick 45, and the command exits with status 1.

## Let the computer play

An [`Explorer`](explore.go) plays a level by itself and reports where a player would get lost. Give it a [`Game`](explore.go): reset, step with a named input, position, on the ground or not, a coverage key and a hash of the state.

~~~go
x := playtest.Explorer{
	New:    func() playtest.Game { return newGame(level) },
	Inputs: []string{"wait", "left", "right", "jump", "jump left", "jump right"},
	Steps:  40_000, // for each seed
	Seeds:  []uint64{1, 2, 3, 4},
	Bottom: -3, // below every place the player may be
	Areas: []playtest.Area{
		{Name: "treasure room", Min: playtest.Vec{21, 15, 0}, Max: playtest.Vec{27, 18, 0}},
		{Name: "exit", Min: playtest.Vec{46, 7, 0}, Max: playtest.Vec{47, 8, 0}, Exit: true},
	},
}
report, err := x.Explore(ctx)
if err != nil {
	return err
}
for _, f := range report.Findings {
	fmt.Println(f.Kind, f.Name, f.Place, f.Detail, f.Inputs)
}
~~~

The explorer remembers the shortest way to every key it saw. It returns to a key it has seen little of, tries random inputs from there, and moves on when nothing new turns up. Seeds run in parallel. The same explorer and game give the same report, whatever the number of workers.

| Finding | Meaning |
| --- | --- |
| `Crash` | A step returned an error or panicked, or the position is not a number |
| `Fell` | The character is below `Bottom`; `Place` is where it sank below the ground it last stood on |
| `Stuck` | It did not move for `Still` ticks, nor with any input held for `Hold` ticks |
| `NoWayOut` | It moves, but never left the place in at least `Trap` ticks |
| `Unreached` | No seed got to an area |
| `Silent` | An event made no sound; the game reports these if it is a `SoundChecker` |

Alike findings are one finding, with the shortest replay and the number of times it happened. `Explorer.Reproduce` plays a finding again. `Unstable` means that a replay ended differently, so the game does not repeat itself.

- Choose a `Key` that changes about once per step of the character, such as the tile it is in. Add what opens new ways, such as a key it holds.
- Mark where the level ends with `Exit`. A place then has a way out if it leads to an exit. As long as no exit was reached, the place with the most keys counts as the level itself, and a last room that nobody can leave may be reported.
- Implement `Snapshotter` if the game can save its state. Otherwise the explorer walks back from the start each time, and these ticks count against `Steps`. The cave example then gets ten times the ticks.
- `NoWayOut` and `Unreached` say that random play did not manage it. With few ticks a difficult jump looks the same as an impossible one, so raise `Steps` and `Trap` before you change the level.
- The explorer stops at `Steps`. It cannot stop a step that never returns, and errors that end the process, such as a stack overflow, end the explorer too.

### Keep a finding as a regression test

Save a finding as JSON in a directory of its own, and run the directory with `Explorer.Suite`:

~~~go
names, err := playtest.Files("testdata/findings")
if err != nil {
	t.Fatal(err)
}
err = x.Suite().Run(ctx, "testdata/findings", names, func(c playtest.Case, _ *playtest.Fault) {
	if c.Failure != "" {
		t.Error(c.Evidence())
	}
})
~~~

A case fails while the problem is there and passes once it is solved. For `NoWayOut` it searches for a way out from the end of the replay, and for `Unreached` it explores again with the same seeds and ticks. A change to the level or to the controls can lead the inputs elsewhere, and the case then passes without proof, so explore the level again after large changes.

The [cave example](../../examples/playtest/cave/README.md) has a broken and a mended level with tests for all of this.

## Packages and examples

| Where | What |
| --- | --- |
| [`playtest`](suite.go) | Scenario suites, injected faults and reports |
| [`experiment`](experiment) | Sweeps a parameter in both directions, checks every step's state hash and compares terminal observations |
| [`Explorer`](explore.go) | Plays a level by itself to find falls, traps, crashes and places out of reach |
| [`examples/playtest/cave`](../../examples/playtest/cave) | A platform level with three faults for the explorer to find |
| [`example/lamps`](example/lamps) | A small second project with its own scenarios |
| [Waterworks adapter](https://github.com/TrogonEngine/waterworks/tree/main/cmd/internal/playtest) | The same suite on a full game |

## Share a failure

[`Export`](regression.go) writes a regression bundle with the scenario, its inputs, the first mismatch and the build. Paths are relative. Prompts and model replies are omitted unless you enable `ExportOptions.Conversation`. The exporter redacts recognised credentials and home paths in free text and rejects replay inputs that contain them.

[`OpenBundle`](regression.go) checks the bundle, including its digest, project, playtest version and input hashes. [`Replay`](regression.go) runs it in another checkout and reports whether the same mismatch appears. Try [exporting and replaying the Lamps failure](example/lamps/README.md#regression-bundles).

## Test

```sh
GOWORK=off CGO_ENABLED=0 go test -short ./...
```

## Releases and license

Trogon is before 1.0, so a release can change an API or a file format in place. The engine modules share one [version](../../VERSION) and tag. See the [release policy](https://trogonengine.github.io/docs/trogon/versions/).

[GPL v3](../../LICENSE).
