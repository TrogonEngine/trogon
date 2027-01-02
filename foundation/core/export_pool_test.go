package core

// BusyForTest reports whether a loop currently owns the pool's workers. A
// loop that runs inline never sets it, so a chunk function can tell which
// mode it is running in.
func (p *Pool) BusyForTest() bool { return p.busy.Load() }

// DefaultWorkersFor exposes the pool size for a number of processors.
var DefaultWorkersFor = defaultWorkers
