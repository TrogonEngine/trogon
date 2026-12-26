package core

import "testing"

func TestDrainedLabelsReleased(t *testing.T) {
	w := &World{alive: true, app: &App{}}
	b := &w.bus
	b.world = w
	b.queue = []queuedBatch{{tick: 1, label: "first"}, {tick: 1, label: "second"}, {tick: 2, label: "later"}}
	c, err := w.CheckpointResources()
	if err != nil {
		t.Fatal(err)
	}
	check := func(where string, q []queuedBatch) {
		t.Helper()
		if len(q) != 1 || q[0].label != "later" {
			t.Fatalf("%s: lost waiting batch", where)
		}
		for _, old := range q[len(q):cap(q)] {
			if old.label != "" {
				t.Errorf("%s retained %q beyond its length", where, old.label)
			}
		}
	}
	b.drain(1, false)
	check("queue", b.queue)
	c, err = w.CheckpointResourcesInto(c)
	if err != nil {
		t.Fatal(err)
	}
	check("reused checkpoint", c.queue)
}

func TestFailedRestoreDiscardsCommands(t *testing.T) {
	w := &World{alive: true, app: &App{}}
	w.bus.world = w
	c := &ResourceCheckpoint{
		world: w,
		queue: []queuedBatch{{tick: 2, label: "from checkpoint"}},
		captures: []Capture{restoreFunc(func() error {
			w.bus.queue = append(w.bus.queue, queuedBatch{tick: 2, label: "from restore"})
			return ErrLifecycle
		})},
	}
	if err := w.RestoreResources(c); err != ErrLifecycle {
		t.Fatalf("restore error = %v", err)
	}
	if len(w.bus.queue) != 0 {
		t.Errorf("failed restore left %d commands runnable", len(w.bus.queue))
	}
	if c.queue[0].label != "from checkpoint" {
		t.Fatal("restore changed the checkpoint")
	}
}
