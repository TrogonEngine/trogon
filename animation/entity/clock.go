package entity

import "time"

// Playback controls the clock of one object. A ping-pong pass returns
// to frame zero before stopping or repeating, without holding either end.
type Playback struct {
	Loop, PingPong bool
}

func (a *Animation) cycle(mode Playback) uint64 {
	if mode.PingPong {
		return uint64(max(1, 2*(a.frames-1)))
	}
	return uint64(a.frames)
}

func (a *Animation) end(mode Playback) uint64 {
	last := uint64(a.frames - 1)
	if mode.PingPong {
		return 2 * last
	}
	return last
}

func (a *Animation) frame(n uint64, mode Playback) int {
	if mode.Loop {
		n %= a.cycle(mode)
	} else {
		n = min(n, a.end(mode))
	}
	if n >= uint64(a.frames) {
		n = a.end(mode) - n
	}
	return int(n)
}

// FrameFrom samples a preview starting on the forward pass at start.
// Split whole seconds before multiplying to avoid duration overflow.
func (a *Animation) FrameFrom(start int, elapsed time.Duration, mode Playback) int {
	elapsed = max(elapsed, 0)
	n := uint64(elapsed/time.Second)*uint64(a.fps) + uint64(elapsed%time.Second)*uint64(a.fps)/uint64(time.Second)
	return a.frame(uint64(min(max(start, 0), a.frames-1))+n, mode)
}

// tick returns the previous and current absolute frame numbers (before
// looping), plus the next clock. Keep the prior sample at a cycle boundary
// so a restored clock can distinguish a wrap from the initial tick.
func (a *Animation) tick(ticks, rate uint64, mode Playback) (before int64, now, next uint64, active bool) {
	period := rate * a.cycle(mode)
	if ticks > 0 {
		if mode.Loop {
			ticks = (ticks-1)%period + 1
		} else {
			ticks = min(ticks, period+1)
		}
		before = int64((ticks - 1) * uint64(a.fps) / rate)
		if !mode.Loop && uint64(before) >= a.end(mode) {
			return before, 0, ticks, false
		}
	} else {
		before = -1
	}
	now = ticks * uint64(a.fps) / rate
	if !mode.Loop {
		now = min(now, a.end(mode))
	}
	return before, now, ticks + 1, true
}
