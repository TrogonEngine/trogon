# Cloud saves and achievements

Import `github.com/trogonengine/trogon/core/online`. Both parts are optional, and the game always works without a connection. This package has no code for a real store such as Steam. It has the interfaces to write one and `Local`, a service in a folder that needs no network.

```go
service, err := online.OpenLocal(dir, "player") // for development and tests
if err != nil {
	return err
}
defer service.Close()
defs, err := online.ParseDefinitions(achievementsJSON)
if err != nil {
	return err
}
app := core.NewApp(
	saves.NewPlugin(saves.Config{App: "my-game", Schema: 1}),
	online.NewPlugin(online.Config{Cloud: service, Service: service, Achievements: defs}),
	// the rest of the game
)
```

Get the plugin with `app.MustResource[*online.Plugin]()`. All its network and disk work runs beside the frame loop. `Status()` tells the menu whether the service is off, ready, working, offline or failed. While offline, let the player go on and show a small note.

## Sync saves

Call `Plugin.Sync` when the game starts, before the player picks a save, and again after saving. It returns a function that cancels it. The report names the slots by what happened.

| Report | Meaning |
| --- | --- |
| `Uploaded`, `Downloaded` | One side had changed and the other now has the same save. The save that a download replaces becomes the slot's backup. |
| `Conflicts` | Both sides changed, or one is damaged. Nothing was touched. |
| `Deleted` | Deleted in the cloud after `Syncer.Delete` here. |
| `Gone` | Deleted in the cloud by another computer. The save stays here and is uploaded only once it changes. |
| `Failed` | An error for one slot, for example a save of a newer version of the game. The next sync tries again. |

For a conflict show both saves with their picture, date and play time from `Conflict.Local` and `Conflict.Cloud`. Then answer in `Plugin.Do`.

```go
plugin.Do(func(ctx context.Context, s *online.Syncer) error {
	return s.KeepBoth(ctx, conflict, saves.Manual(4)) // an empty slot
	// or s.KeepLocal(ctx, conflict), or s.KeepCloud(conflict)
}, done)
```

After `KeepLocal` or `KeepCloud` the other save is the slot's backup. If the cloud has changed again meanwhile, the answer fails with `saves.ErrChanged` and the next sync asks anew. Without an answer, both saves stay and each sync asks again.

Delete with `Syncer.Delete`. It works offline. After a plain `Store.Delete` the save comes back from the cloud.

A sync that is cancelled or loses its connection leaves whole saves on both sides. The next one goes on. Quitting cancels a running sync, so a save made just before is uploaded at the next start.

If several people use one computer account, give each one a folder with `saves.Config.Dir`. Otherwise the saves of one are uploaded for the next who signs in.

## Achievements

Definitions are data.

```json
[
  {"id": "first-boat", "name": "First boat"},
  {"id": "crabs", "name": "Crab friend", "description": "Greet 10 crabs", "goal": 10, "hidden": true}
]
```

`Plugin.Achievements()` returns the player's progress over all saves of the game.

- `Unlock("first-boat")` unlocks one. Doing it twice does no harm.
- `Reach("crabs", n)` raises the progress to a total. `Add("crabs", 1)` counts up. In a game that simulates ticks again, such as an online game with rollback, use `Reach`.
- Call `Next` each frame and show a message for each achievement it returns. It returns each one once.
- `All` lists them for a menu. Leave out the names of `Hidden` ones that are not unlocked.

Simulation code may report progress but must not read it, because it differs between players.

Progress is written to the `achievements` folder beside the saves within a few seconds and when the game ends. It is sent at once and then at most once a minute. Offline it waits, also over a restart. What the player reached on another computer arrives without a message.

## Connect a store

Write a package of its own that implements `SaveCloud`, `AchievementService` or both with the store's library, and pass it to `online.NewPlugin` in the build for that store.

- Calls may block, but must return soon after their context ends. Set network timeouts.
- Wrap `online.ErrOffline` when there is no connection.
- `Upload` gets the revision of the save. Keep it with the file and return it from `List`. A store that has only files can put it into the file name.
- `Upload` and `Delete` must fail with `saves.ErrChanged` if the cloud's revision is not the expected one. A store that cannot check and write in one step should at least check just before writing. Two computers syncing in the same moment can then lose a save.
- `Report` gets totals, never differences. A store that only knows locked and unlocked sends those with `Unlocked` set.

Run the tests in [online_test.go](online_test.go) with the new service in place of `Local`.
