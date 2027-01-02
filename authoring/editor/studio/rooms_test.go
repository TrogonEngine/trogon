package studio

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/merge"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/store"
)

func TestCompletedConflictPromptAfterSaveError(t *testing.T) {
	e := &studio{}
	e.conflict = &document.Conflict{
		Fields:     []merge.Conflict{{Path: "x"}},
		Resolution: document.Resolution{Choices: map[string]merge.Side{"x": merge.Ours}},
	}
	e.fail(document.ErrExternal)
	e.choose(platform.KeyA, false)
	if e.conflict != nil || e.status != document.ErrExternal.Error() {
		t.Fatal("completed prompt remained active or masked the save failure")
	}
}

// TestInterruptedStudioSession edits two scenes, adding and moving markers
// in each, and drops the app unsaved, as a crash would. Relaunching with
// -recover and only the first scene reopens both, the second in front,
// with each scene's markers and selection and one undo history across
// them. When the second scene also changed on disk, the relaunch asks for
// a choice first and writes nothing until it gets one. In "background" the
// journals and the session are written off the UI thread, as in the
// window, and the app drops after its writers have stopped.
func TestInterruptedStudioSession(t *testing.T) {
	for _, mode := range []string{"history", "conflict", "background"} {
		t.Run(mode, func(t *testing.T) { interruptStudio(t, mode) })
	}
}

func interruptStudio(t *testing.T, mode string) {
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	app := func() *core.App {
		a := core.NewApp(store.NewPlugin(), previewTypes{})
		must(a.Start())
		t.Cleanup(func() { _ = a.Shutdown() })
		return a
	}
	root := t.TempDir()
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, name))
		must(err)
		return data
	}
	scene, err := os.ReadFile("../examples/minimal/scenes/marker.scene")
	must(err)
	meta, err := os.ReadFile("../examples/minimal/scenes/marker.scene.meta")
	must(err)
	must(os.WriteFile(filepath.Join(root, "a.scene"), scene, 0600))
	must(os.WriteFile(filepath.Join(root, "a.scene.meta"), meta, 0600))
	beacon := bytes.ReplaceAll(scene, []byte("1269395b-d83c-464f-8ce8"), []byte("2269395b-d83c-464f-8ce8"))
	must(os.WriteFile(filepath.Join(root, "b.scene"), bytes.ReplaceAll(beacon, []byte("Marker"), []byte("Beacon")), 0600))
	must(os.WriteFile(filepath.Join(root, "b.scene.meta"), bytes.ReplaceAll(meta, []byte("cc767f86"), []byte("dc767f86")), 0600))
	baseA, baseB := read("a.scene"), read("b.scene")

	s := &studio{root: root, path: "a.scene,b.scene"}
	must(s.Init(app()))
	writers := core.NewTaskGroup(context.Background(), "writers", nil)
	if mode == "background" {
		must(s.startWriters(writers))
	}
	type state struct {
		nodes  [2][]node
		scenes [2][]byte
	}
	capture := func(s *studio) state {
		t.Helper()
		var st state
		for i, r := range s.open {
			data, err := r.Document.Snapshot()
			must(err)
			st.scenes[i] = data
			if r == s.scene {
				st.nodes[i] = slices.Clone(s.nodes)
			}
		}
		return st
	}
	same := func(a, b [2][]byte) bool { return bytes.Equal(a[0], b[0]) && bytes.Equal(a[1], b[1]) }
	states := []state{capture(s)}
	s.execute(platform.KeyN, true) // a: add a second marker, selected
	states = append(states, capture(s))
	s.execute(platform.KeyRight, false)
	states = append(states, capture(s))
	pickedA := s.current().id
	s.execute(platform.KeyTab, true) // to b
	if s.scene.Path != "b.scene" {
		t.Fatal("Ctrl+Tab", s.scene.Path)
	}
	s.execute(platform.KeyRight, false)
	states = append(states, capture(s))
	s.execute(platform.KeyN, true)
	s.execute(platform.KeyTab, false) // select the first beacon again
	states = append(states, capture(s))
	pickedB := s.current().id
	if len(s.nodes) != 2 || s.current().local[0] != 1.25 {
		t.Fatal("edits in b", s.nodes, s.status)
	}
	if mode == "conflict" {
		// Someone else moves the original beacon, unaware of our edits.
		must(os.WriteFile(filepath.Join(root, "b.scene"), bytes.Replace(baseB, []byte("[1, 0, 0]"), []byte("[9, 0, 0]"), 1), 0600))
	}
	// Drop the app and its documents without saving or closing anything.
	must(writers.Shutdown(time.Second))

	r := &studio{root: root, path: "a.scene", recover: true}
	must(r.Init(app()))
	if len(r.open) != 2 || r.scene.Path != "b.scene" || r.current().id != pickedB {
		t.Fatal("lost the scene in front or its selection", r.scene.Path, r.status)
	}
	final := states[len(states)-1]
	if got := capture(r); !same(got.scenes, final.scenes) || !slices.Equal(r.nodes, final.nodes[1]) {
		t.Fatal("recovered scenes or hierarchy differ")
	}
	if mode == "conflict" {
		disk := read("b.scene")
		if r.conflict == nil || !strings.Contains(r.status, "Disk changed b.scene") || !strings.Contains(r.status, "[9,0,0]") {
			t.Fatal("the disk change was not put to a choice", r.status)
		}
		r.execute(platform.KeyRight, false)
		r.execute(platform.KeyS, true)
		if got := capture(r); !same(got.scenes, final.scenes) || r.conflict == nil {
			t.Fatal("edited or saved while a choice was open", r.status)
		}
		r.execute(platform.KeyEscape, false)
		if r.conflict != nil || !bytes.Equal(read("a.scene"), baseA) || !bytes.Equal(read("b.scene"), disk) {
			t.Fatal("Esc must keep both versions", r.status)
		}
		r.execute(platform.KeyS, true)
		if r.conflict == nil || !bytes.Equal(read("a.scene"), baseA) {
			t.Fatal("saved without a choice", r.status)
		}
		// Force a save failure after the last decision. Ctrl+S should
		// retry with the same choices once the missing file returns.
		path := filepath.Join(root, "a.scene")
		must(os.Rename(path, path+".away"))
		r.execute(platform.Key2, false) // keep the disk's position
		if r.conflict != nil || len(r.decisions) == 0 || r.failed == "" || !bytes.Equal(read("b.scene"), disk) {
			t.Fatal("failed save lost decisions or left the prompt open", r.status)
		}
		must(os.Rename(path+".away", path))
		r.execute(platform.KeyS, true)
		saved := read("b.scene")
		if r.conflict != nil || !bytes.Contains(saved, []byte("[9, 0, 0]")) || !bytes.Contains(saved, []byte("Empty 2")) ||
			!bytes.Equal(read("a.scene"), final.scenes[0]) || slices.ContainsFunc(r.open, func(s *project.Scene) bool { return s.Document.Dirty() }) {
			t.Fatalf("choice did not save both scenes: %s\n%s", r.status, saved)
		}
		return
	}
	r.execute(platform.KeyTab, true)
	if r.scene.Path != "a.scene" || r.current().id != pickedA {
		t.Fatal("lost the selection in a", r.current())
	}
	r.execute(platform.KeyTab, true)
	// Undo crosses scenes in commit order and brings each to the front.
	for i := len(states) - 2; i >= 0; i-- {
		r.execute(platform.KeyZ, true)
		front := map[bool]string{true: "b.scene", false: "a.scene"}[i >= 2]
		if got := capture(r); !same(got.scenes, states[i].scenes) || r.scene.Path != front {
			t.Fatalf("undo to step %d: %s in front, %s", i, r.scene.Path, r.status)
		}
	}
	for i := 1; i < len(states); i++ {
		r.execute(platform.KeyY, true)
		if got := capture(r); !same(got.scenes, states[i].scenes) {
			t.Fatalf("redo to step %d: %s", i, r.status)
		}
	}
	r.execute(platform.KeyS, true)
	if !bytes.Equal(read("a.scene"), final.scenes[0]) || !bytes.Equal(read("b.scene"), final.scenes[1]) {
		t.Fatal("save after recovery", r.status)
	}
}
