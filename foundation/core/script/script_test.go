package script_test

import (
	"github.com/trogonengine/trogon/foundation/core"
	"runtime"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core/script"
)

func TestScriptOrderAndCancellation(t *testing.T) {
	owner, other := uuid.UUID{1}, uuid.UUID{2}
	alive := true
	s := script.New(func(id uuid.UUID) bool { return id == owner || alive })
	defer s.Close()
	var log []int
	var kill script.ID
	s.Start(owner, "first", func(c *script.Ctx) {
		if a, ok := s.Active(); !ok || a.Name != "first" || a.Owner != owner {
			panic("wrong diagnostics")
		}
		log = append(log, 1)
		s.Start(owner, "child", func(c *script.Ctx) { log = append(log, 4); c.Cancel(); panic("continued after cancellation") })
		s.Kill(kill)
		c.WaitTicks(2)
		log = append(log, int(c.Tick())+2)
	})
	kill = s.Start(owner, "never", func(*script.Ctx) { panic("ran after kill") })
	s.Start(other, "sleeper", func(c *script.Ctx) {
		defer func() { log = append(log, 3) }()
		log = append(log, 2)
		c.WaitTicks(100)
		panic("sleep resumed")
	})
	s.Tick(1)
	if !slices.Equal(log, []int{1, 2}) {
		t.Fatal(log)
	}
	alive = false
	s.Tick(2)
	s.Tick(3)
	if !slices.Equal(log, []int{1, 2, 3, 4, 5}) || s.Len() != 0 {
		t.Fatal(log, s.Len())
	}
	s.Start(owner, "dead write", func(c *script.Ctx) {
		c.Write(other, func() { panic("wrote dead target") })
		panic("survived dead write")
	})
	s.Tick(4)
	if s.Len() != 0 {
		t.Fatal("dead write")
	}
}

func TestScriptTeardownAndBudget(t *testing.T) {
	s := script.New(func(uuid.UUID) bool { return true })
	defer s.Close()
	var over string
	s.Budget = time.Nanosecond
	s.OnOverrun = func(id script.Identity, _ time.Duration) { over = id.Name }
	stopped := false
	id := s.Start(uuid.UUID{1}, "slow", func(c *script.Ctx) { defer func() { stopped = true }(); time.Sleep(time.Millisecond); c.WaitTicks(99) })
	s.Tick(1)
	if over != "slow" {
		t.Fatal(over)
	}
	s.Kill(id)
	if !stopped || s.Len() != 0 {
		t.Fatal("leaked script")
	}
}
func TestScriptPanicPropagates(t *testing.T) {
	s := script.New(func(uuid.UUID) bool { return true })
	defer s.Close()
	defer func() {
		if recover() != "bug" {
			t.Fatal("swallowed panic")
		}
	}()
	s.Start(uuid.UUID{1}, "bug", func(*script.Ctx) { panic("bug") })
	s.Tick(1)
}

func BenchmarkResume5000(b *testing.B) {
	s := script.New(func(uuid.UUID) bool { return true })
	defer s.Close()
	for range 5000 {
		s.Start(uuid.UUID{1}, "idle", func(c *script.Ctx) {
			for {
				c.WaitTicks(1)
			}
		})
	}
	s.Tick(1)
	tick := uint64(1)
	b.ReportAllocs()
	for b.Loop() {
		tick++
		s.Tick(tick)
	}
}

func TestDriverAcrossWindowCallbacks(t *testing.T) {
	group := core.NewTaskGroup(t.Context(), "window", nil)
	defer func() {
		if err := group.Shutdown(time.Second); err != nil {
			t.Error(err)
		}
	}()
	d, err := script.NewDriver(group)
	if err != nil {
		t.Fatal(err)
	}
	s := script.New(func(uuid.UUID) bool { return true })
	var resumed int
	stopped := false
	s.Start(uuid.UUID{1}, "door", func(c *script.Ctx) {
		defer func() { stopped = true }()
		for {
			resumed++
			c.WaitTicks(1)
		}
	})
	// The native host locks its main thread an extra time during updates.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	runtime.LockOSThread()
	d.Tick(s, 1)
	runtime.UnlockOSThread()
	d.Tick(s, 2)
	d.Stop(s)
	if resumed != 2 || !stopped {
		t.Fatal(resumed, stopped)
	}
}

func TestDriverKillFromLockedHost(t *testing.T) {
	group := core.NewTaskGroup(t.Context(), "test", nil)
	defer group.Shutdown(time.Second)
	d, err := script.NewDriver(group)
	if err != nil {
		t.Fatal(err)
	}
	s := script.New(func(uuid.UUID) bool { return true })
	stopped := false
	id := s.Start(uuid.UUID{1}, "sleeping", func(c *script.Ctx) { defer func() { stopped = true }(); c.WaitTicks(5) })
	d.Tick(s, 1)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	s.Kill(id)
	if !stopped || s.Len() != 0 {
		t.Fatal("kill did not unwind immediately")
	}
	d.Stop(s)
}

// TestCloseRunsEveryCleanup: at the end of a world the cleanups run as when
// the owners die. One that starts a script or panics does not stop the rest.
func TestCloseRunsEveryCleanup(t *testing.T) {
	group := core.NewTaskGroup(t.Context(), "test", nil)
	defer group.Shutdown(time.Second)
	driver, err := script.NewDriver(group)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []*script.Driver{nil, driver} {
		for _, bug := range []bool{false, true} {
			s := script.New(func(uuid.UUID) bool { return true })
			var log []int
			for i := range 3 {
				s.Start(uuid.UUID{1}, "door", func(c *script.Ctx) {
					defer func() {
						log = append(log, i)
						if i > 0 {
							return
						}
						if bug {
							panic("bug")
						}
						if id := s.Start(uuid.UUID{2}, "follow-up", func(*script.Ctx) {}); id != 0 {
							t.Error("started a script in a scheduler that closes:", id)
						}
					}()
					c.WaitTicks(100)
				})
			}
			d.Tick(s, 1)
			failure := func() (v any) {
				defer func() { v = recover() }()
				d.Stop(s)
				return nil
			}()
			if (failure != nil) != bug || !slices.Equal(log, []int{0, 1, 2}) || s.Len() != 0 {
				t.Errorf("driver %v, bug %v: panic %v, cleanups %v, %d left", d != nil, bug, failure, log, s.Len())
			}
		}
	}
}

// TestScriptsKillEachOther: the cleanup of a killed script kills the one that
// killed it. That cleanup runs to its end, and the other script then stops
// where it is.
func TestScriptsKillEachOther(t *testing.T) {
	for _, ending := range []bool{false, true} { // whether a kills b from its own cleanup
		s := script.New(func(uuid.UUID) bool { return true })
		var log []string
		var a, b script.ID
		b = s.Start(uuid.UUID{2}, "b", func(c *script.Ctx) {
			defer func() {
				s.Kill(a)
				log = append(log, "b released")
			}()
			c.WaitTicks(100)
		})
		a = s.Start(uuid.UUID{1}, "a", func(c *script.Ctx) {
			defer func() { log = append(log, "a released") }()
			if ending {
				defer s.Kill(b)
				return
			}
			s.Kill(b)
			log = append(log, "a went on")
		})
		s.Start(uuid.UUID{3}, "last", func(*script.Ctx) { log = append(log, "last") })
		s.Tick(1)
		if want := []string{"b released", "a released", "last"}; !slices.Equal(log, want) || s.Len() != 0 {
			t.Errorf("ending %v: %q, %d left; want %q", ending, log, s.Len(), want)
		}
		s.Close()
	}
}
