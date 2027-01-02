package document

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

// A batch without a key is a step like any other: attributed, replayed
// from the journal and taken back by its revision. It is never mistaken
// for a retry, and any number of them fits beside the live keys.
func TestBatchWithoutKey(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	b := Batch{AgentID: "a", SessionID: 3, Label: "move", Commands: []core.Command{move(2)}}
	for range 2 {
		r, err := d.ApplyBatch(b)
		must(t, err)
		if r.Replayed || r.Revision == 0 {
			t.Fatal(r)
		}
	}
	for i := range maxRequests + 5 {
		b.Commands = []core.Command{move(float32(i%7) + 10)}
		if _, err := d.ApplyBatch(b); err != nil {
			t.Fatal(i, err)
		}
	}
	b.Commands = []core.Command{move(5)}
	last, err := d.ApplyBatch(b)
	must(t, err)
	if !d.Dirty() || position(d) != 5 {
		t.Fatal(d.Dirty(), position(d))
	}
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	if position(d) != 5 {
		t.Fatal("replayed to", position(d))
	}
	must(t, d.UndoBatch(last.Revision, "a"))
	if position(d) == 5 {
		t.Fatal("the batch is still in effect")
	}
}
