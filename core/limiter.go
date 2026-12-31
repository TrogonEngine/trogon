package core

import (
	"os"
	"runtime"
	"time"
)

// FrameLimiter paces a loop to a target frame time when nothing else does
// (vsync off, a headless run in real time). An operating system's sleep is
// coarse: on Windows it can wake a millisecond or more late. So the limiter
// sleeps for most of the wait, stopping short by the granularity it has
// measured, and spins for the rest (blueprint §15.1).
//
// It paces frame starts, not frame lengths: a frame that runs long is
// followed by a shorter wait, and a loop that falls more than one frame
// behind starts over from now instead of racing to catch up.
//
// A FrameLimiter is used by one goroutine.
type FrameLimiter struct {
	target time.Duration
	now    func() time.Time
	sleep  func(time.Duration)
	grain  time.Duration     // how late a sleep may wake: the most of late
	spin   time.Duration     // final non-yielding interval, zero by default
	late   [32]time.Duration // lateness of the last sleeps, a ring
	at     int               // next slot of late
	next   time.Time         // start of the next frame; zero before the first Wait
	spins  uint64
	waits  uint64

	spun     int // waits too short to sleep since the last sleep
	patience int // so many of them before a trial sleep
	slept    int // sleeps since the last trial
}

// maxGrain bounds the measured granularity. It covers Windows' default
// 15.6 ms timer. A sleep woken very late (the process was descheduled)
// leaves the record after 32 sleeps, or with a trial sleep when it is so
// late that no wait is long enough to sleep. So it costs some frames of
// spinning, not the rest of the run.
const maxGrain = 20 * time.Millisecond

// A trial sleep can make its frame late where the timer really is coarse.
// So the waits between two trials double from minPatience, about a second,
// up to maxPatience, until sleeping works again.
const (
	minPatience = 64
	maxPatience = 1 << 12
)

// NewFrameLimiter returns a limiter for frames of target length, and
// measures the sleep granularity with a few short sleeps (about 5 ms).
// A target of zero or less gives a limiter whose Wait returns at once.
// TROGON_PRECISE_TIMER=1 reserves up to 50 µs of non-yielding clock
// polling at the end of the wait on multithreaded native targets.
func NewFrameLimiter(target time.Duration) *FrameLimiter {
	l := newFrameLimiter(target, time.Now, time.Sleep)
	if target > 0 && runtime.GOARCH != "wasm" && os.Getenv("TROGON_PRECISE_TIMER") == "1" && runtime.GOMAXPROCS(0) > 1 {
		l.spin = min(50*time.Microsecond, target/20)
	}
	return l
}

func newFrameLimiter(target time.Duration, now func() time.Time, sleep func(time.Duration)) *FrameLimiter {
	l := &FrameLimiter{target: target, now: now, sleep: sleep, patience: minPatience}
	if target > 0 {
		for range 5 {
			t := now()
			sleep(time.Millisecond)
			l.observe(now().Sub(t) - time.Millisecond)
		}
	}
	return l
}

// observe records a sleep's lateness; the granularity is the most of the
// last 32.
func (l *FrameLimiter) observe(late time.Duration) {
	l.late[l.at] = min(max(late, 0), maxGrain)
	l.at = (l.at + 1) % len(l.late)
	l.grain = 0
	for _, d := range l.late {
		l.grain = max(l.grain, d)
	}
}

// Target returns the frame time the limiter paces to.
func (l *FrameLimiter) Target() time.Duration { return l.target }

// Slack estimates the time still available for frame work, allowing for
// the measured timer error and the final precision interval. It is zero
// before the first Wait, when disabled or when already behind.
func (l *FrameLimiter) Slack() time.Duration {
	if l.next.IsZero() {
		return 0
	}
	return max(0, l.next.Sub(l.now())-l.grain-l.spin)
}

// Granularity returns how late the limiter expects a sleep to wake.
func (l *FrameLimiter) Granularity() time.Duration { return l.grain }

// Spins returns the number of times Wait has polled the clock while
// spinning, and Waits the number of Waits that waited at all.
func (l *FrameLimiter) Spins() uint64 { return l.spins }

// Waits returns the number of calls to Wait that waited.
func (l *FrameLimiter) Waits() uint64 { return l.waits }

// Wait blocks until the next frame should start. The first call returns at
// once and starts the schedule.
func (l *FrameLimiter) Wait() {
	if l.target <= 0 {
		return
	}
	now := l.now()
	if l.next.IsZero() || now.Sub(l.next) > l.target {
		l.next = now.Add(l.target)
		return
	}
	if now.Before(l.next) {
		l.waits++
		if rest := l.next.Sub(now) - l.grain - l.spin; rest > 0 {
			l.sleep(rest)
			l.observe(l.now().Sub(l.next) + l.grain + l.spin)
			l.spun = 0
			if l.slept++; l.slept >= len(l.late) {
				l.patience = minPatience
			}
		} else if l.spun++; l.spun >= l.patience {
			l.try(l.next.Sub(now))
		}
		for now := l.now(); now.Before(l.next); now = l.now() {
			l.spins++
			if l.spin == 0 || l.next.Sub(now) > l.spin {
				runtime.Gosched()
			}
		}
	}
	l.next = l.next.Add(l.target)
}

// try replaces the whole record by one short sleep of a wait of length idle.
func (l *FrameLimiter) try(idle time.Duration) {
	d := min(time.Millisecond, idle/2)
	t := l.now()
	l.sleep(d)
	l.late = [len(l.late)]time.Duration{}
	l.observe(l.now().Sub(t) - d)
	l.spun, l.slept = 0, 0
	l.patience = min(2*l.patience, maxPatience)
}
