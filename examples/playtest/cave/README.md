# Cave: a level that plays itself

A small platform level, seen from the side, for the [Explorer](../../../testing/playtest/explore.go). `Broken` has a hole in the floor, a pit too deep to climb out of and a treasure room without a door. `Mended` has none of these faults.

Run this command from the repository root.

```sh
GOWORK=off go test -v -run Example ./examples/playtest/cave
```

The explorer finds the three faults without any hint about them. It only knows the [inputs, the height below the level and the areas](cave.go) that a player should reach. The [tests](cave_test.go) try other seeds, play without snapshots, compare the coverage with random play and check that the mended level has no findings.

[testdata/findings](testdata/findings) holds the three findings as regression tests. They fail on the broken level and pass on the mended one. After a change to the game or the broken level, write them again:

```sh
GOWORK=off go test ./examples/playtest/cave -run TestKeptFindings -keep
```
