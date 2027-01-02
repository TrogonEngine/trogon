package window

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// frameAffinity is immutable after startup. The two frame halves can run
// on different OS threads with different allowed CPU masks.
type frameAffinity struct {
	cores *unix.CPUSet
}

func newFrameAffinity() frameAffinity {
	if os.Getenv("TROGON_PCORES") != "1" {
		return frameAffinity{}
	}
	// The Linux hybrid PMU names the performance CPUs explicitly.
	// Never guess their identities from numbering or clock speed.
	list, err := os.ReadFile("/sys/devices/cpu_core/cpus")
	if err != nil {
		return frameAffinity{}
	}
	return frameAffinity{cores: performanceCPUs(string(list))}
}

func performanceCPUs(list string) *unix.CPUSet {
	const maxCPU = 1023 // largest index representable by unix.CPUSet
	var cpus unix.CPUSet
	for part := range strings.SplitSeq(strings.TrimSpace(list), ",") {
		start, end, interval := strings.Cut(part, "-")
		first, err := strconv.Atoi(start)
		if err != nil || first < 0 || first > maxCPU {
			return nil
		}
		last := first
		if interval {
			last, err = strconv.Atoi(end)
			if err != nil || last < first || last > maxCPU {
				return nil
			}
		}
		for id := first; id <= last; id++ {
			cpus.Set(id)
		}
	}
	return &cpus
}

// run narrows only the calling thread's affinity, only for frame work.
// Keep it locked through restoration, including on error or panic.
func (a frameAffinity) run(work func() error) (err error) {
	if a.cores == nil {
		return work()
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var saved, frame unix.CPUSet
	if unix.SchedGetaffinity(0, &saved) != nil {
		return work()
	}
	for i, allowed := range saved {
		frame[i] = allowed & a.cores[i]
	}
	if frame == saved || frame.Count() == 0 || unix.SchedSetaffinity(0, &frame) != nil {
		return work()
	}
	defer func() {
		if restore := unix.SchedSetaffinity(0, &saved); restore != nil {
			err = errors.Join(err, fmt.Errorf("restore frame thread CPU affinity: %w", restore))
		}
	}()
	return work()
}
