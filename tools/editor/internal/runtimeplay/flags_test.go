package runtimeplay

import (
	"flag"
	"testing"

	"github.com/trogonengine/trogon/foundation/diagnostics"
)

func TestProfileAllocationMode(t *testing.T) {
	for _, tc := range []struct {
		args           []string
		exact, request bool
	}{
		{nil, true, false},
		{[]string{"-profile-dir=profiles"}, true, false},
		{[]string{"-exact-allocs"}, true, true},
		{[]string{"-exact-allocs=false"}, false, false},
	} {
		fs := flag.NewFlagSet("test", flag.ContinueOnError)
		var cfg diagnostics.Config
		ProfileFlags(fs, &cfg)
		if err := fs.Parse(tc.args); err != nil {
			t.Fatal(err)
		}
		if cfg.ExactAllocs != tc.exact || RequestedExactAllocs(fs) != tc.request {
			t.Fatal(tc.args)
		}
	}
}
