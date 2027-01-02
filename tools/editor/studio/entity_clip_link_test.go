package studio

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func TestEntityClipLink(t *testing.T) {
	e := partStudio(t)
	selectObjects(t, e, 3)
	original, err := e.scene.Document.Snapshot()
	logicCheck(t, err)
	open := func() *clipDesk { d, err := e.newEntityClip(); logicCheck(t, err); return d }
	d := open()
	d.seek(0)
	logicCheck(t, d.setKey([]byte("[3,4,5]"), false))
	d.save()
	logicCheck(t, e.sheet.enter("travel"))
	d = open()
	logicCheck(t, d.load("travel"))
	for _, r := range d.rows("") {
		if r.label == "Ping-pong" {
			r.do()
		}
	}
	d.seek(59)
	d.toggle()
	if !d.advance(d.start.Add(100*time.Millisecond)) || d.frame != 58 {
		t.Fatal("turnaround", d.frame)
	}
	d.toggle()
	d.toggle()
	if !d.advance(d.start.Add(100*time.Millisecond)) || d.frame != 55 {
		t.Fatal("resume changed direction", d.frame)
	}
	d.toggle()
	d.seek(20)
	d.toggle()
	if !d.advance(d.start.Add(100*time.Millisecond)) || d.frame != 23 {
		t.Fatal("seek retained return phase", d.frame)
	}
	d.pause()
	for _, r := range d.rows("") {
		if r.label == "Loop on start" {
			r.do()
			break
		}
	}
	if d.link() != "travel" || !d.playbackLink().PingPong || e.sheet != nil {
		t.Fatalf("failed to link %q %q", d.link(), d.s.problem)
	}
	p, err := e.scene.StartPreview(nil)
	logicCheck(t, err)
	logicCheck(t, p.Step())
	st := p.Store()
	h, _ := st.Lookup(worldtest.ID(3))
	if got := st.Get(h, world.TransformComponentID).(*world.Transform).Position; got != (vec{3, 4, 5}) {
		t.Fatal(got)
	}
	logicCheck(t, p.Stop())
	d = open()
	if !d.pingPong {
		t.Fatal("lost ping-pong mode")
	}
	logicCheck(t, d.load("travel"))
	file := filepath.Join(e.root, "animations", "travel.clip")
	data, err := os.ReadFile(file)
	logicCheck(t, err)
	logicCheck(t, os.WriteFile(file, append(data, '\n'), 0600))
	if err = d.attach(false, false); err == nil {
		t.Fatal("attached a modified file")
	}
	logicCheck(t, d.attach(false, true))
	if d.link() != "" {
		t.Fatal("still attached")
	}
	logicCheck(t, e.scene.Document.Undo())
	if d.link() != "travel" {
		t.Fatal("detach not undoable")
	}
	logicCheck(t, e.scene.Document.Undo())
	next, err := e.scene.Document.Snapshot()
	logicCheck(t, err)
	if !bytes.Equal(next, original) {
		t.Fatal("attachment changed scene after undo")
	}
}
