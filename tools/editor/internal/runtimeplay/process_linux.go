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
	// statm uses batched counters. Read the aggregate of the process
	// mappings on demand and omit RSS if the kernel cannot provide it.
	data, err := os.ReadFile("/proc/self/smaps_rollup")
	if err != nil {
		return 0
	}
	return rollupRSS(string(data))
}

func rollupRSS(data string) uint64 {
	for line := range strings.Lines(data) {
		if rest, ok := strings.CutPrefix(line, "Rss:"); ok {
			fields := strings.Fields(rest)
			if len(fields) != 2 || fields[1] != "kB" {
				return 0
			}
			kb, err := strconv.ParseUint(fields[0], 10, 54)
			if err != nil {
				return 0
			}
			return kb * 1024
		}
	}
	return 0
}

// ProcessCPU returns elapsed user and kernel CPU time or -1 when unavailable.
func ProcessCPU() time.Duration {
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil {
		return -1
	}
	return time.Duration(u.Utime.Nano() + u.Stime.Nano())
}
