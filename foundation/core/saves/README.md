# Saved games

Import `github.com/trogonengine/trogon/foundation/core/saves`. A game has as many slots as it likes. Each holds the game's own bytes, a name, the play time, the date and a small picture. The [example](example_test.go) saves and loads one.

1. Pass `saves.NewPlugin(saves.Config{App: "my-game", Schema: 1})` to the app. `App` names the player's folder and must stay the same in every release.
2. Between ticks, encode what the game needs to continue. In `Plugin.Do` call `Store.Save` with these bytes. The disk works beside the frame loop, and the second function gets the result in a later frame.
3. For a menu, call `Store.List` in `Plugin.Do`. It reads names and pictures but no payloads.
4. Call `Store.Load` when the player picks a save.

Use `saves.Autosave` for the game's own saves and `saves.Manual(1)`, `saves.Manual(2)` and so on for the player's. Other slot names may have up to 48 of a-z, 0-9 and `-`.

`Meta.Picture` takes an `image.Image` that the game supplies. It is scaled down to fit 320 by 180 pixels.

## Where the files are

| System | Folder |
| --- | --- |
| Linux | `$XDG_DATA_HOME/my-game/saves`, usually `~/.local/share/my-game/saves` |
| Windows | `Saved Games\my-game` in the user's folder |
| macOS | `~/Library/Application Support/my-game/Saves` |

Set `Config.Dir` to use another folder, for example `t.TempDir()` in a test. One process at a time can open a folder. A second copy of the game gets an error that wraps `core.ErrInstanceLocked`. Browsers have no such folder, so the store does not open there.

## When something goes wrong

A save is written to a temporary file, synced to the disk and then renamed. The save it replaces becomes the slot's backup first. After a crash, a power failure or on a full disk the slot still holds a good save. Saves asked for before the player quits are written before the app ends.

| Error from `Load` | What to do |
| --- | --- |
| `ErrMissing` | The slot is empty. |
| `*DamagedError`, wraps `ErrDamaged` | If `Backup` is set, show its date and offer `Store.LoadBackup`. The next save to the slot does not replace this backup with the damaged file. |
| `ErrNewer` | Ask the player to update the game. `Save` refuses to replace such a save. `Delete` makes room. |

A listing finds most damage by itself and sets `Info.Err` and `Info.Backup`. Only `Load` checks the payload.

Raise `Config.Schema` when the payload changes. Older saves still load. Check `Save.Schema` and convert them, or tell the player.

The checksum finds accidents. It does not stop a player from editing a save, so check the payload like any other file.

[Cloud saves and achievements](../online/README.md) build on this package.
