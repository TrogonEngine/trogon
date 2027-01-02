package window

import (
	"errors"
	"runtime"
	"testing"

	"golang.org/x/sys/unix"
)

func TestPerformanceCPUs(t *testing.T) {
	mask := performanceCPUs("0-2,5,8-9\n")
	if mask == nil || mask.Count() != 6 || !mask.IsSet(1) || !mask.IsSet(5) || !mask.IsSet(9) || mask.IsSet(7) {
		t.Fatalf("unexpected performance CPU mask %v", mask)
	}
	for _, bad := range []string{"", "0,", "1-0", "-2", "4-", "0-1024", "0-2-5", "bad"} {
		if performanceCPUs(bad) != nil {
			t.Errorf("accepted %q", bad)
		}
	}
	t.Setenv("TROGON_PCORES", "0")
	if newFrameAffinity().cores != nil {
		t.Fatal("enabled despite opt-out")
	}
}

func TestFrameAffinityRestoresThread(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var original, single unix.CPUSet
	if err := unix.SchedGetaffinity(0, &original); err != nil || original.Count() < 2 {
		t.Skip("requires two allowed CPUs and thread affinity")
	}
	for id := 0; id <= 1023; id++ {
		if original.IsSet(id) {
			single.Set(id)
			break
		}
	}
	check := func(want unix.CPUSet) {
		t.Helper()
		var got unix.CPUSet
		if err := unix.SchedGetaffinity(0, &got); err != nil || got != want {
			t.Fatalf("affinity = %v (err %v), want %v", got, err, want)
		}
	}
	// The sandbox may allow reading affinity but deny changes.
	if err := unix.SchedSetaffinity(0, &original); err != nil {
		t.Skipf("setting thread affinity unavailable: %v", err)
	}
	defer unix.SchedSetaffinity(0, &original)
	policy := frameAffinity{cores: &single}
	failure := errors.New("frame failed")
	err := policy.run(func() error {
		check(single)
		return failure
	})
	if err != failure {
		t.Fatalf("frame returned %v", err)
	}
	check(original)
	func() {
		defer func() {
			if recover() != failure {
				t.Fatal("lost panic")
			}
		}()
		_ = policy.run(func() error { panic(failure) })
	}()
	check(original)
	empty := frameAffinity{cores: new(unix.CPUSet)}
	if err := empty.run(func() error { check(original); return nil }); err != nil {
		t.Fatal(err)
	}
}
