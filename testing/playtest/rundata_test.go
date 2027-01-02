package playtest

import (
	"context"
	"strings"
	"testing"
)

// TestRunDataMatchesRun checks that a scenario given as bytes reports
// exactly what the same file reports through Run, with and without the
// fault check.
func TestRunDataMatchesRun(t *testing.T) {
	dir := t.TempDir()
	inputs := map[string]string{"bad": "secret", "failed": "-2", "ok": "42\n", "big": strings.Repeat(" ", maxScenarioBytes+1)}
	for name, data := range inputs {
		write(t, dir, name+".json", data)
	}
	ctx := context.Background()
	for _, faults := range []bool{false, true} {
		s := sampleSuite()
		if faults {
			s.CheckFault = func(_ context.Context, n int) Fault {
				if n == 42 {
					return Fault{Status: Detected, Hook: "h"}
				}
				return Fault{Status: "bogus"}
			}
		}
		for name, data := range inputs {
			var want Case
			var wantFault *Fault
			if err := s.Run(ctx, dir, []string{name}, func(c Case, f *Fault) { want, wantFault = c, f }); err != nil {
				t.Fatal(err)
			}
			got, gotFault, err := s.RunData(ctx, name, []byte(data))
			if err != nil || got != want || (gotFault == nil) != (wantFault == nil) || gotFault != nil && *gotFault != *wantFault {
				t.Fatalf("%s faults=%v: RunData %+v %+v %v, Run %+v %+v", name, faults, got, gotFault, err, want, wantFault)
			}
		}
	}
}

func TestRunDataRequests(t *testing.T) {
	s := sampleSuite()
	if _, _, err := s.RunData(context.Background(), "../x", []byte("1")); err == nil {
		t.Fatal("invalid name accepted")
	}
	if _, _, err := (Suite[int]{}).RunData(context.Background(), "x", []byte("1")); err == nil {
		t.Fatal("missing callbacks accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, err := s.RunData(ctx, "x", []byte("1")); err == nil {
		t.Fatal("cancelled run accepted")
	}
	// Cancellation during the simulation is an error, not a result.
	ctx, cancel = context.WithCancel(context.Background())
	s.Simulate = func(context.Context, int, *Case) error { cancel(); return nil }
	if _, _, err := s.RunData(ctx, "x", []byte("1")); err == nil {
		t.Fatal("run cancelled mid-way reported a result")
	}
}
