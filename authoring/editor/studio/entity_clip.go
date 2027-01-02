package studio

import (
	"errors"
	"fmt"
	"strings"

	"github.com/trogonengine/trogon/actors/animation/entity"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/world"
)

func (e *studio) canAnimateObject() error {
	if e.flat || e.design.on || e.char.on {
		return errors.New("open the 3D scene first")
	}
	if err := e.canEditObjects(); err != nil {
		return err
	}
	if len(e.selection()) != 1 {
		return errors.New("select one object")
	}
	return nil
}

func (e *studio) newEntityClip() (*clipDesk, error) {
	if err := e.canAnimateObject(); err != nil {
		return nil, err
	}
	edit, err := e.transformSelection()
	if err != nil {
		return nil, err
	}
	d := &clipDesk{e: e, edit: edit, ghosts: true}
	d.pingPong = d.playbackLink().PingPong
	pos := core.Vec3Value(edit.roots[0].from.Position)
	d.clip = entity.Clip{FPS: 30, Frames: 61, Tracks: []entity.Track{{Component: "world.transform", Field: "position", Keys: []entity.Key{{Value: world.AppendJSONValue(nil, pos)}}}}}
	if err := d.bind(); err != nil {
		return nil, err
	}
	s := &sheet{name: "entity-clip", title: "Object animation", note: "Drag keys in the view. Space plays.", side: true, chart: 40}
	d.s = s
	s.rows = d.rows
	s.paintChart = d.paint
	s.stroke = d.stroke
	s.key = d.key
	s.animate = d.advance
	s.leavePreview = func() { e.refresh(edit.roots[0].id); e.redraw() }
	e.artSheet(s, func() bool { d.pause(); return d.changed }, d.save, d.restore)
	d.clipboardShortcuts()
	return d, nil
}

func (d *clipDesk) ask(label, value, note string, fn func(string) error) {
	d.pause()
	back := func() { d.e.showSheet(d.s); d.preview() }
	d.e.showSheet(&sheet{name: "entity-key", title: label, note: note, ask: label, text: value, done: "Apply", back: back, dismiss: back, enter: func(input string) error {
		if err := fn(strings.TrimSpace(input)); err != nil {
			return err
		}
		back()
		return nil
	}})
}

func (d *clipDesk) save() {
	d.pause()
	write := func(name string) error {
		if err := d.file.Save(d.e.root, name, d.clip, d.e.store().Types()); err != nil {
			return err
		}
		d.changed = false
		d.e.status = "Saved animations/" + name + ".clip"
		d.e.closeSheet()
		return nil
	}
	if d.file.Name() != "" {
		if err := write(d.file.Name()); err != nil {
			d.s.problem = sentence(err)
		}
		return
	}
	back := func() { d.e.showSheet(d.s); d.preview() }
	d.e.showSheet(&sheet{name: "save-clip", title: "Save object animation", ask: "Clip name", note: "Saved in animations/", done: "Save", back: back, dismiss: back, enter: write})
}

func (d *clipDesk) load(name string) error {
	if d.changed {
		return errors.New("save or discard your edits before opening another clip")
	}
	a, c, err := project.OpenAnimation(d.e.root, name)
	if err != nil {
		return err
	}
	previous := d.clipState
	d.clipState = clipState{clip: c}
	link := d.playbackLink()
	if link.Clip.String() == name && link.Target.String() != "" {
		for i, t := range c.Targets {
			if t.Name == link.Target.String() {
				d.slot = i + 1
				break
			}
		}
		if d.slot == 0 {
			d.clipState = previous
			return fmt.Errorf("missing animation target %q", link.Target.String())
		}
	}
	err = d.bind()
	if err != nil && link.Clip.String() != name {
		// A second object may lack components used only by Main.
		for i := range c.Targets {
			if d.switchTarget(i+1) == nil {
				err = nil
				break
			}
		}
	}
	if err != nil {
		d.clipState = previous
		return err
	}
	d.file, d.undo, d.redo = a, nil, nil
	d.variations, d.comparing = nil, nil
	d.preview()
	return nil
}

func (d *clipDesk) apply() error {
	if d.e.scene.Document.Revision() != d.edit.revision || d.e.conflict != nil || d.e.play != nil {
		return errors.New("the scene changed. Reopen the clip first")
	}
	if err := d.e.scene.Document.Edit("Apply animation pose", d.fields(float64(d.frame))...); err != nil {
		return err
	}
	d.edit.revision = d.e.scene.Document.Revision()
	d.e.status = fmt.Sprintf("Applied frame %d to the selected object", d.frame)
	return nil
}
