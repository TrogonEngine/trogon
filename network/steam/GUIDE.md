# Steam

Import `github.com/trogonengine/trogon/network/steam` to connect a game to Steam. The package is optional. A game that does not import it has no Steam code, and a game that does still runs without Steam.

**This package has not been tested against Steam.** Its tests use a small stand-in for the library, and the functions, structs and version names were compared with the headers of Steamworks SDK 1.64. Go through [the test by hand](#test-with-steam) with your own app before you release.

It works on Linux and Windows on x86-64. On Windows it has only been compiled. On other systems `Open` returns `steam.ErrUnavailable`.

## Start

The library belongs to Valve and is not part of the engine. Get the [Steamworks SDK](https://partner.steamgames.com/) with your partner account. Keep its files out of your repository.

```go
client, err := steam.Open(steam.Config{App: 480}) // your app ID
if errors.Is(err, steam.ErrRestart) {
	return // Steam starts the game again
}
if err != nil {
	slog.Info("no Steam", "error", err)
}
app := core.NewApp(
	steam.NewPlugin(client),
	// the rest of the game
)
```

- Call `Open` before the window is made, so that the overlay can attach to it.
- `Open` always returns a client. Without Steam its methods return zero values or `steam.ErrUnavailable`, so the game needs no second path. `Available()` tells whether to show the menu entries.
- `Config.Restart` starts the game through Steam if the player opened the program directly. Set it only in the build for the store.
- The library is loaded from beside the program: `libsteam_api.so` or `steam_api64.dll`. `Config.Library` names another path.

For development, start Steam, sign in, and put a file `steam_appid.txt` with the app ID into the working directory. Never ship this file: with it the game does not check that it was started through Steam. [The packaging tool](../../packaging/README.md#upload-a-game-to-steam) refuses it.

The plugin takes Steam's callbacks once a frame. Read them as events:

```go
for e, ok := client.Next(); ok; e, ok = client.Next() {
	switch e := e.(type) {
	case steam.OverlayChanged:
		paused = e.Active
	case steam.LobbyJoinRequested:
		join(e.Lobby)
	}
}
```

One thread of the package's own makes all calls to Steam, so every method can be called from any goroutine. Methods with a context wait for an answer from Steam's servers. Run those beside the frame loop, for example in a group from `App.NewTaskGroup`, and give them a timeout. If the timeout ends `CreateLobby`, a lobby that Steam makes later is left at once.

## What there is

| Part | Start with |
| --- | --- |
| Player and ownership | `ID`, `Name`, `Owned`, `Borrowed`, `Language`, `LaunchCommand` |
| Achievements and statistics | `Achievements`, `Stat`, `SetStat`, `StoreStats` |
| Cloud saves | `Cloud` |
| Friends, rich presence, invitations | `Friends`, `Picture`, `SetPresence`, `Invite` |
| Lobbies | `CreateLobby`, `FindLobbies`, `JoinLobby`, `SetLobbyData` |
| Network | `Transport`, `Address` |
| Overlay | `OpenOverlay`, `OpenInvite`, `OpenStore` |
| Controllers | `OpenInput` |
| Workshop | `Items`, `FindItems`, `Publish` and the package `network/steam/workshop` |
| DLC | `DLC`, `HasDLC`, `InstallDLC` |
| Leaderboards | `Leaderboard`, `Submit`, `Top`, `Around` |
| Screenshots | `AddScreenshot`, `HookScreenshots` |
| Keyboard and Steam Deck | `ShowKeyboard`, `EnterText`, `OnSteamDeck` |
| Tickets and game servers | `AuthTicket`, `CheckTicket`, `OpenServer` |

### Achievements and cloud saves

Pass both to [the online plugin](../../foundation/core/online/README.md).

```go
cfg := online.Config{Achievements: defs}
if client.Available() {
	cfg.Cloud = client.Cloud()
	cfg.Service = client.Achievements(map[string]steam.AchievementName{
		"first-boat": {Achievement: "ACH_FIRST_BOAT"},
		"crabs":      {Achievement: "ACH_CRABS", Stat: "crabs"},
	})
}
```

Create the achievements in the app's settings, with the names in the map. `Stat` names a statistic of the type INT that keeps the progress. An achievement that is not in the map stays on the computer until a version of the game maps it. A name that the settings lack, such as one not published yet, holds up only its own achievement: the others reach Steam, and `Status` shows the error.

Switch on Steam Cloud in the app's settings with enough space and files. The saves are in `saves/`, one file for each slot. Do not add an Auto-Cloud rule for the save folder of the game as well. A save can have up to 100 MiB.

### Play over Steam

`Transport` carries [netcode](../../docs/guides/multiplayer.md) between Steam users. Steam finds a way through their routers and hides their addresses. The connection is still encrypted by netcode, so the guest needs the host's public key and the invitation secret. Pass both on through the lobby.

```go
transport, err := client.Transport(steam.TransportConfig{
	Accept: func(id steam.ID) bool { return slices.Contains(client.LobbyMembers(lobby), id) },
})
endpoint, err := netcode.NewEndpoint(transport, config)
// The host tells the others its key.
client.SetLobbyData(lobby, "key", endpoint.PublicKey().String())
// A guest reads the key and dials the owner of the lobby.
endpoint.Dial(now, steam.Address(client.LobbyOwner(lobby)), hostKey)
```

Anybody who finds a public lobby can read its data. Send the secret in a lobby message, which only members get, or decide in `Authorize` and `Accept` who may join. `steam.AddressID(peer.Addr())` gives the Steam ID of a peer.

### Controllers

Name the actions of your Steam Input settings.

```go
input, err := client.OpenInput(steam.InputConfig{Buttons: []string{"jump"}, Sticks: []string{"move"}})
input.UseSet(0, "walk") // for all controllers
for _, c := range input.Controllers() {
	x, y := c.Stick("move")
	jump := c.Pressed("jump")
}
```

`Prompts` returns the names and pictures of the buttons that the player has chosen. Do not read the same controller with the engine's own gamepads too, or each press counts twice: open the window with `NoGamepads: true`.

### Workshop

An item is a mod folder with a `mod.json`. Install the player's items before the game opens its mods, with the same options:

```go
if err := workshop.Sync(client, options); err != nil {
	slog.Warn("Workshop", "error", err) // the other items are there
}
mods, err := manager.Open(options)
```

`Sync` copies items into the folder of the mods, updates them and removes them when the player unsubscribes. It leaves all other mods alone. An item stays off if the player has disabled it in the manager or appended `.disabled` to its folder. The manager checks each item like any other mod. `Publish` uploads a folder. Other people can see the item, so ask the player first.

### Game servers

`OpenServer` works without a Steam client. A process has a client or a server, not both. Read the token of the server's account from the environment or a file outside the repository. The package does not log it.

A player calls `AuthTicket` and sends `Ticket.Data` over the encrypted connection. The server passes it to `CheckTicket` with the ID from `AddressID`, and lets the player in after a `PlayerChecked` event without an `Err`. Call `EndTicket` when the player leaves.

## Release

[The packaging tool](../../packaging/README.md#upload-a-game-to-steam) puts the library from your SDK beside the program and writes the upload script.

## Test

```sh
CGO_ENABLED=0 go test ./network/steam/...
```

The tests build the stand-in with a C compiler on Linux and skip without one. They never contact Steam. To compare with the headers of an SDK, name its `sdk` directory:

```sh
TROGON_STEAM_SDK=/path/to/sdk go test -count=1 -run SDK ./network/steam/internal/steamlib
```

This reads the headers and the symbol table and compiles a small program that prints struct layouts, for Linux and with the packing of Windows. It does not load the library. Run it for each new SDK. The package needs an SDK that has all functions in [calls.go](internal/steamlib/calls.go), and `Open` names the ones that are missing.

### Test with Steam

These need an account, a running client and two people or two computers.

1. Put the library beside the program and `steam_appid.txt` into the working directory. Start the game. `client.Err()` is nil, and Steam shows the game as running.
2. Open the overlay with Shift+Tab. The game gets `OverlayChanged` twice. Try it with each graphics backend you ship.
3. Unlock an achievement and send a score. Look at both in the client. `ResetStats(true)` takes the achievement back.
4. Save, quit, start on a second computer and sync. Then switch off the network and save again.
5. Create a lobby, invite a friend and play over `Transport`. Try it from two networks.
6. Publish an item with `VisiblePrivate`, subscribe to it and call `workshop.Sync`.
7. Connect a controller, change its buttons in Steam and check `Prompts`.
8. Start a server with a token, and join it with a ticket from another computer.
9. Upload to a private branch and start the game from the library, on Linux, on Windows and on a Steam Deck.
