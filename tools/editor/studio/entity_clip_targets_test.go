package studio

import (
	"testing"

	"github.com/trogonengine/trogon/foundation/core/contracts/world"
	"github.com/trogonengine/trogon/foundation/core/contracts/world/worldtest"
)

func TestEntityClipTargets(t *testing.T) {
	e := partStudio(t)
	open := func(id int) *clipDesk {
		selectObjects(t, e, id)
		d, err := e.newEntityClip()
		logicCheck(t, err)
		return d
	}
	d := open(1)
	logicCheck(t, d.setKey([]byte("[1,2,3]"), false))
	d.chooseField()
	clipChoice(t, e, "gfx.light.intensity")
	clipChoice(t, e, "Animation target")
	clipChoice(t, e, "New target")
	logicCheck(t, e.sheet.enter("door"))
	logicCheck(t, d.setKey([]byte("[4,5,6]"), false))
	if d.newTarget("door") == nil || len(d.clip.Targets) != 1 {
		t.Fatal("duplicate target")
	}
	clipChoice(t, e, "Gameplay cues")
	clipChoice(t, e, "Add cue")
	logicCheck(t, e.sheet.enter("bell"))
	if len(d.clip.Cues) != 0 || len(d.cues()) != 1 {
		t.Fatal("shared cues")
	}
	d.save()
	logicCheck(t, e.sheet.enter("gate"))
	d = open(1)
	logicCheck(t, d.load("gate"))
	logicCheck(t, d.attach(true, false))
	d = open(3)
	logicCheck(t, d.load("gate"))
	if d.targetName() != "door" {
		t.Fatal("did not find the compatible target")
	}
	if err := d.switchTarget(0); err == nil || d.targetName() != "door" {
		t.Fatal("accepted missing component")
	}
	logicCheck(t, d.attach(true, false))
	d = open(3)
	logicCheck(t, d.load("gate"))
	if d.targetName() != "door" || d.playbackLink().Target.String() != "door" {
		t.Fatal("lost binding")
	}
	e.closeSheet()
	p, err := e.scene.StartPreview(nil)
	logicCheck(t, err)
	defer p.Stop()
	logicCheck(t, p.Step())
	for id, want := range map[int]vec{1: {1, 2, 3}, 3: {4, 5, 6}} {
		h, _ := p.Store().Lookup(worldtest.ID(id))
		if pos := p.Store().Get(h, world.TransformComponentID).(*world.Transform).Position; pos != want {
			t.Fatal(id, pos)
		}
	}
	if events := p.Animations.Events(); len(events) != 1 || events[0].Entity != worldtest.ID(3) {
		t.Fatal(events)
	}
}
