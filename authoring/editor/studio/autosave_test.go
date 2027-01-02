package studio

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

// heldAutosave is a Studio whose autosave writes in the background, as in
// its window, through a writer that waits for release.
type heldAutosave struct {
	*studio
	t       *testing.T
	root    string
	now     time.Time
	started chan struct{}
	mu      sync.Mutex
	gate    chan struct{} // the write in flight waits for it to close
	opened  bool
	timeout atomic.Bool // the watchdog let a write go
}

func newHeldAutosave(t *testing.T) *heldAutosave {
	t.Helper()
	root := sampleProject(t)
	if err := os.CopyFS(root, os.DirFS("../panels/character/testdata")); err != nil {
		t.Fatal(err)
	}
	opts := DefaultSettings()
	opts.Autosave = true
	e := settingsProject(t, root, "scenes/marker.scene,scenes/platform.scene", opts)
	g := core.NewTaskGroup(context.Background(), "writers", nil)
	if err := e.startWriters(g); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := g.Shutdown(5 * time.Second); err != nil {
			t.Error(err)
		}
	})
	h := &heldAutosave{studio: e, t: t, root: root, now: time.Now(), started: make(chan struct{}, 4), gate: make(chan struct{})}
	e.writeSave = func(p *document.SavePlan) error {
		h.mu.Lock()
		gate := h.gate
		h.mu.Unlock()
		h.started <- struct{}{}
		// A frame that blocked on the write would hang the test: let
		// it go after a while and fail instead.
		select {
		case <-gate:
		case <-time.After(10 * time.Second):
			h.timeout.Store(true)
		}
		return p.Write()
	}
	return h
}

// release lets the write in flight end, after delay.
func (h *heldAutosave) release(delay time.Duration) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.opened {
		return
	}
	h.opened = true
	gate := h.gate
	time.AfterFunc(delay, func() { close(gate) })
}

func (h *heldAutosave) read(name string) []byte {
	h.t.Helper()
	b, err := os.ReadFile(filepath.Join(h.root, name))
	if err != nil {
		h.t.Fatal(err)
	}
	return b
}

// start runs the frames that begin an autosave and checks that the last
// one returned while the write is held back.
func (h *heldAutosave) start() {
	h.t.Helper()
	h.mu.Lock()
	if h.opened {
		h.gate, h.opened = make(chan struct{}), false
	}
	h.mu.Unlock()
	h.autoSave(h.now, true)
	h.now = h.now.Add(10 * time.Minute)
	h.autoSave(h.now, false)
	if h.saving == nil {
		h.t.Fatal("no autosave in flight:", h.status)
	}
	select {
	case <-h.started:
	case <-time.After(5 * time.Second):
		h.t.Fatal("the write never started")
	}
	if h.timeout.Load() {
		h.t.Fatal("the autosave frame waited for the write")
	}
}

// finish lets the write end and runs frames until Studio accepts it.
func (h *heldAutosave) finish() {
	h.t.Helper()
	h.release(0)
	for deadline := time.Now().Add(5 * time.Second); h.saving != nil; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) {
			h.t.Fatal("the autosave never finished")
		}
		h.autoSave(h.now, false)
	}
}

func TestAutosaveWritesOffTheUIThread(t *testing.T) {
	h := newHeldAutosave(t)
	marker := h.open[0].Document
	h.execute(platform.KeyN, true)
	prepared, err := marker.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	h.start()
	// Edits go on while the write is held back, and frames keep running.
	h.execute(platform.KeyN, true)
	h.autoSave(h.now, false)
	if h.saving == nil {
		t.Fatal("accepted a write that has not ended")
	}
	h.finish()
	if !bytes.Equal(h.read("scenes/marker.scene"), prepared) {
		t.Fatal("did not save the scene as it was when the autosave started")
	}
	if !marker.Dirty() || strings.HasPrefix(h.status, "Autosave paused") {
		t.Fatal("an edit made during the write was taken for saved:", marker.Dirty(), h.status)
	}
	// The next round saves the rest.
	h.start()
	h.finish()
	now, err := marker.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if h.unsaved() || h.status != "All changes saved" || !bytes.Equal(h.read("scenes/marker.scene"), now) {
		t.Fatal("second round:", h.unsaved(), h.status)
	}
}

func TestAutosaveExplicitSaveWaits(t *testing.T) {
	h := newHeldAutosave(t)
	h.execute(platform.KeyN, true)
	h.start()
	h.execute(platform.KeyN, true)
	h.release(20 * time.Millisecond)
	h.execute(platform.KeyS, true)
	if h.saving != nil || h.unsaved() {
		t.Fatal("Ctrl+S during an autosave:", h.status)
	}
	data, err := h.open[0].Document.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(h.read("scenes/marker.scene"), data) {
		t.Fatal("Ctrl+S did not save the last edit")
	}
}

func TestAutosaveQuitWaits(t *testing.T) {
	h := newHeldAutosave(t)
	h.execute(platform.KeyN, true)
	h.start()
	h.deferClose()
	h.release(20 * time.Millisecond)
	if !h.finishClose() || h.saving != nil || h.closing != nil {
		t.Fatal("quit did not wait for the autosave:", h.status)
	}
	data, err := h.open[0].Document.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(h.read("scenes/marker.scene"), data) {
		t.Fatal("quit before the autosave was on disk")
	}
}

func TestAutosaveFailurePauses(t *testing.T) {
	h := newHeldAutosave(t)
	h.execute(platform.KeyN, true)
	h.start()
	if err := os.Remove(filepath.Join(h.root, "scenes/marker.scene")); err != nil {
		t.Fatal(err)
	}
	h.finish()
	if !strings.HasPrefix(h.status, "Autosave paused") || !h.open[0].Document.Dirty() {
		t.Fatal(h.status)
	}
	if _, err := os.Stat(filepath.Join(h.root, "scenes/marker.scene")); err == nil {
		t.Fatal("the failed autosave wrote the scene")
	}
}

// A change on disk needs the merge, which runs on the UI thread as
// before: a conflict pauses autosave, and Ctrl+S asks about it.
func TestAutosaveConflict(t *testing.T) {
	h := newHeldAutosave(t)
	before := h.read("scenes/marker.scene")
	h.execute(platform.KeyRight, false)
	if mine, _ := h.open[0].Document.Snapshot(); bytes.Equal(mine, before) {
		t.Fatal("no edit to the marker")
	}
	external := bytes.Replace(before, []byte("[1, 0, 0]"), []byte("[9, 0, 0]"), 1)
	if err := os.WriteFile(filepath.Join(h.root, "scenes/marker.scene"), external, 0600); err != nil {
		t.Fatal(err)
	}
	h.start()
	h.finish()
	if !strings.HasPrefix(h.status, "Autosave paused") || !strings.Contains(h.status, "conflict") {
		t.Fatal(h.status)
	}
	if !bytes.Equal(h.read("scenes/marker.scene"), external) {
		t.Fatal("autosave overwrote the change on disk")
	}
	h.execute(platform.KeyS, true)
	if h.conflict == nil || !strings.HasPrefix(h.status, "Disk changed") {
		t.Fatal("Ctrl+S did not ask about the conflict:", h.status)
	}
}
