//go:build trogonruntime

// Package allocs measures heap requests made by the calling goroutine.
package allocs

import "runtime"

const Enabled = true

type Snapshot struct{ objects, bytes uint64 }

func Read() Snapshot {
	n, b := runtime.TrogonAllocations()
	return Snapshot{n, b}
}

// Since returns the cumulative difference on the calling goroutine.
func (s Snapshot) Since(start Snapshot) (objects, bytes uint64) {
	return s.objects - start.objects, s.bytes - start.bytes
}

func (s *Snapshot) AddSince(start Snapshot) {
	n, b := Read().Since(start)
	s.objects += n
	s.bytes += b
}
