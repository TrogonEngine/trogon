package core

import (
	"errors"
	"runtime"
	"slices"
	"testing"
	"testing/synctest"
	"time"
)

func TestDoQueueCriticalSnapshot(t *testing.T) {
	q := NewDoQueue(4)
	var order []int
	for i := range 2 {
		if err := q.Post(func() { order = append(order, i) }); err != nil {
			t.Fatal(err)
		}
		if err := q.PostCritical(func() {
			order = append(order, i+2)
			if err := q.PostCritical(func() { order = append(order, i+4) }); err != nil {
				t.Fatal(err)
			}
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, post := range []func(func()) error{q.Post, q.PostCritical} {
		if err := post(func() {}); !errors.Is(err, ErrDoQueueFull) {
			t.Fatalf("shared capacity: %v", err)
		}
	}
	if q.Dropped() != 2 || q.Len() != 4 {
		t.Fatalf("dropped %d, queued %d", q.Dropped(), q.Len())
	}
	if q.Drain(0) != 4 || !slices.Equal(order, []int{2, 3, 0, 1}) {
		t.Fatalf("first frame: %v", order)
	}
	if q.Drain(0) != 2 || !slices.Equal(order, []int{2, 3, 0, 1, 4, 5}) {
		t.Fatalf("second frame: %v", order)
	}
	if err := q.PostCritical(func() { t.Error("ran after close") }); err != nil {
		t.Fatal(err)
	}
	q.Close()
	if q.Len() != 0 || q.Drain(0) != 0 || !errors.Is(q.PostCritical(func() {}), ErrDoQueueClosed) {
		t.Fatal("closed queue accepted critical work")
	}
}

func TestDoQueueCriticalBurstSurvivesBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		q := NewDoQueue(criticalBurst + 2)
		normal, critical := 0, 0
		if err := q.Post(func() { normal++; time.Sleep(time.Millisecond) }); err != nil {
			t.Fatal(err)
		}
		for range criticalBurst + 1 {
			if err := q.PostCritical(func() { critical++; time.Sleep(time.Millisecond) }); err != nil {
				t.Fatal(err)
			}
		}
		for range criticalBurst {
			if q.Drain(time.Microsecond) != 1 || normal != 0 {
				t.Fatalf("unexpected turn at critical job %d", critical)
			}
		}
		if q.Drain(time.Microsecond) != 1 || normal != 1 || critical != criticalBurst || q.Len() != 1 {
			t.Fatalf("starved ordinary work: normal=%d critical=%d", normal, critical)
		}
	})
}

func TestAppFrameBudget(t *testing.T) {
	for _, enable := range []string{"0", "1"} {
		t.Run(enable, func(t *testing.T) {
			t.Setenv("TROGON_FRAME_BUDGET", enable)
			app := NewApp()
			if !errors.Is(app.PostCritical(func() {}), ErrLifecycle) {
				t.Fatal("posted before start")
			}
			if err := app.Start(); err != nil {
				t.Fatal(err)
			}
			defer app.Shutdown()
			const ms = time.Millisecond
			for _, test := range []struct{ target, spare, want time.Duration }{
				{32 * ms, 20 * ms, doBudget},
				{8 * ms, 5 * ms, ms},
				{8 * ms, ms, ms / 2},
				{8 * ms, 0, 50 * time.Microsecond},
				{0, 0, doBudget},
			} {
				app.OnFrameSlack(test.target, test.spare)
				want := test.want
				if enable != "1" {
					want = doBudget
				}
				if app.do.budget != want {
					t.Fatalf("target %s, spare %s: budget %s, want %s", test.target, test.spare, app.do.budget, want)
				}
			}
			var order []int
			if err := app.Post(func() { order = append(order, 1) }); err != nil {
				t.Fatal(err)
			}
			if err := app.PostCritical(func() { order = append(order, 2) }); err != nil {
				t.Fatal(err)
			}
			if err := app.Frame(0); err != nil || !slices.Equal(order, []int{2, 1}) {
				t.Fatalf("safe point order %v, frame error %v", order, err)
			}
		})
	}
}

func TestFrameLimiterSlackAndPrecision(t *testing.T) {
	t.Setenv("TROGON_PRECISE_TIMER", "1")
	if runtime.GOARCH != "wasm" && runtime.GOMAXPROCS(0) > 1 {
		if got := NewFrameLimiter(time.Millisecond).spin; got != 50*time.Microsecond {
			t.Fatalf("precision interval = %v", got)
		}
	}
	const target = 8 * time.Millisecond
	f := &fakeTime{t: time.Unix(0, 0), step: time.Microsecond, late: 20 * time.Microsecond}
	l := newFrameLimiter(target, f.now, f.sleep)
	l.spin = 50 * time.Microsecond
	if l.Slack() != 0 {
		t.Fatal("slack before first deadline")
	}
	l.Wait()
	start, grain := f.t, l.Granularity()
	f.t = f.t.Add(time.Millisecond)
	if got, want := l.Slack(), target-time.Millisecond-f.step-grain-l.spin; got != want {
		t.Fatalf("slack = %v, want %v", got, want)
	}
	l.Wait()
	if offset := f.t.Sub(start.Add(target)); offset != 0 || l.Spins() == 0 || l.Granularity() != grain {
		t.Fatalf("offset %v, polls %d, grain %v", offset, l.Spins(), l.Granularity())
	}
	f.t = f.t.Add(2 * target)
	if l.Slack() != 0 {
		t.Fatal("slack after deadline")
	}
}
