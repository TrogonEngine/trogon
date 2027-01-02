package document

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"testing"
	"testing/synctest"
	"time"
	"uuid"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func TestBatchReceipt(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	b := Batch{AgentID: "a", IdempotencyKey: "k", SessionID: 3, Label: "move",
		Commands: []core.Command{move(2), move(3)}, Preconditions: []core.Precondition{{Entity: move(0).Field.Entity}}}
	var author core.Author
	d.World().Commands().OnResult(func(r *core.BatchResult) { author = r.Author })
	first, err := d.ApplyBatch(b)
	must(t, err)
	if first.Replayed || first.Revision != 1 || position(d) != 3 || author != (core.Author{Kind: core.AuthorAgent, ID: 3}) {
		t.Fatal(first, position(d), author)
	}
	must(t, d.Edit("local", move(4)))
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	b.SessionID++
	again, err := d.ApplyBatch(b)
	must(t, err)
	if !again.Replayed || again.Revision != first.Revision || position(d) != 4 || d.journal.count != 2 {
		t.Fatal(again, position(d))
	}
	for _, change := range []func(*Batch){
		func(b *Batch) { b.Label += "!" },
		func(b *Batch) { b.Commands = []core.Command{move(5), move(3)} },
		func(b *Batch) { b.Preconditions = nil },
		func(b *Batch) { b.Preconditions = []core.Precondition{{Entity: move(0).Field.Entity, Revision: 2}} },
		func(b *Batch) { b.Commands = nil; b.Preconditions = nil; b.Spawns = [][]world.SceneComponent{{}} },
	} {
		other := b
		change(&other)
		if _, err := d.ApplyBatch(other); core.CodeOf(err) != core.CodeInvalid {
			t.Fatal("accepted a different request", err)
		}
	}
	b.AgentID = "b"
	if _, err := d.ApplyBatch(b); core.CodeOf(err) != core.CodeConflict {
		t.Fatal("ignored stale precondition", err)
	}
	b.Preconditions = nil
	next, err := d.ApplyBatch(b)
	must(t, err)
	if next.Replayed || position(d) != 3 || d.journal.count != 3 {
		t.Fatal("rejected request reserved its key", next)
	}
	must(t, d.Close())
}

func TestBatchMinted(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	b := Batch{AgentID: "planner", IdempotencyKey: "add", Spawns: [][]world.SceneComponent{
		{{Name: "world.transform", Fields: []world.SceneField{{ID: 1, Value: move(7).Value}}}},
		{{Name: "game.extra", Raw: []byte(`{"foo":1}`)}},
	}}
	first, err := d.ApplyBatch(b)
	must(t, err)
	want := slices.Clone(first.Minted)
	if len(want) != 2 || want[0] == want[1] || first.Replayed {
		t.Fatal(first)
	}
	first.Minted[0] = uuid.UUID{}
	check := func(present bool) {
		t.Helper()
		before := d.journal.count
		got, err := d.ApplyBatch(b)
		must(t, err)
		if !got.Replayed || got.Revision != first.Revision || !slices.Equal(got.Minted, want) || d.journal.count != before {
			t.Fatal(got)
		}
		st, _ := world.StoreOf(d.World())
		for i, id := range want {
			e, ok := st.Lookup(id)
			if ok != present {
				t.Fatal(id, ok)
			}
			if present && i == 0 && st.Get(e, world.TransformComponentID).(*world.Transform).Position[0] != 7 {
				t.Fatal("wrong request order")
			}
		}
	}
	check(true)
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	check(true)
	b.Spawns[0][0].Fields[0].Value = move(8).Value
	if _, err := d.ApplyBatch(b); core.CodeOf(err) != core.CodeInvalid {
		t.Fatal(err)
	}
	b.Spawns[0][0].Fields[0].Value = move(7).Value
	b.Spawns[1][0].Raw = []byte(`{"foo":2}`)
	if _, err := d.ApplyBatch(b); core.CodeOf(err) != core.CodeInvalid {
		t.Fatal(err)
	}
	b.Spawns[1][0].Raw = []byte(`{"foo":1}`)
	must(t, d.Save())
	must(t, d.Undo())
	check(false)
	must(t, d.Redo())
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	check(true)
	must(t, d.Undo())
	must(t, d.Edit("fork", move(4)))
	must(t, d.Save())
	must(t, d.Close())
	d = openRoom(t, a, root, false)
	check(false)
	must(t, d.Close())
}

func TestBatchSyncRetry(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	synctest.Test(t, func(t *testing.T) {
		g := core.NewTaskGroup(context.Background(), "journal", nil)
		must(t, d.StartJournalWriter(g))
		synctest.Wait()
		b := Batch{AgentID: "agent", IdempotencyKey: "one", Spawns: [][]world.SceneComponent{{}}}
		_, err := d.ApplyBatch(b)
		must(t, err)
		if d.PendingJournal() != 1 {
			t.Fatal("default bypassed group commits")
		}
		b.Durability = "synced"
		_, err = d.ApplyBatch(b)
		must(t, err)
		if d.PendingJournal() != 0 {
			t.Fatal("retry did not wait for sync")
		}
		b.IdempotencyKey = "two"
		full := errors.New("disk full")
		d.journal.write = func(f *os.File, b []byte) (int, error) { n, _ := f.Write(b[:len(b)/2]); return n, full }
		first, err := d.ApplyBatch(b)
		if !errors.Is(err, full) || len(first.Minted) != 1 || first.Replayed {
			t.Fatal(first, err)
		}
		again, err := d.ApplyBatch(b)
		if !errors.Is(err, full) || !again.Replayed {
			t.Fatal(again, err)
		}
		d.journal.write = nil
		again, err = d.ApplyBatch(b)
		must(t, err)
		if !again.Replayed || !slices.Equal(first.Minted, again.Minted) || d.PendingJournal() != 0 || d.journal.count != 2 {
			t.Fatal(again)
		}
		must(t, d.Close())
		must(t, g.Shutdown(time.Second))
	})
	d = openRoom(t, a, root, true)
	if d.journal.count != 2 {
		t.Fatal(d.journal.count)
	}
	must(t, d.Close())
}

func TestBatchExpiry(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	synctest.Test(t, func(t *testing.T) {
		b := Batch{AgentID: "a", IdempotencyKey: "k", Commands: []core.Command{move(2)}}
		_, err := d.ApplyBatch(b)
		must(t, err)
		time.Sleep(24*time.Hour - time.Millisecond)
		got, err := d.ApplyBatch(b)
		must(t, err)
		if !got.Replayed {
			t.Fatal("early expiry")
		}
		time.Sleep(time.Millisecond)
		b.Commands[0] = move(4)
		got, err = d.ApplyBatch(b)
		must(t, err)
		if got.Replayed || position(d) != 4 {
			t.Fatal("late expiry")
		}
		must(t, d.Close())
		d = openRoom(t, a, root, true)
		got, err = d.ApplyBatch(b)
		must(t, err)
		if !got.Replayed || got.Revision != 2 {
			t.Fatal(got)
		}
		must(t, d.Close())
	})
}

func TestBatchDuplicateInLog(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	b := Batch{AgentID: "a", IdempotencyKey: "k", Commands: []core.Command{move(2)}}
	_, err := d.ApplyBatch(b)
	must(t, err)
	b.IdempotencyKey = "other"
	b.Commands[0] = move(4)
	_, err = d.ApplyBatch(b)
	must(t, err)
	must(t, d.Close())
	path := d.journal.path
	lines := bytes.SplitAfter(readPart(t, path), []byte{'\n'})
	r, err := decodeAt(lines[1], int64(len(lines[0])))
	must(t, err)
	r.Request.Key = "k"
	data, err := json.Marshal(r)
	must(t, err)
	line, err := json.Marshal(envelope{Data: data, Size: len(data), Hash: sha256.Sum256(data)})
	must(t, err)
	must(t, os.WriteFile(path, append(append(lines[0], line...), '\n'), 0600))
	if _, err := Open(a, root, "room.scene", true); err == nil {
		t.Fatal("replayed duplicate key")
	}
	d, err = OpenWithRecovery(a, root, "room.scene", Recovery{Safe: true})
	must(t, err)
	if position(d) != 2 || d.journal.count != 1 || d.RecoveryReport() == "" {
		t.Fatal("failed to quarantine duplicate")
	}
	got, err := d.ApplyBatch(b)
	must(t, err)
	if got.Replayed || position(d) != 4 {
		t.Fatal("quarantined request took effect")
	}
	must(t, d.Close())
}

func TestBatchBarrierAndKeyScope(t *testing.T) {
	a, root, orig := fixture(t)
	d := openRoom(t, a, root, false)
	// Concatenating agent and key with a NUL would alias these requests.
	b := Batch{AgentID: "a\x00b", IdempotencyKey: "c", Commands: []core.Command{move(4)}}
	_, err := d.ApplyBatch(b)
	must(t, err)
	b.AgentID, b.IdempotencyKey = "a", "b\x00c"
	b.Commands[0] = move(5)
	_, err = d.ApplyBatch(b)
	must(t, err)
	must(t, d.Save())
	must(t, d.Close())
	must(t, os.WriteFile(d.path, orig, 0600))
	for range 2 {
		d = openRoom(t, a, root, false)
		got, err := d.ApplyBatch(b)
		must(t, err)
		if !got.Replayed || got.Revision != 2 || position(d) != 1.5 || !errors.Is(d.Undo(), ErrHistory) {
			t.Fatal("retry crossed external history barrier", got)
		}
		must(t, d.Close())
	}
}

func TestBatchLimits(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	for _, bad := range []Batch{
		{Durability: "unknown", Commands: []core.Command{move(2)}},
		{Label: "\xff", Commands: []core.Command{move(2)}},
		{Commands: []core.Command{{}}},
		{Commands: []core.Command{move(3)}, Spawns: [][]world.SceneComponent{{}}},
		{Spawns: [][]world.SceneComponent{{}}, Preconditions: []core.Precondition{{}}},
		{Commands: make([]core.Command, core.MaxBatchCommands+1)},
	} {
		bad.AgentID, bad.IdempotencyKey = "a", "k"
		if _, err := d.ApplyBatch(bad); err == nil {
			t.Fatal("accepted invalid batch")
		}
	}
	if d.Dirty() || len(d.journal.requests) > 0 {
		t.Fatal("invalid request left state behind")
	}
	now := time.Now()
	for i := range maxRequests {
		d.journal.remember(&receipt{requestKey: requestKey{"a", string(rune(i + 256))}, Expires: now.Add(time.Hour).UnixMilli()}, step{})
	}
	b := Batch{AgentID: "a", IdempotencyKey: "k", Commands: []core.Command{move(2)}}
	if _, err := d.ApplyBatch(b); core.CodeOf(err) != core.CodeQuota || d.Dirty() {
		t.Fatal(err)
	}
	d.journal.remember(&receipt{requestKey: requestKey{"a", string(rune(256))}, Expires: now.UnixMilli()}, step{})
	_, err := d.ApplyBatch(b)
	must(t, err)
	if len(d.journal.requests) != maxRequests || position(d) != 2 {
		t.Fatal("failed to reclaim expired key")
	}
	must(t, d.Close())
}
