// Package procmem reads Linux process memory counters from procfs.
package procmem

import (
	"bytes"
	"os"
	"strconv"
)

// Read returns resident and high-water bytes from an open /proc/<pid>/status.
// An open descriptor stays tied to the child even after PID reuse. An exited
// process has no counters. The caller supplies reusable scratch space.
func Read(f *os.File, buf []byte) (rss, peak int64, ok bool) {
	n, _ := f.ReadAt(buf, 0)
	var haveRSS, havePeak bool
	for line := range bytes.Lines(buf[:n]) {
		current := bytes.HasPrefix(line, []byte("VmRSS:"))
		if !current && !bytes.HasPrefix(line, []byte("VmHWM:")) {
			continue
		}
		fields := bytes.Fields(line)
		if len(fields) != 3 || !bytes.Equal(fields[2], []byte("kB")) {
			return 0, 0, false
		}
		v, err := strconv.ParseUint(string(fields[1]), 10, 53)
		if err != nil {
			return 0, 0, false
		}
		if current {
			rss, haveRSS = int64(v)<<10, true
		} else {
			peak, havePeak = int64(v)<<10, true
		}
		if haveRSS && havePeak {
			return rss, max(rss, peak), true
		}
	}
	return 0, 0, false
}
