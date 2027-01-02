//go:build !linux

package runtimeplay

import "time"

// The Go heap and renderer metrics remain available without OS counters.
func processRSS() uint64        { return 0 }
func ProcessCPU() time.Duration { return -1 }
