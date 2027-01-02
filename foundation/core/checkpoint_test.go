package core_test

import (
	"errors"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

// level is a resource whose captures can be taken again.
type level struct{ n int }

type levelCapture struct {
	l *level
	n int
}

func (c *levelCapture) Restore() error { c.l.n = c.n; return nil }

// TestCheckpointResourcesInto: a checkpoint taken into an old one reuses its
// captures until the resources change, and a failed one cannot be restored.
func TestCheckpointResourcesInto(t *testing.T) {
	_, w := stepOnlyApp(t, newStore(entA))
	l, fail, made := &level{}, false, 0
	w.SetCheckpointCapture(l, func(reuse core.Capture) (core.Capture, error) {
		if fail {
			return nil, errors.New("no")
		}
		c, _ := reuse.(*levelCapture)
		if c == nil {
			c = &levelCapture{l: l}
			made++
		}
		c.n = l.n
		return c, nil
	})
	plain := new(int)
	w.SetCheckpointResource(plain, func() (func() error, error) {
		was := *plain
		return func() error { *plain = was; return nil }, nil
	})
	var empty *levelCapture // a resource with nothing to restore
	w.SetCheckpointCapture(&empty, func(core.Capture) (core.Capture, error) { return nil, nil })

	l.n, *plain = 1, 10
	c, err := w.CheckpointResourcesInto(nil)
	if err != nil {
		t.Fatal(err)
	}
	l.n, *plain = 2, 20
	if again, err := w.CheckpointResourcesInto(c); err != nil || again != c {
		t.Fatal("did not take the checkpoint into the old one", err)
	}
	l.n, *plain = 3, 30
	for range 2 {
		if err := w.RestoreResources(c); err != nil || l.n != 2 || *plain != 20 {
			t.Fatalf("restored %d and %d, want 2 and 20 (%v)", l.n, *plain, err)
		}
		l.n = 3
	}

	w.SetDerivedResource(new(string)) // the manifest changes
	l.n = 4
	if c, err = w.CheckpointResourcesInto(c); err != nil {
		t.Fatal(err)
	}
	l.n = 5
	if c, err = w.CheckpointResourcesInto(c); err != nil {
		t.Fatal(err)
	}
	l.n = 6
	if err := w.RestoreResources(c); err != nil || l.n != 5 || made != 2 {
		t.Fatal(l.n, made, err)
	}

	fail = true
	if _, err := w.CheckpointResourcesInto(c); err == nil {
		t.Fatal("a failed capture succeeded")
	}
	if err := w.RestoreResources(c); err == nil {
		t.Fatal("restored a checkpoint whose capture failed")
	}
	fail = false
	if c, err = w.CheckpointResourcesInto(c); err != nil {
		t.Fatal(err)
	}
	l.n = 7
	if err := w.RestoreResources(c); err != nil || l.n != 5 || made != 3 {
		t.Fatal(l.n, made, err)
	}
}
