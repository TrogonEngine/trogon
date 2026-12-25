package assets

import (
	"context"
	"testing"
)

// A slot can attach its completion callback as the loader finishes. Use
// cancellation as a deterministic point between publication and dispatch.
func TestFlightNotifyDuringCompletion(t *testing.T) {
	f := flight[string, int]{calls: make(map[string]*call[int])}
	var finish func(int, error)
	ticket := f.join(t.Context(), "yard", func(_ context.Context, done func(int, error)) {
		finish = done
	})
	var early, during, late int
	ticket.notify(func() { early++ })
	cancel := ticket.c.cancel
	ticket.c.cancel = func() {
		cancel()
		ticket.notify(func() {
			if got, err := ticket.result(); got != 42 || err != nil {
				t.Fatalf("completion saw (%d, %v)", got, err)
			}
			during++
		})
	}
	finish(42, nil)
	ticket.notify(func() { late++ })
	if early != 1 || during != 1 || late != 1 {
		t.Fatalf("callbacks before, during and after completion = (%d, %d, %d), want (1, 1, 1)", early, during, late)
	}
}
