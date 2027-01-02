# Lamps: a second project

A minimal scene of lamps that runs portable scenarios through the same [Suite](../../suite.go) as Waterworks, without importing it. The project registers named actions (`toggle`, `wait`, `flicker`) and predicates (`lit`, `dark`). A scenario refers only to those names, a seed and bounded ticks.

From this directory, run one passing case, then replay the full set.

```sh
(cd testdata && GOWORK=off go run ../cmd/lamps-playtest -scenario porch)
(cd testdata && GOWORK=off go run ../cmd/lamps-playtest)
```

The full set intentionally exits with status 1. Compare [evening](testdata/scenarios/evening.json) and [storm](testdata/scenarios/storm.json). The seed changes which lamp flickers. With seed 1, `storm` fails at step 5, tick 45, because the cellar is dark.

The command runs the saved scene. `Lab` runs the open, possibly unsaved scene for an editor. Both report the same first failed action, seed, tick and hash. Each run simulates a decoded copy, so a cancelled run returns no result and leaves the scene unchanged.

## Regression bundles

Run these commands from `testing/playtest/example/lamps`. The first command writes the bundle to the repository root and exits with status 1 because `storm` failed. The replay succeeds when it reproduces that failure.

```sh
(cd testdata && GOWORK=off go run ../cmd/lamps-playtest -export ../../../../storm.regression.json)
(cd ../../.. && GOWORK=off go run ./testing/playtest/example/lamps/cmd/lamps-playtest -replay storm.regression.json)
```

`-export` writes the first failed case with its scenario, scene, seed, first mismatch and build. The same run writes the same bytes. Paths are relative to the module; credentials and home paths are removed. `-suggestion file.json` records the agent that wrote the scenario; its prompt and reply are kept only with `-include-conversation`, and never their credentials. A scenario or scene that contains a credential or a local path is not exported.

`-replay` runs the bundle in any checkout and prints the expected and actual mismatch. It exits with an error unless step, action, tick, hash and failure match. A bundle from another playtest version, edited after export or with an input that no longer matches its hash is rejected.
