package geometrypages

import (
	"sync"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
)

type decodedPage struct {
	index   int
	mesh    *gfx.MeshData
	err     error
	elapsed time.Duration
}

// Only running jobs and their results occupy slots. Rebuild the queue from
// the latest projected errors every frame so obsolete work never starts.
type decodeQueue struct {
	load           func(int) (*gfx.MeshData, error)
	results        chan decodedPage
	workers        sync.WaitGroup
	active         map[int]bool
	ready          map[int]decodedPage
	width, maximum int
}

func newDecodeQueue(limit, maximum int, load func(int) (*gfx.MeshData, error)) *decodeQueue {
	return &decodeQueue{load: load, results: make(chan decodedPage, limit), active: make(map[int]bool), ready: make(map[int]decodedPage), width: 1, maximum: min(limit, max(1, maximum))}
}

// Use latency to limit contention. Probe one extra lane per fast batch,
// back off on a slow batch and ignore stale completions for adaptation.
func (q *decodeQueue) adapt(latency time.Duration) {
	switch {
	case latency > 16*time.Millisecond:
		q.width = max(1, q.width/2)
	case latency > 0 && latency < 4*time.Millisecond:
		q.width = min(q.maximum, q.width+1)
	}
}

func (q *decodeQueue) plan(s *Stream, st *Stats) {
	var latency time.Duration
	for len(q.results) > 0 {
		v := <-q.results
		q.ready[v.index] = v
		if s.nodes[v.index].used == s.frame && v.err == nil {
			latency = max(latency, v.elapsed)
		}
	}
	q.adapt(latency)
	for i := range q.ready {
		if s.nodes[i].used != s.frame {
			delete(q.ready, i)
			delete(q.active, i)
			st.DiscardedReads++
		}
	}
	st.ReadLanes = q.width
	for _, i := range s.want {
		if len(q.active) == cap(q.results) || len(q.active)-len(q.ready) >= q.width {
			break
		}
		if s.nodes[i].mesh != 0 || s.upload != nil && i == s.loading || q.active[i] {
			continue
		}
		q.active[i] = true
		q.workers.Go(func() {
			start := time.Now()
			mesh, err := q.load(i)
			q.results <- decodedPage{i, mesh, err, time.Since(start)}
		})
	}
}
func (q *decodeQueue) take(index int) (*gfx.MeshData, error) {
	v := q.ready[index]
	delete(q.ready, index)
	delete(q.active, index)
	return v.mesh, v.err
}
func (q *decodeQueue) close() { q.workers.Wait() }
