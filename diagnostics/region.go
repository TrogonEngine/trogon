package diagnostics

import (
	"context"
	"runtime/trace"
)

// regionStack holds the open runtime/trace regions of the frame: at most a
// half and one of its stages. A region opened in one system is closed in
// another, so it cannot live on a stack frame. While nothing is tracing,
// push and pop only test a flag; this is what keeps the regions free when
// tracing is off.
type regionStack struct {
	r  [2]trace.Region
	on [2]bool // r[i] was started while tracing
	n  int
}

// push opens a region named name, nested in the open ones.
func (s *regionStack) push(name string) {
	if s.n == len(s.r) {
		return // unbalanced after a panic in a system; drop
	}
	i := s.n
	s.n++
	s.on[i] = false
	if trace.IsEnabled() {
		// StartRegion returns a pointer; copying the value lets the region
		// outlive this call. It costs one small allocation per region, and
		// only while a trace is recording.
		s.r[i] = *trace.StartRegion(context.Background(), name)
		s.on[i] = true
	}
}

// pop closes the innermost open region.
func (s *regionStack) pop() {
	if s.n == 0 {
		return
	}
	s.n--
	if s.on[s.n] {
		s.on[s.n] = false
		s.r[s.n].End()
	}
}
