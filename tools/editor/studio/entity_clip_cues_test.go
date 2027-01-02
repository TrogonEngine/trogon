package studio

import (
	"github.com/trogonengine/trogon/actors/animation/entity"
	"testing"
)

func clipChoice(t *testing.T, e *studio, label string) {
	t.Helper()
	for _, r := range e.sheet.rows("") {
		if r.label == label && r.do != nil {
			e.runRow(r)
			return
		}
	}
	t.Fatalf("missing %s in %s", label, e.sheet.name)
}

func TestEntityClipCues(t *testing.T) {
	e := partStudio(t)
	selectObjects(t, e, 3)
	d, err := e.newEntityClip()
	logicCheck(t, err)
	d.seek(5)
	choose := func(label string) { clipChoice(t, e, label) }
	choose("Gameplay cues")
	choose("Add cue")
	logicCheck(t, e.sheet.enter("footstep"))
	choose("Gameplay cues")
	choose("footstep")
	choose("Arguments")
	if e.sheet.enter("{") == nil {
		t.Fatal("invalid arguments accepted")
	}
	logicCheck(t, e.sheet.enter(`{"volume":0.5}`))
	choose("Ping-pong")
	choose("Gameplay cues")
	choose("footstep")
	choose("Also on return")
	trace := d.bound.Trace(entity.Playback{PingPong: true})
	if len(trace) != 2 || !trace[1].Reverse || trace[1].Frame != 5 || trace[0].Args != `{"volume":0.5}` {
		t.Fatal(trace)
	}
	choose("Gameplay cues")
	choose("footstep")
	choose("Delete cue")
	if len(d.clip.Cues) != 0 {
		t.Fatal("delete")
	}
	d.restore(false)
	if len(d.clip.Cues) != 1 || !d.clip.Cues[0].OnReturn {
		t.Fatal("undo")
	}
	e.paint(testSize)
}
