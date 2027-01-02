# Guard

A guard patrols a room. It hears a stone fall next door, goes to look, sees the player on its way back, chases, loses them, searches where it saw them last and returns to its rounds.

```sh
CGO_ENABLED=0 go run ./examples/guard
```

```text
  0.0 s  patrol       at (3.0, 3.0)
  5.0 s  investigate  at (8.8, 3.0)
 12.8 s  patrol       at (14.0, 10.7)
 14.9 s  chase        at (13.6, 7.6)
 20.3 s  search       at (22.7, 14.6)
 27.2 s  patrol       at (23.0, 26.2)
```

Add `-board` to print what the guard knows at each change. The player follows a script and no window opens.

- [guard.json](guard.json) is the behaviour tree. Change a speed or a branch and run again.
- [simulation.go](simulation.go) builds the walls, steps the senses, trees and bodies, and saves and loads them.
- [simulation_test.go](simulation_test.go) checks the story, compares the hash of every tick with and without saves in between, and measures 1,000 guards.

Read the [guide](../../simulation/ai/GUIDE.md) first.
