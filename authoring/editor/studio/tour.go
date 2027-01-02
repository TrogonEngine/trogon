package studio

import (
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"
	"uuid"

	"github.com/go-gl/mathgl/mgl32"
	"github.com/trogonengine/trogon/authoring/editor/workspace/document"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// The tour is a card in the 3D view that asks for one thing at a time. It
// only watches: a step is over when the person did it, and everything else in
// Studio goes on working.
type tour struct {
	on   bool
	step int // len(tourSteps) once all are done
	from tourMark
}

// A tourMark is how things were when a step began.
type tourMark struct {
	scene      *project.Scene
	yaw, pitch float32
	revision   uint64
	places     map[uuid.UUID]mgl32.Vec3
}

const (
	tourTurn = iota
	tourAdd
	tourMove
	tourValue
	tourPlay
)

var tourSteps = [...]string{tourTurn: "Turn the view", tourAdd: "Add an object", tourMove: "Move it", tourValue: "Change a value", tourPlay: "Press Play"}

// greet starts the tour when Studio opens for the first time.
func (e *studio) greet() {
	if e.apply != nil && !e.options().TourDone && !e.start && e.resume == nil && e.canTour() == nil && !e.design.on && !e.char.on && !e.flat {
		e.tour = tour{on: true, from: e.tourMark()}
	}
}

func (e *studio) canTour() error {
	switch {
	case e.program != nil:
		return errors.New("this scene comes from code")
	case e.play != nil || e.game.host != nil || e.design.live != nil:
		return errors.New("stop Play first")
	case e.scene == nil:
		return errors.New("open a scene first")
	}
	return nil
}

// startTour begins at the first step, in the 3D view.
func (e *studio) startTour() {
	if e.design.on || e.char.on || e.flat {
		e.show(0)
	}
	e.tour = tour{on: true, from: e.tourMark()}
	e.painted = image.Point{}
}

// endTour takes the card away. Studio does not show it by itself again.
func (e *studio) endTour() {
	e.tour = tour{}
	e.painted = image.Point{}
	if s := e.personal(); e.apply != nil && !s.TourDone {
		s.TourDone = true
		e.change(s)
	}
	e.status = "Tour closed    /    The Studio menu shows it again"
}

func (e *studio) tourMark() tourMark {
	m := tourMark{scene: e.scene, yaw: e.view.yaw, pitch: e.view.pitch, places: map[uuid.UUID]mgl32.Vec3{}}
	if e.scene != nil {
		m.revision = e.scene.Document.Revision()
	}
	for _, n := range e.nodes {
		if n.key == "" {
			m.places[n.id] = n.local
		}
	}
	return m
}

func (e *studio) nextTourStep() {
	e.tour.step = min(len(tourSteps), e.tour.step+1)
	e.tour.from = e.tourMark()
	e.painted = image.Point{}
}

// stepTour runs between frames and looks whether the step was done.
func (e *studio) stepTour() {
	t := &e.tour
	if !t.on || t.step == len(tourSteps) {
		return
	}
	if t.from.scene != e.scene {
		t.from = e.tourMark()
		return
	}
	if t.step == tourPlay {
		if e.play != nil || e.game.host != nil {
			e.nextTourStep()
		}
		return
	}
	if e.play != nil || e.game.host != nil || e.drag != nil || e.look != nil {
		return
	}
	if t.step == tourTurn {
		if abs(e.view.yaw-t.from.yaw)+abs(e.view.pitch-t.from.pitch) > .1 {
			e.nextTourStep()
		}
		return
	}
	doc := e.scene.Document
	if doc.Revision() == t.from.revision {
		return
	}
	undo, redo, err := document.Steps([]*document.Document{doc}, 1)
	if err != nil || len(redo) > 0 || len(undo) == 0 {
		t.from = e.tourMark() // an undo is not the step
		return
	}
	done := t.step == tourValue && strings.HasPrefix(undo[0].Label, "Set ")
	for _, n := range e.nodes {
		if n.key != "" {
			continue
		}
		was, old := t.from.places[n.id]
		done = done || t.step == tourAdd && !old || t.step == tourMove && old && was != n.local
	}
	if done {
		e.nextTourStep()
	} else {
		t.from = e.tourMark()
	}
}

func abs(v float32) float32 { return max(v, -v) }

// tourText is what the card asks for, with the keys that work now.
func (e *studio) tourText() string {
	if e.flat && e.tour.step < tourPlay {
		return "This tour is about the 3D view. Choose 3D at the top to go on."
	}
	switch e.tour.step {
	case tourTurn:
		return "Hold the right mouse button in the view and drag. " + e.tourKeys("view.turnleft", "view.turnright") + " turn it too."
	case tourAdd:
		return "Click Add object on the left, or press " + e.tourKeys("add.open") + ". Then choose Cube."
	case tourMove:
		return "Drag the object, or pull one of its coloured arrows."
	case tourValue:
		if e.none() {
			return "Click an object first. Its values show on the right."
		}
		return "On the right, click a number or a colour and set a new one."
	case tourPlay:
		return "Press Play at the top, or " + e.tourKeys("play.toggle") + ". It runs a copy, so your scene stays as it is."
	}
	return "You know the basics now. Press ? to see every shortcut. The ? beside a panel's name opens its manual page."
}

func (e *studio) tourKeys(ids ...string) string {
	list := e.commandList()
	var keys []string
	for _, id := range ids {
		if key := e.keyLabel(findCommand(list, id)); key != "" {
			keys = append(keys, strings.ReplaceAll(key, "  ", " or "))
		}
	}
	if len(keys) == 0 {
		return "its key"
	}
	return strings.Join(keys, " and ")
}

// tourTarget is the control that the step is about.
func (e *studio) tourTarget(size image.Point) image.Rectangle {
	if e.flat {
		return image.Rectangle{}
	}
	want := func(b button) bool { return false }
	switch e.tour.step {
	case tourAdd:
		want = func(b button) bool { return b.field == "add/open" }
	case tourValue:
		_, _, inspector := e.docks(size)
		return inspector.Inset(2)
	case tourPlay:
		want = func(b button) bool { return b.key == keyPlay }
	}
	if i := slices.IndexFunc(e.buttons, want); i >= 0 {
		return e.buttons[i].bounds.Inset(-3)
	}
	return image.Rectangle{}
}

func (e *studio) tourShown() bool {
	return e.tour.on && e.play == nil && !e.design.on && !e.char.on && e.game.host == nil && e.compare.run == nil && e.recording == nil && !e.logicCanvas()
}

// paintTour draws the card in the lower right corner of the view, away from
// the picture of a camera and from the axes.
func (e *studio) paintTour(p painter) {
	view := e.viewRect(p.size)
	w := min(300, view.Dx()-24)
	if !e.tourShown() || w < 200 {
		return
	}
	if r := e.tourTarget(p.size); !r.Empty() {
		outline(p.fill, r, theme.Jade, 2)
	}
	const step, margin = 17, 14
	t := &e.tour
	n, over := len(tourSteps), t.step == len(tourSteps)
	lines := p.wrap(e.tourText(), w-2*margin)
	h := 24 + 24 + step*len(lines) + 16 + ctlH + margin
	if h > view.Dy()-24 {
		return
	}
	r := image.Rect(view.Max.X-12-w, view.Max.Y-12-h, view.Max.X-12, view.Max.Y-12)
	if e.gpu != nil {
		e.gpu.top = len(e.gpu.ops) // over the letters of the handles
	}
	p.box(r.Inset(-1), 8, theme.Edge, theme.Edge)
	p.box(r, 7, theme.Rail, theme.Bevel)
	x0, x1, y := r.Min.X+margin, r.Max.X-margin, r.Min.Y+7

	caption, title := fmt.Sprintf("Quick tour  %d of %d", t.step+1, n), ""
	if over {
		caption, title = "Quick tour", "That was it"
	} else {
		title = tourSteps[t.step]
	}
	p.text(image.Rect(x0, y, x1-24, y+20), caption, theme.Caption, theme.Quiet, true)
	p.iconButton(image.Rect(x1-20, y, x1+6, y+26), "close", 13, button{name: "End the tour", field: "tour/close", tip: "End the tour\nYou can start it again from the Studio menu.", do: e.endTour})
	y += 20
	p.text(image.Rect(x0, y, x1-24, y+24), title, theme.Body, theme.Bright, true)
	y += 25
	for _, l := range lines {
		p.text(image.Rect(x0, y, x1, y+step), l, theme.Small, theme.Soft, false)
		y += step
	}
	y = r.Max.Y - margin - ctlH
	label, do := "Skip step", e.nextTourStep
	if over {
		label, do = "Done", e.endTour
		p.button(image.Rect(x0, y, x0+116, y+ctlH), action{label: "Open manual"}, button{field: "tour/manual", tip: "Open the manual in the browser", do: func() { e.openManual(manualStart) }})
	} else {
		for i := range n {
			c := uint32(theme.Bevel)
			if i < t.step {
				c = theme.Jade
			} else if i == t.step {
				c = theme.Quiet
			}
			p.box(image.Rect(x0+i*24, y+14, x0+i*24+19, y+18), 2, c, c)
		}
	}
	bw := p.width(label, theme.Body, true) + 26
	p.button(image.Rect(x1-bw, y, x1, y+ctlH), action{label: label, primary: over}, button{field: "tour/next", do: do})
	// The card keeps presses from the scene behind it.
	p.register(r, button{name: "Tour: " + title, role: "progressbar", value: fmt.Sprintf("%d of %d", t.step, n), field: "tour/card", disabled: true})
}
