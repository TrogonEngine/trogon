package runtimeplay

import (
	"flag"
	"time"

	"github.com/trogonengine/trogon/diagnostics"
)

// ProfileFlags are shared by the game executable and the Studio host.
func ProfileFlags(fs *flag.FlagSet, cfg *diagnostics.Config) {
	fs.StringVar(&cfg.ProfileDir, "profile-dir", "", "save local Go CPU and heap profiles in a new folder inside this directory")
	fs.DurationVar(&cfg.ProfileFor, "profile-for", 10*time.Second, "duration of the startup CPU recording with -profile-dir")
	fs.BoolVar(&cfg.ExactAllocs, "exact-allocs", false, "count process allocations at frame boundaries (briefly pauses the Go runtime)")
}
