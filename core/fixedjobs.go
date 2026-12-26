package core

import (
	"context"
	"fmt"
	"slices"
	"time"
	"uuid"
)

// FixedJobs delivers immutable worker results in request order at their
// exact join tick. Only the owner thread submits, joins and checkpoints.
// Workers receive copied inputs through their closure, never a live world.
type FixedJobs[T any] struct {
	group   *TaskGroup
	pending []*fixedJob[T]
	due     []*fixedJob[T] // Join's scratch, kept between calls
	epoch   func() uint64
	alive   func(uuid.UUID) bool
	OnStall func(name string, tick uint64, elapsed time.Duration)
}

type fixedJob[T any] struct {
	name        string
	owner       uuid.UUID
	join, epoch uint64
	ready       chan struct{}
	result      T
	err         error
	returned    bool // work returned; a worker that panicked did not
}

func NewFixedJobs[T any](group *TaskGroup, epoch func() uint64, alive func(uuid.UUID) bool) *FixedJobs[T] {
	return &FixedJobs[T]{group: group, epoch: epoch, alive: alive}
}

func (q *FixedJobs[T]) Async(name string, owner uuid.UUID, tick, k uint64, work func(context.Context) (T, error)) error {
	if k == 0 || tick+k < tick || name == "" || work == nil || !q.alive(owner) {
		return fmt.Errorf("invalid job %q at tick %d", name, tick)
	}
	j := &fixedJob[T]{name: name, owner: owner, join: tick + k, epoch: q.epoch(), ready: make(chan struct{})}
	if err := q.group.Go(name, func(ctx context.Context) error {
		defer close(j.ready)
		j.result, j.err = work(ctx)
		j.returned = true
		return nil
	}); err != nil {
		return err
	}
	q.pending = append(q.pending, j)
	return nil
}

func (q *FixedJobs[T]) Len() int { return len(q.pending) }

// Join waits for every result due now. Callbacks can submit new jobs.
// An expired world or a destroyed requester receives no callback.
func (q *FixedJobs[T]) Join(tick uint64, deliver func(uuid.UUID, T, error)) error {
	epoch := q.epoch()
	for _, j := range q.pending {
		if j.epoch == epoch && j.join < tick && q.alive(j.owner) {
			return fmt.Errorf("missed join tick %d for %s", j.join, j.name)
		}
	}
	// Compact before callbacks so they see only outstanding work. The
	// scratch list is taken for the callbacks: one that joins again gets
	// a fresh one.
	due := q.due[:0]
	q.due = nil
	keep := q.pending[:0]
	for _, j := range q.pending {
		if j.epoch != epoch || !q.alive(j.owner) {
			continue
		}
		if j.join == tick {
			due = append(due, j)
		} else {
			keep = append(keep, j)
		}
	}
	clear(q.pending[len(keep):])
	q.pending = keep
	for _, j := range due {
		if q.epoch() != epoch || !q.alive(j.owner) {
			continue
		}
		select {
		case <-j.ready:
		default:
			start := time.Now()
			<-j.ready
			if q.OnStall != nil {
				q.OnStall(j.name, tick, time.Since(start))
				// The callback can restore the world or destroy this requester.
				if q.epoch() != epoch || !q.alive(j.owner) {
					continue
				}
			}
		}
		deliver(j.owner, j.result, j.outcome())
	}
	clear(due)
	q.due = due[:0]
	return nil
}

// outcome returns the job's error, or the one for a worker that did not
// return (it panicked), made only then.
func (j *fixedJob[T]) outcome() error {
	if !j.returned {
		return fmt.Errorf("worker %q did not return", j.name)
	}
	return j.err
}

// Capture waits for completion without delivering early. The restore
// discards all work on the abandoned timeline. Call after advancing the
// world epoch. T and any referenced buffers must remain immutable.
func (q *FixedJobs[T]) Capture() (func() error, error) {
	var saved []fixedJob[T]
	for _, j := range q.pending {
		if j.epoch != q.epoch() || !q.alive(j.owner) {
			continue
		}
		<-j.ready
		saved = append(saved, *j)
	}
	return func() error {
		clear(q.pending)
		q.pending = q.pending[:0]
		jobs := slices.Clone(saved)
		for i := range jobs {
			jobs[i].epoch = q.epoch()
			q.pending = append(q.pending, &jobs[i])
		}
		return nil
	}, nil
}
