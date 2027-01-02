//go:build !trogonruntime

package core

import "time"

func (*App) sweepFrameSlack(target, spare time.Duration) {}

// FrameSweepStats reports zero when the optional sweeper is absent.
func FrameSweepStats() (spans, pages uint64) { return 0, 0 }
