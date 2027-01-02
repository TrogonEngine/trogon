package core

import (
	"fmt"
	"testing"
	"time"
)

// fakeTime is a clock whose sleeps wake late, the way coarse timers do,
// and whose reads each cost a little time, the way a spin does.
type fakeTime struct {
	t      time.Time
	step   time.Duration // cost of one read
	coarse time.Duration // sleeps wake on the next multiple of this, plus late
	late   time.Duration
	slept  time.Duration
}

func (f *fakeTime) now() time.Time { f.t = f.t.Add(f.step); return f.t }

func (f *fakeTime) sleep(d time.Duration) {
	f.slept += d
	end := f.t.Add(d)
	if f.coarse > 0 {
		end = end.Truncate(f.coarse).Add(f.coarse)
	}
	f.t = end.Add(f.late)
}

func TestFrameLimiter(t *testing.T) {
	const target = 16_666_667 * time.Nanosecond
	for _, tc := range []struct {
		name   string
		coarse time.Duration
		late   time.Duration
	}{
		{"fine timer", 0, 50 * time.Microsecond},
		{"1 ms timer", time.Millisecond, 100 * time.Microsecond},
		{"Windows default timer", 15_625 * time.Microsecond, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := &fakeTime{t: time.Unix(0, 0), step: time.Microsecond, coarse: tc.coarse, late: tc.late}
			l := newFrameLimiter(target, f.now, f.sleep)
			if l.Granularity() > maxGrain {
				t.Fatalf("granularity %v above the bound", l.Granularity())
			}
			l.Wait()
			start := f.t
			var worst time.Duration
			frames := 600
			if tc.coarse > 5*time.Millisecond {
				frames = 60 // mostly spinning; keep the test quick
			}
			for i := 1; i <= frames; i++ {
				f.t = f.t.Add(5 * time.Millisecond) // the frame's work
				l.Wait()
				want := start.Add(time.Duration(i) * target)
				if off := f.t.Sub(want).Abs(); off > worst {
					worst = off
				}
			}
			if worst > 20*time.Microsecond {
				t.Errorf("a frame started %v off its target", worst)
			}
			// Spinning stays below the frame: the limiter slept for some
			// of each wait unless the timer is coarser than the wait.
			if tc.coarse < 5*time.Millisecond && f.slept < time.Duration(frames)*5*time.Millisecond {
				t.Errorf("slept %v in all, want most of the waiting", f.slept)
			}
			if tc.coarse == 0 && f.slept == 0 {
				t.Error("the limiter never slept")
			}
		})
	}

	t.Run("falls behind, starts over", func(t *testing.T) {
		f := &fakeTime{t: time.Unix(0, 0), step: time.Microsecond}
		l := newFrameLimiter(target, f.now, f.sleep)
		l.Wait()
		f.t = f.t.Add(100 * time.Millisecond) // a hitch
		before := f.t
		l.Wait()
		if f.t.Sub(before) > 10*time.Microsecond {
			t.Errorf("after a hitch Wait waited %v, want no catch-up wait", f.t.Sub(before))
		}
		f.t = f.t.Add(time.Millisecond)
		l.Wait()
		if got := f.t.Sub(before); got < target-10*time.Microsecond || got > target+20*time.Microsecond {
			t.Errorf("the frame after the hitch started %v after it, want %v", got, target)
		}
	})

	t.Run("one late wake ages out", func(t *testing.T) {
		f := &fakeTime{t: time.Unix(0, 0), step: time.Microsecond, late: 50 * time.Microsecond}
		l := newFrameLimiter(target, f.now, f.sleep)
		l.Wait()
		f.late = 15 * time.Millisecond // descheduled once
		f.t = f.t.Add(time.Millisecond)
		l.Wait()
		f.late = 50 * time.Microsecond
		if l.Granularity() < 10*time.Millisecond {
			t.Fatalf("granularity %v after a late wake", l.Granularity())
		}
		for range 40 {
			f.t = f.t.Add(time.Millisecond)
			l.Wait()
		}
		if g := l.Granularity(); g > time.Millisecond {
			t.Errorf("granularity %v 40 frames later, want the usual lateness back", g)
		}
	})

	// A wake later than the idle part of every frame leaves no wait long
	// enough to sleep, so no sleep pushes it out of the record.
	for _, tc := range []struct {
		fps  int
		late time.Duration
	}{{60, 17 * time.Millisecond}, {60, 40 * time.Millisecond}, {144, 8 * time.Millisecond}} {
		t.Run(fmt.Sprintf("one wake %v late at %d FPS", tc.late, tc.fps), func(t *testing.T) {
			target := time.Second / time.Duration(tc.fps)
			f := &fakeTime{t: time.Unix(0, 0), step: time.Microsecond, late: 50 * time.Microsecond}
			l := newFrameLimiter(target, f.now, f.sleep)
			run := func(frames int) time.Duration {
				before := f.slept
				for range frames {
					f.t = f.t.Add(target / 10)
					l.Wait()
				}
				return f.slept - before
			}
			for range 3 {
				run(100)
				f.late = tc.late
				run(1)
				f.late = 50 * time.Microsecond
				run(100)
				if slept := run(100); slept < 80*target {
					t.Fatalf("slept %v of 100 frames of %v, a while after the late wake", slept, target)
				}
			}
		})
	}

	t.Run("a coarse timer is seldom tried", func(t *testing.T) {
		f := &fakeTime{t: time.Unix(0, 0), step: 10 * time.Microsecond, coarse: 15_625 * time.Microsecond}
		l := newFrameLimiter(target, f.now, f.sleep)
		l.Wait()
		late := 0
		for range 10_000 {
			f.t = f.t.Add(5 * time.Millisecond)
			due := l.next
			l.Wait()
			if f.t.Sub(due) > 100*time.Microsecond {
				late++
			}
		}
		if late > 30 {
			t.Errorf("%d of 10000 frames were late", late)
		}
	})

	t.Run("off", func(t *testing.T) {
		f := &fakeTime{t: time.Unix(0, 0)}
		l := newFrameLimiter(0, f.now, f.sleep)
		for range 3 {
			l.Wait()
		}
		if f.slept != 0 || l.Waits() != 0 {
			t.Error("a limiter with no target waited")
		}
	})
}

// TestFrameLimiterRealClock paces 30 real frames at 200 Hz and checks the
// total, generously, since test machines are busy.
func TestFrameLimiterRealClock(t *testing.T) {
	if testing.Short() {
		t.Skip("real time")
	}
	l := NewFrameLimiter(5 * time.Millisecond)
	l.Wait()
	start := time.Now()
	for range 30 {
		l.Wait()
	}
	if got := time.Since(start); got < 148*time.Millisecond || got > 400*time.Millisecond {
		t.Errorf("30 frames of 5 ms took %v", got)
	}
}
