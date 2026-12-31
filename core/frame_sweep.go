//go:build trogonruntime

package core

import (
	"runtime"
	"sync/atomic"
	"time"
)

var sweptSpans, freedPages atomic.Uint64

// FrameSweepStats reports process totals for work done during frame slack.
func FrameSweepStats() (spans, pages uint64) {
	return sweptSpans.Load(), freedPages.Load()
}

func (*App) sweepFrameSlack(target, spare time.Duration) {
	if target <= 0 || spare < 400*time.Microsecond {
		return
	}
	n, p := runtime.TrogonSweepIdle(int64(min(spare/8, target/32)))
	if n != 0 {
		sweptSpans.Add(uint64(n))
		freedPages.Add(p)
	}
}
