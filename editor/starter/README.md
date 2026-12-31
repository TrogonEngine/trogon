# Standalone game checkpoints

Games launched with `starter.Main` can save the latest explicit `play.mark` and start a new process from it. By default the starter reads and writes no checkpoint files. Studio Play uses its own preview session.

Build the game with `-tags agentapi` for recording. Choose a new file in a private directory and attach a [play client](../../agents/GETTING_STARTED.md). For example, run these commands from a generated project.

```sh
saves=$(mktemp -d)
go run -tags agentapi ./game -agent "$saves/session" -checkpoint-out "$saves/walk.mark"
```

After entering gameplay, close menus and call `play.mark`. The game validates and atomically replaces the file on each successful mark. A failed save returns a conflict to the client and leaves the previous mark available. The temporary checkpoints for `play.try` stay in memory. Quitting the game does not save automatically.

After exiting, resume with the same game, project and scene files.

```sh
go run ./game -checkpoint-in "$saves/walk.mark"
```

To continue recording, supply both flags with the same path.

```sh
go run -tags agentapi ./game -agent "$saves/session" \
    -checkpoint-in "$saves/walk.mark" -checkpoint-out "$saves/walk.mark"
```

Use one writer per file. The starter checks for an existing destination before replacement and refuses to replace a file it did not load or write, or one it detects has changed externally. Mark IDs and the richer `play.back` history belong to the current process. The agent cannot choose a file path.

## What survives

The starter saves the scene identity, world seed, tick, first-person camera pitch, spawn counter and entity fields covered by `core.SnapshotPersist`. It restores into a fresh world and skips the startup menu. It rejects damaged data, changed scene bytes, a different scene GUID or tick rate, incompatible component schemas and files over 32 MiB. The checksum detects accidental corruption. Use trusted local files only.

A mark requires one active game world, closed menus and no bound scripts with private state. Held inputs, pending events, UI state, physics caches and private plugin state do not survive a restart. Referenced assets and code are outside the scene checksum. Keep those versions consistent and expect fresh simulation after loading. Games with a custom `agent.Playable` supply their own `SaveMark` hook for persistence.
