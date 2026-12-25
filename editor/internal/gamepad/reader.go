package gamepad

import (
	"context"
	"time"

	"github.com/trogonengine/trogon/core"
)

// Reader reads pads for a part of a program that wants them only for a
// while, without the plugin. Studio uses it while a screen plays.
type Reader struct {
	p      *Plugin
	events []core.InputEvent
	stop   context.CancelFunc
	done   chan struct{}
}

// Open starts to look for pads until Close.
func Open(cfg Config) *Reader {
	r := &Reader{p: New(cfg), done: make(chan struct{})}
	r.p.feed.push = func(e core.InputEvent, _ time.Time) { r.events = append(r.events, e) }
	ctx, stop := context.WithCancel(context.Background())
	r.stop = stop
	go func() {
		defer close(r.done)
		if err := r.p.cfg.Source.Run(ctx, r.p.enqueue); err != nil && ctx.Err() == nil {
			r.p.log.Warn("gamepad: pads unavailable", "err", err)
		}
	}()
	return r
}

// Poll returns what the pads did since the last call. The next call uses the
// slice again. Without the focus the pads hold nothing.
func (r *Reader) Poll(focused bool) []core.InputEvent {
	r.events = r.events[:0]
	r.p.step(focused)
	return r.events
}

// Connected returns the number of pads in use, as of the last Poll.
func (r *Reader) Connected() int { return r.p.Connected() }

// Close stops reading and waits for the end of it.
func (r *Reader) Close() {
	r.stop()
	<-r.done
}
