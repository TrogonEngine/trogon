package renderflags

import (
	"flag"
	"fmt"
	"strconv"
)

// MaxVRAMMiB is the largest budget -vram-mib accepts: 1 TiB.
const MaxVRAMMiB = 1 << 20

// VRAMBudget binds -vram-mib, the renderer's VRAM budget in MiB, and stores
// it in bytes as render.Config.VRAMBudget takes it. Zero, the default, uses
// the device limit. A budget above MaxVRAMMiB fails at parse time, before
// the shift to bytes can overflow.
func VRAMBudget(fs *flag.FlagSet, budget *uint64) {
	fs.Func("vram-mib", "VRAM budget in MiB (zero uses the device limit)", func(value string) error {
		mib, err := strconv.ParseUint(value, 0, 64)
		if err != nil {
			return fmt.Errorf("invalid VRAM budget %q: not a whole number of MiB", value)
		}
		if mib > MaxVRAMMiB {
			return fmt.Errorf("invalid VRAM budget %d MiB: at most %d", mib, MaxVRAMMiB)
		}
		*budget = mib << 20
		return nil
	})
}

// NoOcclusion binds -no-occlusion, render.Config.NoOcclusionCulling.
func NoOcclusion(fs *flag.FlagSet, off *bool) {
	fs.BoolVar(off, "no-occlusion", *off, "turn off occlusion culling (frustum and cone culling stay)")
}
