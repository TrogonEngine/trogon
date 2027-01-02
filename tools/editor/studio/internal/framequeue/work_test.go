package framequeue

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

// Slow steps must not pile up in the app's queue, which closes Studio when
// it is full.
func TestSlowFramesKeepUp(t *testing.T) {
	q := core.NewDoQueue(8)
	var w Queue
	next, ran := 0, 0
	for frame := range 50 {
		for range 5 {
			n := next
			next++
			if err := w.Add(q.Post, func() {
				if n != ran {
					t.Fatalf("step %d ran in place %d", n, ran)
				}
				ran++
			}); err != nil {
				t.Fatalf("frame %d: %v", frame, err)
			}
		}
		q.Drain(time.Nanosecond) // every step exceeds this budget
		if ran != next {
			t.Fatalf("frame %d leaves %d steps behind", frame, next-ran)
		}
	}
	// A step may add more, for the next safe point.
	if err := w.Add(q.Post, func() { _ = w.Add(q.Post, func() { ran = -1 }) }); err != nil {
		t.Fatal(err)
	}
	q.Drain(0)
	if ran == -1 {
		t.Fatal("ran in the same safe point")
	}
	if q.Drain(0); ran != -1 {
		t.Fatal("the added step is lost")
	}
}

func TestPassedOver(t *testing.T) {
	move, press := core.InputEvent{Kind: core.InputPointer}, core.InputEvent{Kind: core.InputPress}
	events := []core.InputEvent{move, move, press, move, move}
	for i, want := range []bool{true, false, false, true, false} {
		if PassedOver(events, i) != want {
			t.Errorf("event %d: %v", i, !want)
		}
	}
}

func TestSlowStepIsNamed(t *testing.T) {
	var out bytes.Buffer
	w := Queue{Log: slog.New(slog.NewTextHandler(&out, nil))}
	q := core.NewDoQueue(8)
	slow := func() { time.Sleep(slowStep) }
	for range 3 {
		if err := w.Add(q.Post, slow); err != nil {
			t.Fatal(err)
		}
		_ = w.Add(q.Post, func() {})
		q.Drain(0)
	}
	if s := out.String(); strings.Count(s, "slow step") != 1 || !strings.Contains(s, "at=work_test.go:") {
		t.Fatalf("log: %q", s)
	}
}
