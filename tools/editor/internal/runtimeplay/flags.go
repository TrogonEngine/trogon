package runtimeplay

import (
	"flag"
	"time"

	"github.com/trogonengine/trogon/foundation/diagnostics"
)

// ProfileFlags are shared by the game executable and the Studio host.
func ProfileFlags(fs *flag.FlagSet, cfg *diagnostics.Config) {
	fs.StringVar(&cfg.ProfileDir, "profile-dir", "", "save local Go CPU and heap profiles in a new folder inside this directory")
	fs.DurationVar(&cfg.ProfileFor, "profile-for", 10*time.Second, "duration of the startup CPU recording with -profile-dir")
	fs.BoolVar(&cfg.ExactAllocs, "exact-allocs", true, "when profiling, count process allocations at frame boundaries (briefly pauses the Go runtime)")
}

// RequestedExactAllocs distinguishes an explicit request to start diagnosis
// from the default mode of an already-enabled profiler.
func RequestedExactAllocs(fs *flag.FlagSet) bool {
	requested := false
	fs.Visit(func(f *flag.Flag) {
		if f.Name == "exact-allocs" {
			requested = f.Value.String() == "true"
		}
	})
	return requested
}
