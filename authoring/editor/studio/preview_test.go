package studio

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"image"
	"io/fs"
	"maps"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/gfx"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/store"
)

// screenOf projects p into the overlay's points, the inverse of viewport.ray.
func screenOf(v *viewport, r image.Rectangle, p vec) image.Point {
	eye := v.rotation().Rotate(vec{0, 0, v.distance}).Add(v.focus)
	q := v.rotation().Conjugate().Rotate(p.Sub(eye))
	k := float32(math.Tan(verticalFOV/2)) / float32(r.Dy())
	a, b := q[0]/-q[2]/k, q[1]/-q[2]/k
	return image.Pt(int(math.Round(float64((a+float32(r.Min.X+r.Max.X))/2))), int(math.Round(float64((float32(r.Min.Y+r.Max.Y)-b)/2))))
}

// TestSnappedMoveThenPlay drags a picked marker with grid snapping, enters
// Play, changes the running copy's transform, selection and material, and
// tries every document command. It then leaves Play by Stop, by a failing
// step, by a panicking step and by a crash. Each exit returns the authored
// scene digest the drag left, with the journal untouched, and one undo
// restores the exact transform the marker had when it was picked.
func TestSnappedMoveThenPlay(t *testing.T) {
	for _, exit := range []string{"stop", "error", "panic", "crash"} {
		t.Run(exit, func(t *testing.T) { snappedPlay(t, exit) })
	}
}

func snappedPlay(t *testing.T, exit string) {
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
	files := func(dir string) map[string]string {
		t.Helper()
		out := map[string]string{}
		must(filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(p)
			out[p] = string(data)
			return err
		}))
		return out
	}
	s := &studio{root: root, path: "marker.scene"}
	for _, suffix := range []string{"", ".meta"} {
		data, err := os.ReadFile(filepath.Join("../examples/minimal/scenes", s.path+suffix))
		must(err)
		must(os.WriteFile(filepath.Join(root, s.path+suffix), data, 0600))
	}
	must(s.Init(app()))
	size := logical(1920, 1200, 1.5)
	s.paint(size)
	r := viewportRect(size)
	snapshot := func(s *studio) []byte {
		t.Helper()
		data, err := s.scene.Document.Snapshot()
		must(err)
		return data
	}
	local := func(s *studio, id uuid.UUID) vec {
		t.Helper()
		for _, n := range s.nodes {
			if n.id == id {
				return n.local
			}
		}
		t.Fatal("missing marker", id)
		return vec{}
	}
	marker := uuid.MustParse("1269395b-d83c-464f-8ce8-1c42d19b59be")
	s.execute(platform.KeyN, true) // a second marker, at the origin
	other := s.current().id
	if other == marker || len(s.nodes) != 2 {
		t.Fatal("add", s.status)
	}

	// Pick the marker and drag it through off-grid positions.
	doc := s.scene.Document
	picked, revision := snapshot(s), doc.Revision()
	records, _, _ := doc.JournalStatus()
	s.pick(s.at(marker), false) // the handles of the other one reach over it
	s.hit(screenOf(&s.view, r, vec{1, 0, 0}), size, false)
	if s.current().id != marker || s.drag == nil {
		t.Fatal("did not pick the marker", s.current().name)
	}
	for _, p := range []vec{{1.4, 0, .2}, {2.6, 0, -.7}, {1.9, 0, .4}, {2.1, 0, .6}} {
		s.dragTo(screenOf(&s.view, r, p), size)
		at := s.current().local
		if at[0] != s.snap(at[0]) || at[2] != s.snap(at[2]) || at == (vec{1, 0, 0}) {
			t.Fatal("drag not snapped", p, at)
		}
		if !bytes.Equal(snapshot(s), picked) || doc.Revision() != revision {
			t.Fatal("drag edited the document before release")
		}
	}
	s.release()
	moved := snapshot(s)
	if n, _, _ := doc.JournalStatus(); n != records+1 || local(s, marker) != (vec{2, 0, .5}) {
		t.Fatal("release must commit one snapped edit", n-records, local(s, marker), s.status)
	}
	authored := sha256.Sum256(moved)
	journal := files(".engine/journal")
	session, err := os.ReadFile(project.SessionPath(root, s.path))
	must(err)

	// Play a copy and change it every way Studio and a script can.
	s.script = func(st world.Store, tick uint64) error {
		e, _ := st.Lookup(marker)
		st.Get(e, world.TransformComponentID).(*world.Transform).Position[1] += 1
		switch {
		case tick == 2 && exit == "error":
			return errors.New("marker script failed")
		case tick == 2 && exit == "panic":
			panic("marker script fault")
		}
		return nil
	}
	s.execute(keyPlay, false)
	if s.play == nil || s.current().id != marker {
		t.Fatal("Play", s.status)
	}
	running := s.play.World
	s.advance(1)
	s.execute(platform.KeyRight, false)
	st := s.play.Store()
	e, _ := st.Lookup(marker)
	mesh, err := st.Add(e, gfx.MeshInstanceComponentID)
	must(err)
	mesh.(*gfx.MeshInstance).Material = uuid.NewV4()
	if local(s, marker) != (vec{2.25, 1, .5}) {
		t.Fatal("running copy did not change", local(s, marker))
	}
	s.execute(platform.KeyTab, false)
	if s.current().id != other {
		t.Fatal("Play selection")
	}
	// Document commands are refused rather than applied to either world.
	for _, key := range []platform.Key{platform.KeyZ, platform.KeyY, platform.KeyS, platform.KeyN, platform.KeyTab} {
		s.execute(key, true)
		if !strings.Contains(s.status, "stop Play") || s.play == nil {
			t.Fatal("document command during Play", key, s.status)
		}
	}
	unchanged := func() {
		t.Helper()
		if sha256.Sum256(snapshot(s)) != authored || doc.Revision() != revision+1 || !doc.Dirty() || !maps.Equal(files(".engine/journal"), journal) {
			t.Fatal("Play reached the authored scene or its journal")
		}
	}
	unchanged()
	if now, err := os.ReadFile(project.SessionPath(root, s.path)); err != nil || !bytes.Equal(now, session) {
		t.Fatal("Play recorded its state in the recovery session", err)
	}

	switch exit {
	case "stop":
		s.execute(keyPlay, false)
		if !strings.HasPrefix(s.status, "Stopped") {
			t.Fatal("stop", s.status)
		}
	case "error", "panic":
		s.advance(3)
		cause := map[string]string{"error": "marker script failed", "panic": "marker script fault"}[exit]
		if !strings.HasPrefix(s.status, "Play failed") || !strings.Contains(s.status, cause) || strings.Contains(s.status, "\n") {
			t.Fatal("failure not reported", s.status)
		}
	case "crash":
		// Drop the app mid-Play, then relaunch with -recover.
		r := &studio{root: root, path: s.path, recover: true}
		must(r.Init(app()))
		if sha256.Sum256(snapshot(r)) != authored || r.current().id != marker || r.current().local != (vec{2, 0, .5}) {
			t.Fatal("recovery restored Play state", r.current().name, r.current().local)
		}
		r.execute(platform.KeyZ, true)
		if !bytes.Equal(snapshot(r), picked) || r.current().local != (vec{1, 0, 0}) {
			t.Fatal("one undo after recovery", r.status)
		}
		return
	}
	if s.play != nil || running.Alive() || s.drag != nil {
		t.Fatal("running copy survived", s.status)
	}
	unchanged()
	if local(s, marker) != (vec{2, 0, .5}) {
		t.Fatal("hierarchy still shows Play", local(s, marker))
	}

	// The editor is usable: one undo restores the picked transform exactly.
	s.execute(platform.KeyZ, true)
	if !bytes.Equal(snapshot(s), picked) || local(s, marker) != (vec{1, 0, 0}) {
		t.Fatal("one undo must restore the picked transform", local(s, marker), s.status)
	}
	s.execute(platform.KeyY, true)
	if sha256.Sum256(snapshot(s)) != authored {
		t.Fatal("redo", s.status)
	}
	s.script = nil
	s.execute(keyPlay, false)
	s.advance(2)
	s.execute(keyPlay, false)
	if s.play != nil || sha256.Sum256(snapshot(s)) != authored {
		t.Fatal("Play after the exit", s.status)
	}
}

// TestDragCancel ends drags without edits: Esc, a key and a release where
// the marker started.
func TestDragCancel(t *testing.T) {
	a := core.NewApp(store.NewPlugin(), previewTypes{})
	if err := a.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = a.Shutdown() }()
	s := &studio{root: t.TempDir(), path: "marker.scene"}
	for _, suffix := range []string{"", ".meta"} {
		data, err := os.ReadFile(filepath.Join("../examples/minimal/scenes", s.path+suffix))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(s.root, s.path+suffix), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Init(a); err != nil {
		t.Fatal(err)
	}
	size := logical(1280, 800, 1)
	s.paint(size)
	r := viewportRect(size)
	at := screenOf(&s.view, r, vec{1, 0, 0})
	for _, end := range []func(){
		func() { s.execute(platform.KeyEscape, false) },
		func() { s.execute(platform.KeyQ, false) },
		func() { s.dragTo(at, size); s.release() },
	} {
		s.hit(at, size, false)
		s.dragTo(screenOf(&s.view, r, vec{3, 0, 2}), size)
		if s.drag == nil || s.current().local != (vec{3, 0, 2}) {
			t.Fatal("drag", s.current().local, s.drag, s.status, s.view.yaw, s.view.focus)
		}
		end()
		if s.drag != nil || s.scene.Document.Dirty() || s.current().local != (vec{1, 0, 0}) {
			t.Fatal("ended drag left an edit", s.current().local, s.status)
		}
		s.release() // a late release does nothing
	}
}
