package textfx

import (
	"runtime"
	"sync"
	"sync/atomic"
)

// parallel calls do for parts of 0 to n, of about grain each, from several
// goroutines, and waits for all of them.
func parallel(n, grain int, do func(from, to int)) {
	grain = max(grain, 1)
	workers := min(runtime.GOMAXPROCS(0), (n+grain-1)/grain)
	if workers <= 1 {
		if n > 0 {
			do(0, n)
		}
		return
	}
	var next atomic.Int64
	work := func() {
		for {
			to := int(next.Add(int64(grain)))
			from := to - grain
			if from >= n {
				return
			}
			do(from, min(to, n))
		}
	}
	var wg sync.WaitGroup
	for range workers - 1 {
		wg.Go(work)
	}
	work()
	wg.Wait()
}

// rowGrain returns how many rows of a width are worth a goroutine.
func rowGrain(w int) int { return max(4, 4096/max(w, 1)) }
