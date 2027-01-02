package document

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"strings"
	"testing"

	"github.com/trogonengine/trogon/foundation/core"
)

// A document opens with the records after the last save only, and stands
// where reading all of them would put it.
func TestOpenReadsOnlyUnsavedRecords(t *testing.T) {
	a, root, _ := fixture(t)
	writer := core.NewTaskGroup(t.Context(), "journal", nil)
	d := openRoom(t, a, root, false)
	must(t, d.StartJournalWriter(writer))
	batch := Batch{AgentID: "a", IdempotencyKey: "k", Label: "batch", Commands: []core.Command{move(90)}}
	_, err := d.ApplyBatch(batch)
	must(t, err)
	limit := len(d.history.page)
	for i := range limit + 100 {
		must(t, d.Edit("move", move(float32(i))))
		if i%500 == 0 {
			must(t, d.Undo())
			must(t, d.Save())
		}
	}
	if d.journal.decoded != 0 {
		t.Fatal("a session read its own journal again", d.journal.decoded)
	}
	for range 3 {
		must(t, d.Undo())
	}
	must(t, d.Save())
	must(t, d.Edit("unsaved", move(-1)))
	must(t, d.Undo())
	want := position(d)
	must(t, d.Close())

	d = openRoom(t, a, root, true)
	if d.journal.decoded != 2 || position(d) != want || d.Dirty() {
		t.Fatal(d.journal.decoded, position(d), d.Dirty())
	}
	must(t, d.Close())

	path := d.journal.path + ".base"
	saved := readPart(t, path)
	var m marker
	must(t, json.Unmarshal(saved, &m))
	m.State = nil
	all, err := json.Marshal(m)
	must(t, err)
	must(t, os.WriteFile(path, all, 0600))
	full := openRoom(t, a, root, true)
	if full.journal.decoded != full.journal.count {
		t.Fatal(full.journal.decoded)
	}
	for i := max(d.history.first, full.history.first); i < d.history.count; i++ {
		x, err := d.at(i)
		must(t, err)
		if y, err := full.at(i); err != nil || x != y {
			t.Fatal("step", i, x, y, err)
		}
	}
	if d.history.cursor != full.history.cursor || d.history.count != full.history.count || d.current != full.current || d.saved != full.saved ||
		d.lastEdit != full.lastEdit || d.branch != full.branch || d.redoEnd != full.redoEnd || d.journal.end != full.journal.end ||
		len(d.journal.requests) != 1 || !maps.Equal(d.journal.requests, full.journal.requests) {
		t.Fatal("the save marker and the records differ")
	}
	must(t, full.Close())
	must(t, os.WriteFile(path, saved, 0600))

	d = openRoom(t, a, root, true)
	must(t, d.StartJournalWriter(writer))
	if again, err := d.ApplyBatch(batch); err != nil || !again.Replayed {
		t.Fatal("forgot a request", again, err)
	}
	must(t, d.Redo())
	if position(d) != -1 {
		t.Fatal("redo", position(d))
	}
	for i := range 2300 { // past the steps kept in memory
		if err := d.Undo(); err != nil {
			t.Fatal(i, err)
		}
	}
	must(t, d.Close())

	for _, damage := range []func(*marker){
		func(m *marker) { m.State.Cursor = -1 },
		func(m *marker) { m.State.Count = m.Count + 1 },
		func(m *marker) { m.State.Steps = m.State.Steps[:len(m.State.Steps)-1] },
		func(m *marker) { m.State.Steps = append(m.State.Steps, 0) },
		func(m *marker) { m.State.Requests[0].Offset = 1 << 40 },
	} {
		var m marker
		must(t, json.Unmarshal(saved, &m))
		damage(&m)
		bad, err := json.Marshal(m)
		must(t, err)
		must(t, os.WriteFile(path, bad, 0600))
		if _, err := Open(a, root, "room.scene", true); !errors.Is(err, errCheckpoint) {
			t.Fatal("damaged marker", err)
		}
	}
}

// A small edit of a large payload takes little room in the journal, and undo
// and redo still give the exact bytes.
func TestOpaqueEditIsSmall(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	id := move(0).Field.Entity
	payload := func(x int) string {
		var b strings.Builder
		b.WriteString(`{"runs":[0`)
		for i := range 50_000 {
			if i == 700 || i == 41_000 {
				fmt.Fprintf(&b, ",%d", x)
			}
			fmt.Fprintf(&b, ",%d", i%97)
		}
		b.WriteString(`]}`)
		return b.String()
	}
	holds := func(d *Document, x int) {
		t.Helper()
		if got, err := d.Opaque(id, "game.door"); err != nil || string(got) != payload(x) {
			t.Fatal("wrong payload", len(got), err)
		}
	}
	must(t, d.SetOpaque("fill", id, "game.door", []byte(payload(1))))
	before := d.journal.end
	must(t, d.SetOpaque("stroke", id, "game.door", []byte(payload(2000))))
	if n := d.journal.end - before; n > 2000 {
		t.Fatal("bytes for one stroke", n)
	}
	must(t, d.Undo())
	holds(d, 1)
	must(t, d.Close())
	d = openRoom(t, a, root, true)
	holds(d, 1)
	saw := ""
	must(t, NavigateChecked([]*Document{d}, true, func(_ *Document, _ string, data []byte) error { saw = string(data); return nil }))
	holds(d, 2000)
	if saw != payload(2000) {
		t.Fatal("checked another payload than it applied")
	}
	must(t, NavigateChecked([]*Document{d}, false, func(_ *Document, _ string, data []byte) error { saw = string(data); return nil }))
	if holds(d, 1); saw != payload(1) {
		t.Fatal("checked another payload than it applied")
	}
	must(t, d.Close())
}
