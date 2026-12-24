# Run scenarios and compare replays

Replay scenarios against your game and learn the first step, tick and state hash where one fails. It needs no window, renderer or engine.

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

	"github.com/trogonengine/trogon/playtest"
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

## Packages and examples

| Where | What |
| --- | --- |
| [`playtest`](suite.go) | Scenario suites, injected faults and reports |
| [`experiment`](experiment) | Sweeps a parameter in both directions, checks every step's state hash and compares terminal observations |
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

Trogon is before 1.0, so a release can change an API or a file format in place. Each module has its own [version](VERSION) and tag. The [SDK](https://trogonengine.github.io/docs/trogon/) tests updates before it adopts them. See the [release policy](https://trogonengine.github.io/docs/trogon/versions/).

No license has been chosen for this module yet.
