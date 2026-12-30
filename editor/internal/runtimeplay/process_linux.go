package runtimeplay

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// RSS includes native allocations and shared pages of the current process.
func processRSS() uint64 {
	var rss uint64
	if data, err := os.ReadFile("/proc/self/statm"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) > 1 {
			pages, _ := strconv.ParseUint(fields[1], 10, 64)
			rss = pages * uint64(os.Getpagesize())
		}
	}
	return rss
}

// ProcessCPU returns elapsed user and kernel CPU time or -1 when unavailable.
func ProcessCPU() time.Duration {
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil {
		return -1
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}
