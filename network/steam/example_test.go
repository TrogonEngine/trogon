package steam_test

import (
	"errors"
	"log/slog"
	"os"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/online"
	"github.com/trogonengine/trogon/foundation/core/saves"
	"github.com/trogonengine/trogon/network/steam"
)

// The start of a game that also runs without Steam.
func Example() {
	client, err := steam.Open(steam.Config{App: 480})
	if errors.Is(err, steam.ErrRestart) {
		os.Exit(0)
	}
	if err != nil {
		slog.Info("no Steam", "error", err)
	}
	cfg := online.Config{Achievements: []online.Definition{{ID: "first-win"}, {ID: "crabs-100"}}}
	if client.Available() {
		cfg.Cloud = client.Cloud()
		cfg.Service = client.Achievements(map[string]steam.AchievementName{
			"first-win": {Achievement: "ACH_FIRST_WIN"},
			"crabs-100": {Achievement: "ACH_CRABS", Stat: "crabs"},
		})
	}
	app := core.NewApp(steam.NewPlugin(client), saves.NewPlugin(saves.Config{Dir: "saves"}), online.NewPlugin(cfg))
	// Each frame:
	for e, ok := client.Next(); ok; e, ok = client.Next() {
		switch e := e.(type) {
		case steam.OverlayChanged:
			// Pause while e.Active.
		case steam.LobbyJoinRequested:
			_ = e.Lobby // Join it.
		}
	}
	_ = app
}
