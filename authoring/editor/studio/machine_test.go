package studio

import (
	"crypto/sha256"
	"fmt"
	"image"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	anim "github.com/trogonengine/trogon/actors/animation"
	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
)

func machineClick(a author, field string) {
	a.t.Helper()
	a.s.paint(a.size)
	for _, b := range a.s.buttons {
		if b.field == "machine/"+field && !b.disabled {
			a.t.Log(field, b.bounds)
			a.s.hit(b.bounds.Min.Add(image.Pt(4, 4)), a.size, false)
			a.s.paint(a.size)
			return
		}
	}
	a.t.Fatal("missing action", field)
}

func TestMachinePreview(t *testing.T) {
	a := hopTimeline(t)
	a.key(platform.KeyEscape, false, 1)
	s, c := a.s, &a.s.char
	before := c.ed.Preset().Clone()
	n := c.ed.Records()
	machineClick(a, "open")
	v := c.machine
	if v == nil || v.problem != "" || !s.busy() {
		t.Fatal(v, s.status)
	}
	machineClick(a, "state/2")
	a.nudge("machine/clip", 1, 1)
	if v.States[2].Line != "greet" {
		t.Fatal(v.States)
	}
	for _, b := range s.buttons {
		if !strings.HasPrefix(b.field, "machine/") {
			t.Fatal("foreign control", b)
		}
		if b.step > 0 || b.field == "machine/capture" {
			t.Log(b.field, b.bounds)
		}
	}
	a.key(platform.KeyRight, false, 1)
	pixels := func() [32]byte { return sha256.Sum256(c.mesh.img.Pix) }
	idle := pixels()
	a.nudge("machine/value/0", 1, 2)
	a.nudge("machine/value/1", 1, 1)
	a.key(platform.KeyRight, false, 3)
	if !strings.Contains(v.status(), "jump set") || !strings.Contains(v.clock(), "fade 3 of 6") || idle == pixels() {
		t.Fatal(v.status())
	}
	jump := pixels()
	machineClick(a, "capture")
	saved := *v.Saved
	a.key(platform.KeySpace, false, 1)
	s.advance(42)
	if v.marker != "Marker 1 at tick 32" || v.preview.Graph.Current(&v.preview.State) != "run" {
		t.Fatal(v.status())
	}
	end := v.preview.Checkpoint
	machineClick(a, "restore")
	if jump != pixels() || saved != v.preview.Checkpoint || v.running {
		t.Fatal("wrong restored frame", v.status())
	}
	a.key(platform.KeyRight, false, 42)
	if end != v.preview.Checkpoint || v.marker != "Marker 1 at tick 32" {
		t.Fatal("replay", v.status())
	}
	if !reflect.DeepEqual(before, c.ed.Preset()) || n != c.ed.Records() {
		t.Fatal("leaked draft")
	}
	machineClick(a, "apply")
	if c.machine != nil || c.ed.Records() != n+1 {
		t.Fatal("apply", v.problem)
	}
	a.key(platform.KeyS, true, 1)
	data, err := os.ReadFile(filepath.Join(s.root, c.ed.Path()))
	if err != nil {
		t.Fatal(err)
	}
	p, err := character.Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	asm, err := character.Assemble(os.DirFS(s.root), p)
	if err != nil {
		t.Fatal(err)
	}
	play, err := p.Machine.Preview(p, asm)
	if err != nil || play.Checkpoint != saved {
		t.Fatal(err)
	}
	p.Machine.Saved.State.Heads[1].Length++
	if _, err := character.Assemble(os.DirFS(s.root), p); err == nil {
		t.Fatal("accepted damaged checkpoint")
	}
	a.key(platform.KeyZ, true, 1)
	if !reflect.DeepEqual(before, c.ed.Preset()) {
		t.Fatal("undo")
	}
	a.key(platform.KeyY, true, 1)
	a.key(platform.KeyG, false, 1)
	if jump != pixels() || c.machine.preview.Checkpoint != saved {
		t.Fatal("redo")
	}
	a.key(platform.KeyEscape, false, 1)
	if err := c.ed.Edit("Edit a clip", func(p *character.Preset) error {
		p.Lines[0].Clip.Channels[0].Step = true
		return nil
	}); err != nil || c.ed.Preset().Machine.Saved != nil {
		t.Fatal("stale checkpoint", err)
	}
}

func TestMachineDraft(t *testing.T) {
	a := openCharacterForTest(t, "mesh.character")
	c := &a.s.char
	a.key(platform.KeyG, false, 1)
	v := c.machine
	click := func(id string) { machineClick(a, id) }
	plus := func(id string) { a.nudge("machine/"+id, 1, 1) }
	click("new-state")
	if !strings.Contains(v.problem, "cannot be reached") {
		t.Fatal(v.problem)
	}
	a.key(platform.KeyEnter, false, 1)
	if c.machine == nil || c.ed.Dirty() {
		t.Fatal("applied unreachable state")
	}
	click("rename-state")
	c.draft.insert("jump")
	a.key(platform.KeyEnter, false, 1)
	if c.draft == nil || c.draft.problem == "" {
		t.Fatal("accepted duplicate")
	}
	a.key(platform.KeyA, true, 1)
	c.draft.insert("dash")
	a.key(platform.KeyEnter, false, 1)
	click("new-edge")
	plus("from")
	a.nudge("machine/to", -1, 1)
	click("new-condition")
	plus("threshold")
	plus("fade")
	plus("interrupt")
	plus("exit")
	plus("priority")
	tr := v.Transitions[v.edge]
	if v.problem != "" || tr.To != "dash" || tr.From != "" || tr.Exit != 2 || tr.Fade != 1 || tr.Interrupt != anim.InterruptSource || tr.When[0].Value != .1 || v.edge != 0 {
		t.Fatal(tr, v.problem)
	}
	click("rename-input")
	c.draft.insert("velocity")
	a.key(platform.KeyEnter, false, 1)
	if tr.When[0].Param != "velocity" || v.Transitions[2].When[0].Param != "velocity" {
		t.Fatal("references")
	}
	click("new-input")
	plus("kind")
	plus("default")
	click("new-condition")
	plus("operator")
	if v.Transitions[0].When[1].Op != anim.Unset {
		t.Fatal(v.Transitions)
	}
	for _, size := range []image.Point{{960, 600}, {1280, 800}} {
		a.s.paint(size)
		for i, b := range a.s.buttons {
			if !b.bounds.In(image.Rect(0, topH, size.X, size.Y-footH)) {
				t.Error(size, b.field, b.bounds)
			}
			for _, prev := range a.s.buttons[:i] {
				if prev.bounds.Overlaps(b.bounds) {
					t.Fatal(fmt.Sprint("overlap ", b.field, b.bounds, prev.field, prev.bounds))
				}
			}
		}
	}
	click("drop-condition")
	click("drop-input")
	click("drop-state")
	click("cancel")
	if c.machine != nil || c.ed.Dirty() {
		t.Fatal("leaked draft")
	}
}
