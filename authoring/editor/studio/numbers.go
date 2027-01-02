package studio

import (
	"cmp"
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/trogonengine/trogon/authoring/editor/panels/inspector"
	"github.com/trogonengine/trogon/authoring/editor/workspace/project"
	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// A number is a value beside a - and a + that can also be typed: a click on
// it opens a text field in its place. The painter that draws the row gives
// the limits of the two buttons and set, which makes one undo step like a
// press on them. An error of set keeps the field open and is shown there.
type number struct {
	name        string // in the access tree; by default that of the buttons
	field       string // the ID; by default that of the buttons
	label, unit string // drawn around the typed text
	now, lo, hi float64
	whole       bool
	set         func(float64) error
}

// endless is the limit of a number without one.
var endless = math.Inf(1)

const (
	numberHint = "Type a value or a sum    /    Enter applies    /    Esc cancels"
	numberTip  = "Click to type a value or a sum such as 1.5*2."
	// A float64 counts every whole number up to here.
	maxWhole = 1 << 53
)

// numberFields holds the one number that is being typed.
type numberFields struct {
	edit  *numberEdit
	spots []numberSpot // of the last paint, for Tab
}

type numberSpot struct {
	id string
	r  image.Rectangle
	n  number
}

type numberEdit struct {
	id         string
	place      numberPlace
	n          number // of the latest paint, so that set is never out of date
	line       lineEdit
	err        error
	frame, box image.Rectangle // of the whole control and of its text field
	text       image.Rectangle // the room for the typed text
	seen       bool            // painted in this frame
	was        string          // the status before typing
}

// numberPlace is what a typed number belongs to. When something else than
// the user changes it, the text is dropped instead of landing elsewhere.
type numberPlace struct {
	scene     *project.Scene
	play      *project.Preview
	node      uuid.UUID
	revision  uint64
	character uint64
	preview   *previewDocument
	surface   *surfaceEditor
	machine   *machineView
	pose      *poseEditor
}

func (e *studio) numberPlace() numberPlace {
	at := numberPlace{scene: e.scene, play: e.play, preview: e.previewDoc, surface: e.surfaceEditor, machine: e.char.machine, pose: e.char.pose}
	if e.scene != nil {
		at.node, at.revision = e.current().id, e.scene.Document.Revision()
	}
	if e.char.ed != nil {
		at.character = e.char.ed.Revision()
	}
	return at
}

// text writes a value of n as it is typed.
func (n *number) text(v float64) string {
	switch {
	case n.whole:
		return strconv.FormatFloat(v, 'f', 0, 64)
	case v != 0 && math.Abs(v) < .1:
		return strconv.FormatFloat(v, 'g', 4, 32)
	}
	return shortNumber(v)
}

// near reports whether two values are the same number in a scene, where most
// of them are float32.
func (n *number) near(a, b float64) bool {
	return a == b || !n.whole && float32(a) == float32(b) && !math.IsInf(float64(float32(a)), 0)
}

// parse reads what was typed and checks the limits.
func (n *number) parse(text string) (float64, error) {
	text = strings.TrimSpace(text)
	if n.unit != "" {
		text = strings.TrimSpace(strings.TrimSuffix(text, n.unit))
	}
	v, err := inspector.Float(text)
	if err != nil {
		return 0, errors.New("Type a number or a sum such as 1.5*2")
	}
	switch {
	case n.whole && v != math.Trunc(v):
		return 0, errors.New("Type a whole number")
	case n.near(v, n.lo):
		return n.lo, nil
	case n.near(v, n.hi):
		return n.hi, nil
	}
	low, high := !math.IsInf(n.lo, 0), !math.IsInf(n.hi, 0)
	switch {
	case low && high && (v < n.lo || v > n.hi):
		return 0, fmt.Errorf("Type a number from %s to %s", n.text(n.lo), n.text(n.hi))
	case v < n.lo:
		return 0, fmt.Errorf("Type %s or more", n.text(n.lo))
	case v > n.hi:
		return 0, fmt.Errorf("Type %s or less", n.text(n.hi))
	case n.whole && math.Abs(v) > maxWhole || math.Abs(v) > math.MaxFloat32:
		return 0, errors.New("This number is too big")
	}
	return v, nil
}

// frames reports whether r is the control whose number is being typed. A
// refused one has its own frame.
func (f *numberFields) frames(r image.Rectangle) bool {
	return f.edit != nil && f.edit.seen && f.edit.err == nil && f.edit.frame == r
}

// stepNumber is a stepper whose value can be typed. Without its buttons the
// value is only shown.
func (p painter) stepNumber(r image.Rectangle, axis, value string, tint uint32, pair *[2]button, n number) {
	if pair == nil {
		p.stepper(r, axis, value, tint, nil)
		return
	}
	n.field = cmp.Or(n.field, pair[0].field)
	if n.name = cmp.Or(n.name, humanize(pair[0].name)); n.name == "" {
		n.name = strings.TrimSpace(humanize(fieldWords.Replace(n.field)) + " " + axis)
	}
	in := image.Rect(r.Min.X, r.Min.Y, r.Max.X-2*stepW-4, r.Max.Y)
	text := in
	text.Min.X += 10
	if axis != "" {
		text.Min.X += 20
	}
	typing := p.typesNumber(r, in, &n)
	if typing {
		p.stepper(r, axis, "", tint, pair)
	} else {
		p.stepper(r, axis, value, tint, pair)
	}
	p.typeNumber(in, text, value, typing, n)
}

// numberField is a number without buttons around it.
func (p painter) numberField(r image.Rectangle, value string, n number) {
	typing := p.typesNumber(r, r, &n)
	in := p.well(r, p.e.numbers.frames(r))
	if !typing {
		p.text(in, value, theme.Small, theme.Bright, false)
	}
	p.typeNumber(r, in, value, typing, n)
}

// axisNumber is a numberField with the letter of its axis in front, as the
// inspector shows vectors.
func (p painter) axisNumber(r image.Rectangle, axis string, tint uint32, n number) {
	typing := p.typesNumber(r, r, &n)
	p.well(r, p.e.numbers.frames(r))
	p.text(image.Rect(r.Min.X+7, r.Min.Y, r.Min.X+19, r.Max.Y), axis, theme.Small, tint, true)
	in := image.Rect(r.Min.X+20, r.Min.Y, r.Max.X-4, r.Max.Y)
	value := shortNumber(n.now)
	if !typing {
		p.text(in, value, theme.Small, theme.Bright, false)
	}
	p.typeNumber(r, in, value, typing, n)
}

// typesNumber reports whether n is being typed, and brings the field up to
// date with this paint.
func (p painter) typesNumber(frame, box image.Rectangle, n *number) bool {
	n.field += "/value"
	t := p.e.numbers.edit
	if t == nil || t.id != n.field || t.place != p.e.numberPlace() {
		return false
	}
	t.n, t.frame, t.box, t.seen = *n, frame, box, true
	return true
}

// typeNumber draws the typed text in the room of the value and registers the
// value as a text field.
func (p painter) typeNumber(box, text image.Rectangle, value string, typing bool, n number) {
	e := p.e
	tip := numberTip
	if typing {
		t := e.numbers.edit
		value, tip = t.line.shown(), ""
		if t.err != nil {
			tip = t.err.Error()
		}
		if n.label != "" {
			text.Min.X = p.text(text, n.label, theme.Small, theme.Quiet, false) + 6
		}
		if w := p.width(n.unit, theme.Small, false); n.unit != "" && text.Dx()-w >= 40 {
			p.put(text, n.unit, theme.Small, theme.Quiet, false, alignRight)
			text.Max.X -= w + 4
		}
		t.text = text
		p.line(text, &t.line)
	}
	e.numbers.spots = append(e.numbers.spots, numberSpot{n.field, box, n})
	p.register(box, button{name: n.name, role: "textbox", field: n.field, value: value, editing: typing, tip: tip, do: func() { e.beginNumber(n) }})
}

// beginNumber opens the field of a number with its value selected.
func (e *studio) beginNumber(n number) {
	if e.drag != nil {
		return
	}
	e.leaveControls()
	was := e.status
	e.numbers.edit = &numberEdit{id: n.field, place: e.numberPlace(), n: n, line: startLine(n.text(n.now)), was: was}
	e.status = numberHint
	e.painted = image.Point{}
}

// dropNumber closes the field without a change.
func (e *studio) dropNumber() {
	t := e.numbers.edit
	if t == nil {
		return
	}
	e.numbers.edit = nil
	if e.status == numberHint {
		e.status = t.was
	}
	e.painted = image.Point{}
}

// acceptNumber sets what was typed and reports whether the field is closed.
// It lays out the controls again, since the value may have moved them.
func (e *studio) acceptNumber() bool {
	t := e.numbers.edit
	if t == nil {
		return true
	}
	if t.line.touched && strings.TrimSpace(t.line.text) != "" && t.place == e.numberPlace() {
		v, err := t.n.parse(t.line.text)
		if err == nil && !t.n.near(v, t.n.now) {
			err = t.n.set(v)
		}
		if err != nil {
			t.err = err
			// Some setters leave a trace, such as a refreshed selection.
			t.place = e.numberPlace()
			e.painted = image.Point{}
			return false
		}
	}
	e.dropNumber()
	e.redraw()
	if e.size.X > 0 && e.lastOutput.X > 0 {
		e.paintAt(e.size, e.lastOutput)
	}
	return true
}

// nextNumber accepts a number and goes on to the next one, down the panel
// and then to the panel on its right.
func (e *studio) nextNumber(dir int) {
	t := e.numbers.edit
	focused := e.access.focus != ""
	if !e.acceptNumber() {
		return
	}
	spots := slices.DeleteFunc(slices.Clone(e.numbers.spots), func(s numberSpot) bool {
		return !slices.ContainsFunc(e.buttons, func(b button) bool { return b.field == s.id && b.bounds == s.r })
	})
	slices.SortStableFunc(spots, func(a, b numberSpot) int {
		return cmp.Or(cmp.Compare(a.r.Min.X, b.r.Min.X), cmp.Compare(a.r.Min.Y, b.r.Min.Y))
	})
	at := slices.IndexFunc(spots, func(s numberSpot) bool { return s.id == t.id })
	if at < 0 {
		return
	}
	next := spots[(at+dir+len(spots))%len(spots)]
	e.beginNumber(next.n)
	if focused {
		e.access.focus = next.id
	}
}

// numberKey has every key while a number is typed.
func (e *studio) numberKey(key platform.Key, ctrl bool) bool {
	t := e.numbers.edit
	if t == nil {
		return false
	}
	switch key {
	case platform.KeyEscape:
		e.dropNumber()
	case platform.KeyEnter, platform.KeyNumpadEnter:
		e.acceptNumber()
	case platform.KeyTab:
		dir := 1
		if e.access.shift || e.game.heldShift || e.design.on && e.design.mods.IsShift() {
			dir = -1
		}
		e.nextNumber(dir)
	default:
		was := t.line.text
		_, err := e.lineKey(&t.line, key, ctrl, inspector.MaxInput)
		if err != nil || t.line.text != was {
			t.err = err
		}
		e.painted = image.Point{}
	}
	return true
}

func (e *studio) numberText(r rune) bool {
	t := e.numbers.edit
	if t == nil {
		return false
	}
	t.err = t.line.insert(string(r), inspector.MaxInput)
	e.painted = image.Point{}
	return true
}

// clickNumber takes a click in the field, which moves the caret. A click
// elsewhere accepts the number and goes on, unless the number is refused.
func (e *studio) clickNumber(pt image.Point) bool {
	t := e.numbers.edit
	if t == nil {
		return false
	}
	if !pt.In(t.box) {
		return !e.acceptNumber()
	}
	if e.size.X > 0 && e.lastOutput.X > 0 {
		p := painter{e: e, size: e.size, out: e.lastOutput}
		v := []rune(t.line.text)
		t.line.all, t.line.caret = false, len(v)
		for i := range v {
			if t.text.Min.X+(p.width(string(v[:i]), theme.Small, false)+p.width(string(v[:i+1]), theme.Small, false))/2 >= pt.X {
				t.line.caret = i
				break
			}
		}
	}
	e.painted = image.Point{}
	return true
}

// numberFirst lets the number that is being typed look at an event before
// anything else does. That is decided when the event's turn comes, because a
// click just before it may have opened the field.
func (e *studio) numberFirst(post func(func()), ev core.InputEvent) func(func()) {
	ctrl := e.ctrl
	x, y := e.pointerX, e.pointerY
	return func(fn func()) {
		post(func() {
			if !e.numberInput(ev, x, y, ctrl) {
				fn()
			}
		})
	}
}

func (e *studio) numberInput(ev core.InputEvent, x, y float32, ctrl bool) bool {
	if e.numbers.edit == nil {
		return false
	}
	inGame := e.game.host != nil
	switch {
	case inGame:
		ctrl = e.game.heldCtrl
	case e.design.on:
		ctrl = e.design.mods.IsCtrl()
	}
	switch {
	case ev.Kind == core.InputReset || ev.Kind == core.InputFocus && ev.X == 0:
		e.dropNumber()
	case ev.Kind == core.InputText:
		if !ctrl {
			e.numberText(rune(ev.X))
		}
		return true
	case ev.Kind != core.InputPress:
	case ev.Device == core.DeviceKeyboard && modifiers[ev.Code] == 0:
		if inGame { // the release is not for the game either
			if e.game.captured == nil {
				e.game.captured = map[platform.Key]bool{}
			}
			e.game.captured[ev.Code] = true
		}
		return e.numberKey(ev.Code, ctrl)
	case ev.Device == core.DeviceMouse && (inGame || e.design.on || ev.Code != platform.MouseLeft):
		// Elsewhere hitPixel asks for the left button.
		pt, _, ok := e.logicalAt(x, y)
		if ok && ev.Code == platform.MouseLeft {
			taken := e.clickNumber(pt)
			e.game.clicked = e.game.clicked || taken
			return taken
		}
		return !e.acceptNumber()
	}
	return false
}

// paintNumbers starts a paint. The function it returns ends it: a field whose
// row is gone closes, and a refusal is drawn over the rest.
func (e *studio) paintNumbers(p painter) func() {
	f := &e.numbers
	f.spots = f.spots[:0]
	if f.edit != nil {
		f.edit.seen = false
	}
	return func() {
		t := f.edit
		switch {
		case t == nil:
		case !t.seen:
			f.edit = nil
			if e.status == numberHint {
				e.status = t.was
			}
		case t.err != nil:
			t.paintProblem(p)
		}
	}
}

// paintProblem says under the field why its number was refused, or above it
// where there is no room.
func (t *numberEdit) paintProblem(p painter) {
	if g := p.e.gpu; g != nil && g.top == 0 {
		g.top = len(g.ops)
	}
	const step, margin = 17, 9
	text, _, _ := strings.Cut(t.err.Error(), "\n")
	lines := p.wrap(text, tipWidth-2*margin)
	w := 0
	for _, l := range lines {
		w = max(w, p.width(l, theme.Small, false))
	}
	w, h := w+2*margin+2, step*len(lines)+2*margin-4
	outline(p.fill, t.frame, theme.Danger, 1)
	r := image.Rect(0, 0, w, h).Add(image.Pt(max(4, min(t.frame.Min.X, p.size.X-4-w)), t.frame.Max.Y+4))
	if r.Max.Y > p.size.Y-4 {
		r = r.Add(image.Pt(0, t.frame.Min.Y-4-r.Max.Y))
	}
	p.box(r.Inset(-1), 6, theme.Edge, theme.Edge)
	p.box(r, 5, theme.Raised, theme.Danger)
	y := r.Min.Y + margin - 2
	for _, l := range lines {
		p.text(image.Rect(r.Min.X+margin, y, r.Max.X, y+step), l, theme.Small, theme.Bright, false)
		y += step
	}
}

var numberHints = [][2]string{{"Enter", "Apply"}, {"Tab", "Next number"}, {"Esc", "Cancel"}}

// storeNumber sets one float32 of a draft.
func storeNumber(x *float32) func(float64) error {
	return func(v float64) error { *x = float32(v); return nil }
}

// typeRow stores a typed lane of a component of one object, as its - and +
// do in nudge.
func (e *studio) typeRow(id uuid.UUID, r fieldRow, v float64) error {
	st := e.store()
	obj, ok := st.Lookup(id)
	if !ok {
		return errors.New("this object is gone")
	}
	ct, _ := st.Types().ByID(r.f.Component)
	old, _ := ct.GetField(st.Get(obj, r.f.Component), r.f.Schema.ID)
	next, err := r.f.Replace(old, partDigits(&r.f.Schema, v))
	if err != nil || next == old {
		return err
	}
	if err := e.setRow(id, r, next); err != nil {
		return err
	}
	e.refresh(id)
	e.remember()
	return nil
}

// rowNumber describes a lane of a component for typing. It reports false for
// a value that is no number.
func (e *studio) rowNumber(id uuid.UUID, r fieldRow) (number, bool) {
	s := &r.f.Schema
	switch s.Kind {
	case core.KindBool, core.KindText, core.KindUUID, core.KindArray:
		return number{}, false
	}
	now, err := strconv.ParseFloat(r.f.Value, 64)
	if err != nil || s.Enum != "" || s.Flags != "" {
		return number{}, false
	}
	n := number{now: now, lo: -endless, hi: endless, whole: s.Kind == core.KindInt || s.Kind == core.KindUint,
		set: func(v float64) error { return e.typeRow(id, r, v) }}
	if s.Kind == core.KindUint {
		n.lo = 0
	}
	if s.Kind != core.KindQuat {
		if s.HasMin {
			n.lo = s.Min
		}
		if s.HasMax {
			n.hi = s.Max
		}
	}
	return n, true
}

// positionNumber describes the local X, Y or Z in the inspector without
// fields, where - and + are the keys that nudge the object.
func (e *studio) positionNumber(n node, axis int) number {
	name := "XYZ"[axis : axis+1]
	return number{name: "Position " + name, field: "position/" + name, unit: "m", now: float64(n.local[axis]), lo: -endless, hi: endless, set: func(v float64) error {
		if e.conflict != nil {
			return errors.New("Resolve the conflict first")
		}
		at := n.local
		at[axis] = float32(v)
		if n.land != nil {
			return errLandMove
		}
		if err := e.place(n.id, at); err != nil {
			return err
		}
		e.refresh(n.id)
		e.remember()
		return nil
	}}
}
