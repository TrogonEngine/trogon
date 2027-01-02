package document

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/trogonengine/trogon/foundation/core"
)

func TestJournalGroupCommit(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	synctest.Test(t, func(t *testing.T) {
		g := core.NewTaskGroup(context.Background(), "journal", nil)
		started, release := make(chan struct{}), make(chan struct{})
		var writes atomic.Int32
		d.journal.write = func(f *os.File, b []byte) (int, error) {
			if writes.Add(1) == 1 {
				close(started)
				<-release
			}
			return f.Write(b)
		}
		must(t, d.StartJournalWriter(g))
		synctest.Wait()
		must(t, d.Edit("one", move(2)))
		must(t, d.Edit("two", move(3)))
		time.Sleep(99 * time.Millisecond)
		if d.PendingJournal() != 2 || writes.Load() != 0 {
			t.Fatal("early flush")
		}
		<-started
		// A stalled disk must not block reads, undo or a new edit.
		must(t, d.Undo())
		must(t, d.Edit("three", move(4)))
		time.Sleep(time.Second)
		if n, lag, err := d.JournalStatus(); n != 0 || !lag || err != nil {
			t.Fatal(n, lag, err)
		}
		close(release)
		synctest.Wait()
		if d.PendingJournal() != 2 {
			t.Fatal("lost edits behind in-flight write", d.PendingJournal())
		}
		time.Sleep(101 * time.Millisecond)
		synctest.Wait()
		if n, lag, err := d.JournalStatus(); n != 4 || lag || err != nil {
			t.Fatal(n, lag, err)
		}
		must(t, d.Edit("four", move(5)))
		must(t, g.Shutdown(time.Second))
		if d.PendingJournal() != 0 || writes.Load() != 5 {
			t.Fatal(writes.Load())
		}
	})
	must(t, d.Close())
	recovered := openRoom(t, a, root, true)
	if position(recovered) != 5 {
		t.Fatal("shutdown lost tail")
	}
	must(t, recovered.Undo())
	if position(recovered) != 4 {
		t.Fatal("wrong history")
	}
}

func TestJournalGroupRetry(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	synctest.Test(t, func(t *testing.T) {
		g := core.NewTaskGroup(context.Background(), "journal", nil)
		var full atomic.Bool
		full.Store(true)
		diskErr := errors.New("disk full")
		d.journal.write = func(f *os.File, b []byte) (int, error) {
			if full.Load() {
				n, _ := f.Write(b[:len(b)/2])
				return n, diskErr
			}
			return f.Write(b)
		}
		must(t, d.StartJournalWriter(g))
		synctest.Wait()
		must(t, d.Edit("drag", move(3)))
		time.Sleep(101 * time.Millisecond)
		synctest.Wait()
		if _, _, err := d.JournalStatus(); !errors.Is(err, diskErr) {
			t.Fatal(err)
		}
		if !errors.Is(d.Save(), diskErr) || !d.Dirty() {
			t.Fatal("false save")
		}
		must(t, d.Edit("move", move(4)))
		full.Store(false)
		time.Sleep(time.Second)
		synctest.Wait()
		if n, _, err := d.JournalStatus(); n != 2 || err != nil {
			t.Fatal(n, err)
		}
		must(t, d.Save())
		must(t, d.Close())
		must(t, g.Shutdown(time.Second))
	})
	recovered := openRoom(t, a, root, false)
	if position(recovered) != 4 {
		t.Fatal("partial record")
	}
	must(t, recovered.Undo())
	if position(recovered) != 3 {
		t.Fatal("lost first edit")
	}
}

// A group commit owns the first record while Save waits at its barrier.
// The second record must land in the same sealed file, the third in a new one.
func TestAutosaveRacesManualSave(t *testing.T) {
	a, root, _ := fixture(t)
	d := openRoom(t, a, root, false)
	g := core.NewTaskGroup(context.Background(), "rotate", nil)
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	d.journal.write = func(f *os.File, b []byte) (int, error) {
		if calls.Add(1) == 1 {
			close(started)
			<-release
		}
		return f.Write(b)
	}
	must(t, d.StartJournalWriter(g))
	must(t, d.Edit("one", move(2)))
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("no autosave")
	}
	must(t, d.Edit("two", move(3)))
	// The document thread owns Save. Only the disk gate opens in a task.
	must(t, g.Go("release", func(context.Context) error { time.Sleep(20 * time.Millisecond); close(release); return nil }))
	must(t, d.Save())
	if calls.Load() != 2 || len(d.journal.segments) != 1 || d.journal.segments[0].Count != 2 {
		t.Fatal("incomplete save")
	}
	sealed := readPart(t, d.journal.path)
	must(t, d.Edit("three", move(4)))
	must(t, d.Close())
	must(t, g.Shutdown(5*time.Second))
	if string(readPart(t, d.journal.path)) != string(sealed) {
		t.Fatal("autosave changed sealed segment")
	}
	d = openRoom(t, a, root, true)
	if position(d) != 4 || !d.Dirty() {
		t.Fatal("missing unsaved edit")
	}
	must(t, d.Undo())
	if position(d) != 3 || d.Dirty() {
		t.Fatal("wrong save position")
	}
	must(t, d.Close())
}
