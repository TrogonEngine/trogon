package script

import (
	"context"
	"fmt"

	"github.com/trogonengine/trogon/foundation/core"
)

// Driver hosts coroutine switches on one unlocked worker when a window
// host uses different locked threads for update and shutdown. Every call
// is synchronous. Only one caller owns the simulation at a time.
type Driver struct {
	calls   chan request
	done    chan any
	stopped chan struct{}
}
type request struct {
	s    *Scheduler
	tick uint64
	kill ID
}

func NewDriver(group *core.TaskGroup) (*Driver, error) {
	d := &Driver{calls: make(chan request), done: make(chan any), stopped: make(chan struct{})}
	if err := group.Go("scripts", d.run); err != nil {
		return nil, err
	}
	return d, nil
}
func (d *Driver) run(ctx context.Context) error {
	defer close(d.stopped)
	for {
		select {
		case <-ctx.Done():
			return nil
		case r := <-d.calls:
			d.done <- r.perform()
		}
	}
}
func (r request) perform() (failure any) {
	r.s.onDriver = true
	defer func() {
		r.s.onDriver = false
		failure = recover()
	}()
	switch {
	case r.kill != 0:
		r.s.Kill(r.kill)
	case r.tick == 0:
		r.s.Close()
	default:
		r.s.captureStack = true
		r.s.Tick(r.tick)
	}
	return nil
}
func (d *Driver) call(r request) {
	if r.s.driver != d {
		if r.s.driver != nil || r.s.now != 0 {
			panic("script: bind the driver before the first tick")
		}
		r.s.driver = d
	}
	if r.s.onDriver {
		panic("script: recursive driver call")
	}
	select {
	case <-d.stopped:
		panic(fmt.Errorf("script: worker stopped"))
	case d.calls <- r:
	}
	select {
	case failure := <-d.done:
		if failure != nil {
			panic(failure)
		}
	case <-d.stopped:
		panic(fmt.Errorf("script: worker stopped during resume"))
	}
}
func (d *Driver) Tick(s *Scheduler, tick uint64) {
	if tick == 0 {
		panic("script: zero tick")
	}
	if d == nil {
		s.Tick(tick)
		return
	}
	d.call(request{s: s, tick: tick})
}
func (d *Driver) Stop(s *Scheduler) {
	if d == nil {
		s.Close()
		return
	}
	d.call(request{s: s})
}
