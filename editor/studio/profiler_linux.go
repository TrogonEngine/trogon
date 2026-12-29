package studio

import (
	"os"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// RSS includes native allocations and shared pages of the Studio process.
func studioProcessUsage() (uint64, time.Duration) {
	var rss uint64
	if data, err := os.ReadFile("/proc/self/statm"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) > 1 {
			pages, _ := strconv.ParseUint(fields[1], 10, 64)
			rss = pages * uint64(os.Getpagesize())
		}
	}
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil {
		return rss, -1
	}
	return rss, time.Duration(u.Utime.Nano() + u.Stime.Nano())
}
