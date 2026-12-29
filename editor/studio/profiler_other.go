//go:build !linux

package studio

import "time"

// The Go heap and renderer metrics remain available without OS counters.
func studioProcessUsage() (uint64, time.Duration) { return 0, -1 }
