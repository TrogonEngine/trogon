// Package procmem reads Linux process memory counters from procfs.
package procmem

import (
	"bytes"
	"os"
	"strconv"
)

// Read returns resident and high-water bytes from an open /proc/<pid>/status.
// An open descriptor stays tied to the child even after PID reuse. An exited
// process has no counters. The caller supplies reusable scratch space; a
// status longer than it (a long Groups: line comes before the counters) is
// read in pieces, and a line longer than it is skipped.
func Read(f *os.File, buf []byte) (rss, peak int64, ok bool) {
	if len(buf) == 0 {
		return 0, 0, false
	}
	var haveRSS, havePeak bool
	var off int64
	kept := 0     // bytes of an unfinished line carried to the start of buf
	skip := false // the read starts inside a line longer than buf
	for {
		n, err := f.ReadAt(buf[kept:], off)
		off += int64(n)
		data := buf[:kept+n]
		// The file ends here unless this read filled the space it was given.
		end := err != nil || kept+n < len(buf)
		if skip {
			i := bytes.IndexByte(data, '\n')
			if i < 0 {
				if end {
					return 0, 0, false
				}
				continue
			}
			data, skip = data[i+1:], false
		}
		whole := data
		if !end {
			last := bytes.LastIndexByte(data, '\n')
			if last < 0 {
				if len(data) < len(buf) {
					// What is left after a skipped line: read on.
					kept = copy(buf, data)
					continue
				}
				// The line fills buf: drop it and skip to its end.
				kept, skip = 0, true
				continue
			}
			whole = data[:last+1]
		}
		for line := range bytes.Lines(whole) {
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
		if end {
			return 0, 0, false
		}
		kept = copy(buf, data[len(whole):])
	}
}
