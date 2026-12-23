package renderflags

import (
	"flag"
	"io"
	"strings"
	"testing"
)

func TestVRAMBudget(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want uint64
		err  string
	}{
		{nil, 0, ""},
		{[]string{"-vram-mib=0"}, 0, ""},
		{[]string{"-vram-mib=256"}, 256 << 20, ""},
		{[]string{"-vram-mib", "1048576"}, 1 << 40, ""},
		{[]string{"-vram-mib=1048577"}, 0, "at most 1048576"},
		// Past 2^44 MiB the shift to bytes would wrap round to a small budget.
		{[]string{"-vram-mib=17592186044417"}, 0, "at most 1048576"},
		{[]string{"-vram-mib=-1"}, 0, "not a whole number"},
		{[]string{"-vram-mib=lots"}, 0, "not a whole number"},
	} {
		fs := flag.NewFlagSet("test", flag.ContinueOnError)
		fs.SetOutput(io.Discard)
		var budget uint64
		VRAMBudget(fs, &budget)
		err := fs.Parse(tc.args)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%v: error %v, want %q", tc.args, err, tc.err)
			}
			continue
		}
		if err != nil || budget != tc.want {
			t.Errorf("%v: budget %d, error %v; want %d", tc.args, budget, err, tc.want)
		}
	}
}

func TestNoOcclusion(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{nil, false},
		{[]string{"-no-occlusion"}, true},
		{[]string{"-no-occlusion=false"}, false},
	} {
		fs := flag.NewFlagSet("test", flag.ContinueOnError)
		var off bool
		NoOcclusion(fs, &off)
		if err := fs.Parse(tc.args); err != nil || off != tc.want {
			t.Errorf("%v: %v, error %v", tc.args, off, err)
		}
	}
}
