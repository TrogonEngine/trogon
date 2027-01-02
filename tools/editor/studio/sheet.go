package studio

import (
	"fmt"
	"image"
	"strings"
	"time"
	"unicode"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/presentation/ui/input/event"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// A sheet is a list in front of any view: the commands, the shortcuts, the
// scene files, the undo history and the start page. While it is open it takes
// all input. Its rows are made again at each paint, so they never go stale.
type sheet struct {
	name  string // of its controls in the access tree
	title string
	note  string // under the title
	ask   string // what to type, or empty for no text field
	text  string
	// enter takes the text itself instead of using it to filter the rows.
	enter func(text string) error
	done  string // the label of the button that calls enter
	rows  func(text string) []sheetRow
	foot  []popupItem
	// problem is what went wrong; it goes away with the next key.
	problem string
	// paintChart draws above the rows, chart points high.
	chart         int
	paintChart    func(painter, image.Rectangle)
	canvas, scrub image.Rectangle
	animate       func(time.Time) bool
	key           func(platform.Key, bool) bool
	dismiss       func()
	leavePreview  func() // restore the viewport on every way out, including replacement
	stroke        func(image.Point, bool)
	stroking      bool
	back          func() // what Esc does, instead of closing
	side          bool   // at the right edge, so that the scene stays in sight
	full          bool   // over the whole window
	setup         *projectSetup
	fileForm      *fileNameForm
	previewInput  bool // render a scrollable list of files parsed from the text field
	selectOnly    bool // a pointer selects a row, Enter or the footer accepts it
	readOnly      bool // informative rows, with actions in the footer
	minRows       int
	width         int // desired width for reports with multiple columns
	rowHeight     int
	paintDetail   func(painter, image.Rectangle, sheetRow, uint32)

	home *projectHome // only at launch, before a project is open
	// listen takes the next key press with its modifiers.
	listen  func(chord)
	capture *shortcutCapture
	paste   func(string) string // makes one line of what the clipboard holds
	mute    bool                // the text of that key press must not reach the field

	index, top, shown int
	placed            bool // index is where the user left it
	wheel             float32
	area              image.Rectangle
	all               []sheetRow // as painted last
	stale             bool       // all is not for text yet
}

type sheetRow struct {
	icon, label, note, key string
	id                     string // for the access tree, when labels repeat
	stamp                  string // local time in the file history
	heading                bool
	readOnly               bool   // informational row with a visible value
	raw                    bool   // the label is not a text of Studio
	off                    string // why it cannot be chosen
	mark                   bool   // the one that is current
	dim                    bool
	do                     func()
	side                   *popupItem // a small button at the end of the row
	swatch                 bool       // ink stands for the icon
	ink                    uint32
}

const (
	sheetRowH = 32
	sheetW    = 620
	sheetSide = 320
)

// canSheet reports whether nothing else asks for an answer.
func (e *studio) canSheet() bool {
	scope := e.accessScope()
	return (scope == "" || scope == "menu" || scope == "sheet") && e.closing == nil && !e.quitApproved && e.conflict == nil && e.recording == nil && e.game.host == nil &&
		e.previewDoc == nil && e.surfaceEditor == nil && !e.frameReport.open && e.design.live == nil && e.prefab.plan == nil
}

func (e *studio) showSheet(s *sheet) {
	if !e.canSheet() {
		return
	}
	e.cancelDrag()
	e.closeMenu()
	e.leaveControls()
	e.tree.typing, e.out.typing = false, false
	e.design.held = 0
	if s.rows == nil {
		s.rows = func(string) []sheetRow { return nil }
	}
	if old := e.sheet; old != nil && old.leavePreview != nil {
		old.leavePreview()
	}
	s.full = s.full || e.start
	e.sheet = s
	e.buttons, e.access.order = nil, nil
	e.painted = image.Point{}
}

func (e *studio) closeSheet() {
	if e.sheet == nil {
		return
	}
	if e.sheet.leavePreview != nil {
		e.sheet.leavePreview()
	}
	e.sheet = nil
	// Only one of the two ways to follow the modifiers is in use behind it.
	if e.design.on {
		e.ctrl, e.access.shift, e.alt = false, false, false
	} else {
		e.design.mods = 0
	}
	e.leaveControls()
	e.buttons, e.access.order = nil, nil
	e.painted = image.Point{}
}

// leaveSheet is Esc and a press outside.
func (e *studio) leaveSheet() {
	s := e.sheet
	switch {
	case s == nil:
	case s.back != nil:
		s.back()
		e.painted = image.Point{}
	case !s.full:
		e.closeSheet()
	}
}

// sheetInput takes one event while a sheet is open.
func (e *studio) sheetInput(ev core.InputEvent, x, y float32) {
	pt, size, ok := e.logicalAt(x, y)
	if s := e.sheet; s != nil && s.stroke != nil {
		first := ev.Kind == core.InputPress && ev.Device == core.DeviceMouse && ev.Code == platform.MouseLeft
		release := ev.Kind == core.InputRelease && ev.Device == core.DeviceMouse && ev.Code == platform.MouseLeft
		typing := ev.Kind == core.InputPress && ev.Device == core.DeviceKeyboard
		if release || typing || ev.Kind == core.InputFocus || ev.Kind == core.InputReset {
			s.stroking = false
		}
		if ok && (pt.In(s.canvas) || pt.In(s.scrub)) && (first || s.stroking && ev.Kind == core.InputPointer) {
			s.stroking = true
			s.stroke(pt, first)
			e.painted = image.Point{}
			return
		}
	}
	switch {
	case ev.Kind == core.InputFocus:
		e.access.inactive = ev.X == 0
		if ev.X == 0 {
			e.dropModifiers()
		}
		e.painted = image.Point{}
	case ev.Kind == core.InputReset:
		e.dropModifiers()
	case ev.Device == core.DeviceKeyboard && modifiers[ev.Code] != 0 && (ev.Kind == core.InputPress || ev.Kind == core.InputRelease):
		e.trackModifier(modifiers[ev.Code], ev.Kind == core.InputPress)
	case ev.Kind == core.InputPointer:
		if ok {
			e.hover(pt)
		}
	case ev.Kind == core.InputScroll:
		if s := e.sheet; s != nil && ok && pt.In(s.area) {
			s.wheel += ev.Y * wheelRows
			rows := int(s.wheel)
			s.wheel -= float32(rows)
			s.top += rows
			s.placed = true
			e.painted = image.Point{}
		}
	case ev.Kind == core.InputText:
		e.sheetText(rune(ev.X))
	case ev.Kind == core.InputPress && ev.Device == core.DeviceMouse && ev.Code == platform.MouseLeft:
		if ok {
			e.hitPixel(pt, size, false, image.Pt(int(x), int(y)))
		}
	case ev.Kind == core.InputPress && ev.Device == core.DeviceKeyboard:
		e.sheetKey(ev.Code, e.ctrl || e.design.mods.IsCtrl())
	}
}

func (e *studio) trackModifier(m event.Modifiers, down bool) {
	if down {
		e.design.mods |= m
	} else {
		e.design.mods &^= m
	}
	switch m {
	case event.ModCtrl:
		e.ctrl = down
	case event.ModShift:
		e.access.shift = down
	case event.ModAlt:
		e.alt = down
	}
}

func (e *studio) dropModifiers() {
	e.ctrl, e.access.shift, e.alt, e.design.mods = false, false, false, 0
}

// maxSheetText has room for a few long paths: Import takes a list of them.
const maxSheetText = 4096

func (e *studio) sheetText(r rune) {
	s := e.sheet
	if s == nil || s.mute || s.ask == "" || s.listen != nil || e.access.focus != "" || e.ctrl || e.design.mods.IsCtrl() || !unicode.IsPrint(r) || len([]rune(s.text)) >= maxSheetText {
		return
	}
	e.editSheet(s.text + string(r))
}

func (e *studio) editSheet(text string) {
	s := e.sheet
	s.text, s.problem, s.index, s.top, s.placed, s.stale = text, "", 0, 0, false, true
	e.painted = image.Point{}
}

func (e *studio) sheetKey(key platform.Key, ctrl bool) {
	s := e.sheet
	s.mute = s.listen != nil
	if s.mute {
		s.listen(chord{key: key, ctrl: ctrl, shift: e.access.shift, alt: e.alt})
		e.painted = image.Point{}
		return
	}
	if s.readOnly && s.ask == "" && key == platform.KeyTab && !ctrl && e.access.focus == "" && !e.access.browsing {
		e.controlOrder()
		e.moveFocus(-1, 1)
		return
	}
	if s.key != nil && s.key(key, ctrl) {
		e.painted = image.Point{}
		return
	}
	if e.controlKey(key, ctrl, e.access.shift) {
		return
	}
	e.painted = image.Point{}
	if s.stale {
		s.fill() // the text came in the same frame as this key
	}
	page := max(1, s.shown-1)
	switch key {
	case platform.KeyEscape:
		e.leaveSheet()
	case platform.KeyUp:
		s.step(-1, 1)
	case platform.KeyDown:
		s.step(1, 1)
	case platform.KeyTab:
		if e.access.shift {
			s.step(-1, 1)
		} else {
			s.step(1, 1)
		}
	case platform.KeyPageUp:
		s.step(-1, page)
	case platform.KeyPageDown:
		s.step(1, page)
	case platform.KeyBackspace:
		if s.ask != "" && s.text != "" {
			r := []rune(s.text)
			if ctrl {
				r = r[:1]
			}
			e.editSheet(string(r[:len(r)-1]))
		}
	case platform.KeyV:
		if ctrl && s.ask != "" && e.win != nil {
			if text, err := e.win.ClipboardRead(); err == nil {
				line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
				if s.paste != nil {
					line = s.paste(text)
				}
				e.editSheet(s.text + strings.TrimSpace(line))
			}
		}
	case platform.KeyEnter, platform.KeyNumpadEnter:
		if s.enter != nil {
			e.enterSheet()
			return
		}
		if s.index >= 0 && s.index < len(s.all) {
			e.runRow(s.all[s.index])
		}
	}
}

func (e *studio) enterSheet() {
	s := e.sheet
	if s == nil || s.enter == nil {
		return
	}
	if err := s.enter(strings.TrimSpace(s.text)); err != nil {
		s.problem = sentence(err)
		if s.fileForm != nil && strings.HasSuffix(err.Error(), " exists already") {
			s.problem = err.Error() // Keep the exact spelling of the path.
		}
	}
	e.painted = image.Point{}
}

// sentence turns an error into a line for people.
func sentence(err error) string {
	s := strings.Join(strings.Fields(err.Error()), " ")
	if s == "" {
		return s
	}
	r := []rune(s)
	r[0] = unicode.ToUpper(r[0])
	return string(r)
}

func (r *sheetRow) open() bool { return !r.heading && r.off == "" && r.do != nil }

func (e *studio) runRow(r sheetRow) {
	switch {
	case r.open():
		r.do()
	case r.off != "":
		e.sheet.problem = sentence(errorText(r.off))
	}
	e.painted = image.Point{}
}

type errorText string

func (s errorText) Error() string { return string(s) }

// fill lists the rows for the text and finds the one to start at.
func (s *sheet) fill() {
	s.stale = false
	s.all = s.rows(s.text)
	if s.index = max(0, min(s.index, len(s.all)-1)); !s.placed {
		// Start at what is current, else at the first row that does something.
		s.index = 0
		for _, want := range []func(*sheetRow) bool{func(r *sheetRow) bool { return r.mark && s.text == "" }, (*sheetRow).open, func(r *sheetRow) bool { return !r.heading }} {
			found := false
			for i := range s.all {
				if want(&s.all[i]) {
					s.index, found = i, true
					break
				}
			}
			if found {
				break
			}
		}
	}
}

// step moves to the next row that is not a heading, n times. Rows that are
// off can be reached: that is how the keyboard reads why.
func (s *sheet) step(dir, n int) {
	for range n {
		for i := s.index + dir; i >= 0 && i < len(s.all); i += dir {
			if !s.all[i].heading {
				s.index, s.placed = i, true
				break
			}
		}
	}
	s.problem = ""
	s.reveal()
}

func (s *sheet) reveal() {
	if s.shown < 1 {
		return
	}
	at := s.index
	if at > 0 && s.all[at-1].heading {
		at-- // the first row of a group brings its title
	}
	s.top = max(s.index-s.shown+1, min(s.top, at))
}

// hitSheet gives a press to the sheet, if one is open.
func (e *studio) hitSheet(pt image.Point) bool {
	s := e.sheet
	if s == nil {
		return false
	}
	e.leaveControls()
	for _, b := range e.buttons {
		if pt.In(b.bounds) {
			if b.do != nil && !b.disabled {
				b.do()
				e.painted = image.Point{}
			} else if b.disabled {
				e.sayWhy(b)
			}
			return true
		}
	}
	if s.listen != nil {
		if s.capture == nil || !pt.In(s.area) {
			s.listen(chord{key: platform.KeyEscape})
		}
	} else if !pt.In(s.area) && !s.full {
		e.leaveSheet()
	}
	e.painted = image.Point{}
	return true
}

func (e *studio) paintSheet(p painter) {
	s := e.sheet
	if s == nil {
		return
	}
	e.buttons = e.buttons[:0]
	if s.capture != nil {
		e.paintShortcutCapture(p, s.capture)
		return
	}
	s.fill()

	head := 48
	if s.note != "" {
		head += 20
	}
	if s.ask != "" {
		head += 42
	}
	if s.paintChart != nil {
		head += s.chart + 8
	}
	tail := 52
	if (s.side || s.name == "key-presets" || s.name == "shortcuts") && s.problem != "" && len(s.foot) > 0 {
		tail += 46
	}
	var r image.Rectangle
	room := image.Rectangle{Max: p.size}
	switch {
	case s.full:
		p.fill(room, theme.Edge)
		e.paintWindowControls(p, topH)
		p.icon("trogon-logo", pad+14, topH/2, 28, 0)
		p.text(image.Rect(pad+38, 0, p.size.X/2, topH), "Trogon Studio", theme.Title, theme.Bright, true)
		if s.home != nil {
			e.paintProjectHome(p)
			return
		}
		w := min(720, p.size.X-48)
		r = image.Rect((p.size.X-w)/2, topH+16, (p.size.X+w)/2, p.size.Y-32)
	case s.side:
		r = image.Rect(p.size.X-sheetSide-12, topH+12, p.size.X-12, p.size.Y-footH-12)
	default:
		w := min(max(sheetW, s.width), p.size.X-40)
		rows := max(1, s.minRows, len(s.all))
		if s.name == "files" {
			rows = 9 // keep the search field and filters still as the result count changes
		}
		h := min(head+tail+max(sheetRowH, s.rowHeight)*rows+8, p.size.Y-2*36, 580)
		if s.name == "build" {
			h = head + tail + buildOptionsHeight()
		}
		if s.enter != nil && !s.previewInput {
			h = head + tail + 40
			if s.fileForm != nil {
				h = fileFormHeight
			}
		}
		y := max(36, (p.size.Y-h)/3)
		r = image.Rect((p.size.X-w)/2, y, (p.size.X+w)/2, y+h)
	}
	if s.setup != nil {
		// A setup sheet has the same compact layout at launch and in the editor.
		h := head + tail + templateRowH*len(s.all) + 8
		if s.enter != nil {
			h = projectFormH
		}
		h = min(h, p.size.Y-topH-32)
		w := min(sheetW, p.size.X-40)
		y := max(topH+12, (p.size.Y-h)/2)
		r = image.Rect((p.size.X-w)/2, y, (p.size.X+w)/2, y+h)
	}
	s.area = r
	p.box(r.Inset(-1), 9, theme.Edge, theme.Edge)
	p.box(r, 8, theme.Rail, theme.Bevel)
	x0, x1, y := r.Min.X+18, r.Max.X-18, r.Min.Y+8
	end := p.text(image.Rect(x0, y, x1-40, y+32), s.title, theme.Title, theme.Bright, true)
	if s.previewInput {
		p.put(image.Rect(end+10, y, x1-40, y+32), files(len(s.all)), theme.Small, theme.Quiet, true, alignRight)
	}
	if s.name == "commands" {
		count := 0
		for _, row := range s.all {
			if row.open() {
				count++
			}
		}
		p.put(image.Rect(end+10, y, x1-40, y+32), fmt.Sprintf("%d available", count), theme.Small, theme.Quiet, false, alignRight)
	}
	if !s.full {
		c := image.Rect(x1-26, y+2, x1+6, y+34)
		if p.over(c) {
			p.box(c, 5, theme.Raised, theme.Bevel)
		}
		p.icon("close", (c.Min.X+c.Max.X)/2, (c.Min.Y+c.Max.Y)/2, 14, theme.Soft)
		dismiss := s.dismiss
		if dismiss == nil {
			dismiss = e.closeSheet
		}
		p.register(c, button{name: "Close", shortcut: "Esc", field: "sheet/close", do: dismiss})
	}
	y += 38
	if s.note != "" {
		p.named(s.name == "pick" || s.name == "folders" || s.name == "versions").text(image.Rect(x0, y-4, x1, y+16), s.note, theme.Small, theme.Quiet, false)
		y += 20
	}
	if s.setup != nil && s.enter != nil {
		e.paintProjectForm(p, x0, x1, y)
	} else if s.fileForm != nil {
		e.paintFileForm(p, x0, x1, y)
	} else if s.ask != "" {
		e.paintSheetInput(p, image.Rect(x0, y, x1, y+34))
		y += 42
	}
	if s.paintChart != nil {
		s.paintChart(p, image.Rect(x0, y, x1, y+s.chart))
		y += s.chart + 8
	}
	bottom := r.Max.Y - tail
	if s.name == "build" {
		e.paintBuildOptions(p, image.Rect(x0, y, x1, bottom))
	} else if s.enter == nil || s.previewInput {
		e.paintSheetRows(p, image.Rect(r.Min.X+8, y, r.Max.X-8, bottom))
	}

	p.hline(r.Min.X+1, r.Max.X-1, bottom, theme.Seam)
	right := e.paintSheetActions(p, x1+6, r.Max.Y-42)
	switch {
	case s.fileForm != nil || s.setup != nil && s.enter != nil:
		// Validation is next to the name.
	case s.problem != "" && tail > 52:
		p.paragraph(x0, x1, bottom+8, s.problem, theme.Warn, 2)
	case s.problem != "":
		at := image.Rect(x0, bottom, right-6, r.Max.Y)
		if p.width(s.problem, theme.Small, false) > at.Dx() {
			p.paragraph(at.Min.X, at.Max.X, bottom+9, s.problem, theme.Warn, 2)
		} else {
			p.text(at, s.problem, theme.Small, theme.Warn, false)
		}
	case s.enter == nil && len(s.foot) == 0:
		x := x0
		for _, k := range [][2]string{{"Up Down", "Choose"}, {"Enter", "Run"}, {"Esc", "Close"}} {
			w := max(18, p.width(k[0], theme.Caption, false)+10)
			p.keycap(x+w, bottom+tail/2, k[0], theme.Soft, theme.Bevel)
			x = p.text(image.Rect(x+w+6, bottom, right, r.Max.Y), k[1], theme.Small, theme.Quiet, false) + 16
		}
	}
}

func (e *studio) paintSheetInput(p painter, field image.Rectangle) {
	s, y := e.sheet, field.Min.Y
	in := p.well(field, true)
	if s.enter == nil {
		p.icon("search", in.Min.X+7, (y+y+34)/2, 14, theme.Quiet)
		in.Min.X += 24
	}
	if s.text == "" {
		p.vline(in.Min.X, y+9, y+25, theme.Bright)
		if s.setup == nil && s.fileForm == nil {
			p.text(image.Rect(in.Min.X+5, y, in.Max.X, y+34), s.ask, theme.Body, theme.Quiet, false)
		}
	} else {
		v := []rune(s.text) // a long text shows its end, where the typing goes on
		for len(v) > 1 && p.own().width(string(v), theme.Body, false) > in.Dx()-6 {
			v = v[1:]
		}
		end := p.own().text(in, string(v), theme.Body, theme.Bright, false)
		p.vline(end+2, y+9, y+25, theme.Bright)
	}
	role := "searchbox"
	if s.enter != nil {
		role = "textbox"
	}
	p.register(field, button{name: s.ask, role: role, value: s.text, editing: true, field: "sheet/text", do: func() {}})
}

func (e *studio) paintSheetActions(p painter, right, y int) int {
	s := e.sheet
	foot := s.foot
	if s.enter != nil {
		off := s.setup != nil && projectNameProblem(strings.TrimSpace(s.text)) != "" || s.previewInput && len(s.all) == 0
		if s.fileForm != nil {
			_, problem := s.fileForm.destination(s.text)
			off = problem != ""
		}
		foot = append([]popupItem{{action{label: s.done, key: "Enter", primary: true, off: off}, e.enterSheet}}, foot...)
	}
	for _, it := range foot {
		w := p.width(it.label, theme.Body, true) + 24
		if it.key != "" && e.options().ButtonKeys {
			w += p.width(it.key, theme.Caption, false) + 18
		}
		if it.icon != "" {
			w += 24
		}
		p.button(image.Rect(right-w, y, right, y+ctlH), it.action, button{field: "sheet/foot/" + it.label, do: it.do})
		right -= w + 8
	}
	return right
}

func (e *studio) paintSheetRows(p painter, area image.Rectangle) {
	s := e.sheet
	pitch := max(sheetRowH, s.rowHeight)
	if s.setup != nil {
		pitch = templateRowH
	}
	if s.home != nil && area.Dy() >= 5*52 {
		pitch = 52 // the project folder sits below the name
	}
	previous := s.shown
	s.shown = max(1, area.Dy()/pitch)
	if !s.placed || s.home != nil && s.shown < previous {
		s.reveal()
	}
	s.top = max(0, min(s.top, len(s.all)-s.shown))
	if len(s.all) == 0 {
		if s.previewInput || s.selectOnly {
			p.emptyAssetList(area, s.previewInput)
			return
		}
		if s.name == "shortcuts" {
			p.paintEmptyShortcuts(area)
			return
		}
		if s.name == "files" {
			p.paintEmptyScenes(area)
			return
		}
		p.text(image.Rect(area.Min.X+10, area.Min.Y, area.Max.X, area.Min.Y+sheetRowH), s.emptySheet(), theme.Body, theme.Quiet, false)
		return
	}
	for i := s.top; i < min(len(s.all), s.top+s.shown); i++ {
		it := s.all[i]
		y := area.Min.Y + pitch*(i-s.top)
		r := image.Rect(area.Min.X, y, area.Max.X-rowInset+2, y+pitch-2)
		if s.setup != nil {
			e.paintTemplateOption(p, r, it, i)
			continue
		}
		if it.heading {
			if s.name == "commands" {
				p.hline(r.Min.X+10, r.Max.X-10, y+1, theme.Seam)
			}
			if it.raw {
				p.own().text(image.Rect(r.Min.X+10, y, r.Max.X, y+sheetRowH), it.label, theme.Small, theme.Bright, false)
			} else {
				p.text(image.Rect(r.Min.X+10, y+4, r.Max.X, y+sheetRowH), it.label, theme.Small, theme.Quiet, true)
			}
			continue
		}
		fg, tint := uint32(theme.Soft), uint32(theme.Quiet)
		readOnly := s.readOnly || it.readOnly
		switch {
		case readOnly:
			// Only the footer and explicit side controls are actionable.
		case it.do == nil && it.off == "" && (s.name == "files-changed" || s.name == "compare"):
			// The file history also lists read-only information.
		case i == s.index:
			p.box(r, 4, theme.Selected, theme.Selected)
			fg, tint = theme.Bright, theme.Jade
		case p.over(r):
			p.box(r, 4, theme.Steel, theme.Steel)
		}
		if it.mark {
			fg, tint = theme.Bright, theme.Jade
		}
		if it.off != "" || it.dim {
			fg, tint = theme.Quiet, 0x5f666d
			if s.home != nil && it.off != "" {
				tint = theme.Warn
			}
		}
		x, x1, mid := r.Min.X+10, r.Max.X-10, (r.Min.Y+r.Max.Y)/2
		if it.side != nil {
			x1 -= 34
		}
		if s.paintDetail != nil {
			s.paintDetail(p, image.Rect(x, r.Min.Y, x1, r.Max.Y), it, fg)
		} else {
			if it.swatch {
				p.box(image.Rect(x-1, mid-8, x+15, mid+8), 3, it.ink, theme.Bevel)
				x += 24
			} else if it.icon != "" || it.raw {
				if it.icon != "" {
					p.icon(it.icon, x+7, mid, 14, tint)
				}
				x += 24
			}
			if it.key != "" {
				for _, key := range strings.Split(it.key, "  ") {
					x1 = p.keycap(x1, mid, key, theme.Soft, theme.Bevel) - 6
				}
			}
			note := it.note
			if s.name == "commands" && strings.TrimSpace(s.text) == "" {
				note = ""
			}
			if it.off != "" {
				note = sentence(errorText(it.off))
			}
			if s.home != nil {
				p.projectLabel(image.Rect(x, y, x1, r.Max.Y), it, note, fg)
			} else {
				end := p.named(it.raw).text(image.Rect(x, r.Min.Y, x1, r.Max.Y), it.label, theme.Body, fg, it.mark)
				if room := image.Rect(end+14, r.Min.Y, x1-4, r.Max.Y); room.Dx() >= 40 {
					p.put(room, note, theme.Small, theme.Quiet, false, alignRight)
				}
			}
		}
		value := it.off
		if value == "" {
			value = it.note
		}
		id := "sheet/" + s.name + "/" + it.label
		if it.id != "" {
			id = "sheet/" + s.name + "/" + it.id
		}
		// The small button lies in its row, so it has to come first.
		if b := it.side; b != nil {
			at := image.Rect(r.Max.X-34, r.Min.Y, r.Max.X-4, r.Max.Y)
			ink := uint32(theme.Quiet)
			if p.over(at) {
				p.box(at.Inset(2), 4, theme.Raised, theme.Raised)
				ink = theme.Bright
			}
			p.icon(b.icon, (at.Min.X+at.Max.X)/2, mid, 13, ink)
			sideID := b.icon
			if s.name == "files" && sideID == "copy" {
				sideID = "group" // stable control ID for the duplicate command
			}
			p.register(at, button{name: b.label + " " + it.label, tip: b.label, field: id + "/" + sideID, do: b.do})
		}
		if readOnly {
			p.register(r, button{name: it.label, raw: it.raw, role: "listitem", value: value, field: id, disabled: true})
			continue
		}
		p.register(r, button{name: it.label, raw: s.name == "problems" || it.raw && s.paintDetail != nil, role: "listitem", value: value, shortcut: it.key, selected: it.mark || (s.name == "commands" || s.selectOnly) && i == s.index && it.open(), field: id, do: func() {
			s.index, s.placed = i, true
			if s.selectOnly {
				s.problem = ""
				return
			}
			e.runRow(it)
		}})
	}
	p.scroll(area.Max.X+4, area.Min.Y, area.Max.Y, s.top, s.shown, len(s.all))
}
