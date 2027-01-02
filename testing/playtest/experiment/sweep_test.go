package experiment_test

import (
	"context"
	"errors"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/testing/playtest/experiment"
)

var errFixture = errors.New("fixture failed")

type fixture struct {
	values     []int
	restores   int
	tick, hash uint64
	fault      string
	cancel     context.CancelFunc
}

func (f *fixture) Tick() uint64 { return f.tick }
func (f *fixture) Hash() uint64 { return f.hash }
func (f *fixture) Restore() error {
	f.restores++
	f.tick, f.hash = 0, 0
	switch f.fault {
	case "restore":
		f.tick++
	case "cleanup":
		if f.restores == 3 {
			return errFixture
		}
	case "cancel-cleanup":
		if f.restores == 3 {
			f.cancel()
		}
	}
	return nil
}
func (f *fixture) Configure(value int) error {
	f.values = append(f.values, value)
	if f.fault == "configure" {
		return errFixture
	}
	f.hash = uint64(value)
	return nil
}
func (f *fixture) Step() (int, bool, error) {
	f.tick++
	f.hash = f.tick + 10
	if f.fault == "cancel" {
		f.cancel()
	}
	if f.fault == "step" {
		return 0, false, errFixture
	}
	if f.fault == "tick" {
		f.tick++
	}
	if f.fault == "timeout" {
		return 0, false, nil
	}
	if len(f.values) == 2 {
		switch f.fault {
		case "path":
			if f.tick == 1 {
				f.hash++
			} // reconverge by the end
		case "late":
			return 0, false, nil
		case "early":
			return 5, true, nil
		case "changed":
			return 6, f.tick == 2, nil
		}
	}
	return 5, f.tick == 2, nil
}

type sliceProbe struct{ fixture }

func (p *sliceProbe) Step() (any, bool, error) {
	p.tick++
	return []int{1}, true, nil
}

func TestSweepRejectsIncomparableObservation(t *testing.T) {
	p := new(sliceProbe)
	samples, err := experiment.Sweep[any](t.Context(), experiment.Plan{MaxSteps: 1}, p)
	if err == nil || !strings.Contains(err.Error(), "not comparable") || samples != nil || p.Tick() != 0 {
		t.Fatalf("samples %v, tick %d, error %v", samples, p.Tick(), err)
	}
}

func TestSweep(t *testing.T) {
	f := new(fixture)
	samples, err := experiment.Sweep(t.Context(), experiment.Plan{Min: -1, Max: 1, MaxSteps: 2}, f)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.values, []int{-1, 0, 1, 1, 0, -1}) || f.restores != 7 || f.tick != 0 || f.hash != 0 {
		t.Fatalf("probe ended in %+v", f)
	}
	if len(samples) != 3 {
		t.Fatal(samples)
	}
	for i, s := range samples {
		if s.Value != i-1 || s.Observed != 5 || s.Steps != 2 || s.Hash != "000000000000000c" {
			t.Fatal(s)
		}
	}
}

func TestSweepRejectsPartialEvidence(t *testing.T) {
	for _, fault := range []string{"configure", "step", "restore", "cleanup", "tick", "timeout", "early", "late", "changed", "path", "cancel", "cancel-cleanup"} {
		t.Run(fault, func(t *testing.T) {
			f := &fixture{fault: fault}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f.cancel = cancel
			samples, err := experiment.Sweep(ctx, experiment.Plan{Min: 7, Max: 7, MaxSteps: 3}, f)
			if err == nil || samples != nil {
				t.Fatalf("returned %+v, %v", samples, err)
			}
			if fault != "restore" && (f.tick != 0 || f.hash != 0) {
				t.Fatalf("failed to rewind: %+v", f)
			}
			switch fault {
			case "configure", "step", "cleanup":
				if !errors.Is(err, errFixture) {
					t.Fatal(err)
				}
			case "cancel", "cancel-cleanup":
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			case "path":
				if !strings.Contains(err.Error(), "value 7: diverged on repeat at tick 1") {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestSweepRejectsBadBudgetsBeforeRestore(t *testing.T) {
	for _, plan := range []experiment.Plan{
		{}, {Min: 1, Max: 0, MaxSteps: 1}, {Min: 0, Max: 512, MaxSteps: 1},
		{Min: math.MinInt, Max: math.MaxInt, MaxSteps: 1},
		{Min: 0, Max: 0, MaxSteps: math.MaxInt}, {Min: 0, Max: 1, MaxSteps: 250001},
	} {
		f := new(fixture)
		if _, err := experiment.Sweep(t.Context(), plan, f); err == nil || f.restores != 0 {
			t.Fatal(plan, err, f)
		}
	}
}
