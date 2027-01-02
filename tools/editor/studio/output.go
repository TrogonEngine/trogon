package studio

import (
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/trogonengine/trogon/foundation/core"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// The output panel lies under the view and shows the problems or the log.
// The view gets smaller for it, so that nothing of the scene is covered.
type output struct {
	problems
	log logStore

	tab          outputTab
	level        logLevel // logInfo shows all lines
	find         lineEdit
	problemLevel logLevel
	problemFind  lineEdit
	typing       bool // the active tab's search field has the keyboard

	// scrolled is off while the log follows its end. at is then the number
	// of its first line, which stays in place when older ones are dropped.
	scrolled bool
	at       uint64
	picked   uint64 // the log line that was clicked, or 0
	top      int    // the first problem
	wheel    float32
	area     image.Rectangle // the rows
	shown    int             // how many fit

	drawn   uint64 // the log's revision at the last paint
	drawnAt time.Time
}

type outputTab uint8

const (
	noOutput outputTab = iota
	problemsTab
	logTab
)

const (
	minOutput    = 150
	outputRow    = 24
	maxLogFind   = 80
	logPaintGap  = 200 * time.Millisecond // between two paints for new lines
	outputInside = 10
)

// outputShown reports whether the panel is open in the view that is in front.
func (e *studio) outputShown() bool {
	return e.out.tab != noOutput && !e.fullPlay() && !e.design.on && !e.char.on && e.previewDoc == nil && e.surfaceEditor == nil && !e.frameReport.open && !e.assetsShown()
}

func (e *studio) outputHeight(size image.Point) int {
	if !e.outputShown() {
		return 0
	}
	h := max(minOutput, min(280, size.Y*28/100))
	if room := e.graphRoom(size); (e.graph != nil || e.layout != nil) && room >= minOutput {
		h = min(h, room)
	}
	return h
}

// graphRoom is what the graph panel can give to the output panel.
func (e *studio) graphRoom(size image.Point) int {
	return size.Y - footH - topH - e.tabsHeight() - 500
}

// outputHidesGraph reports whether both panels do not fit: the graph panel
// then comes back when the output panel closes.
func (e *studio) outputHidesGraph(size image.Point) bool {
	return e.outputShown() && e.graphRoom(size) < minOutput
}

func (e *studio) outputRect(size image.Point) image.Rectangle {
	l, r := e.dockWidths(size)
	bottom := size.Y - footH - 1
	return image.Rect(l+1, bottom-e.outputHeight(size)+1, size.X-r-1, bottom)
}

// openOutput shows a tab, or closes the panel if it shows that one already.
func (e *studio) openOutput(tab outputTab) {
	o := &e.out
	if e.viewIndex() >= 2 {
		if tab == problemsTab {
			e.problemSheet()
		} else {
			e.fail(errors.New("the log shows in the 3D and the 2D view"))
		}
		return
	}
	if e.assetsShown() {
		if e.closeAssets(); e.assetPanel != nil { // both lie under the view
			e.fail(errors.New("wait until the files are moved"))
			return
		}
	} else if o.tab == tab {
		tab = noOutput
	}
	o.tab, o.typing, o.wheel, o.scrolled = tab, false, 0, false
	e.leaveControls()
	e.painted = image.Point{}
}

// problemSheet lists the problems over a view that has no room beside it.
func (e *studio) problemSheet() {
	e.showSheet(&sheet{name: "problems", title: "Problems", ask: "Find a problem", rows: func(query string) []sheetRow {
		var rows []sheetRow
		for _, p := range e.problems() {
			if !e.matchesProblem(p, query) {
				continue
			}
			row := sheetRow{id: p.key, icon: "warning", label: e.problemLabel(p), raw: true, dim: p.warn, do: func() {
				if p.open != nil {
					e.closeSheet()
					p.open()
					e.redraw()
				}
			}}
			if p.source != nil {
				row.side = &popupItem{action{icon: "text", label: "Open script in editor"}, func() { e.closeSheet(); p.source() }}
			} else if p.event {
				row.side = &popupItem{action{icon: "close", label: "Dismiss"}, func() { e.dismiss(p.key) }}
			} else if p.fix != nil && e.canFix() == nil {
				row.side = &popupItem{action{icon: "check", label: "Fix"}, func() { e.closeSheet(); p.fix() }}
			}
			rows = append(rows, row)
		}
		return rows
	}})
}

// pollOutput runs once a tick, whatever is on screen.
func (e *studio) pollOutput(now time.Time) {
	e.pollProblems(now)
	e.pollLog(now)
}

// pollLog paints new lines, but only if the log shows and not for each line.
func (e *studio) pollLog(now time.Time) {
	o := &e.out
	if o.tab == logTab && e.outputShown() && now.Sub(o.drawnAt) >= logPaintGap && o.log.revision() != o.drawn {
		o.drawnAt = now
		e.painted = image.Point{}
	}
}

func (e *studio) paintProblems(p painter, list []problem) {
	o := &e.out
	o.top = max(0, min(o.top, len(list)-o.shown))
	if len(list) == 0 {
		e.paintEmptyOutput(p)
		return
	}
	for i, it := range list[o.top:min(len(list), o.top+o.shown)] {
		r := e.outputLine(i)
		x1 := r.Max.X - 6
		where, text := e.problemParts(it)
		id := "output/problem/" + it.key
		if p.over(r) {
			p.box(r, 4, theme.Steel, theme.Steel)
		}
		if it.event { // inside the row, so it comes first
			x1 -= 24
			p.iconButton(image.Rect(x1, r.Min.Y, x1+22, r.Max.Y), "close", 12, button{name: e.say("Dismiss") + " " + text, raw: true, field: id + "/dismiss", do: func() { e.dismiss(it.key) }})
		}
		if it.source != nil {
			x1 -= 24
			p.iconButton(image.Rect(x1, r.Min.Y, x1+22, r.Max.Y), "text", 13, button{name: "Open script in editor", field: id + "/source", tip: "Open script in editor", do: it.source})
		}
		x1 = e.paintFix(p, r, x1, it)
		x := p.outputSeverity(r, it.severity())
		full := strings.TrimPrefix(where+": "+text, ": ")
		tip := ""
		if where != "" {
			w := min(148, max(76, r.Dx()/6))
			p.own().text(image.Rect(x, r.Min.Y, x+w, r.Max.Y), where, theme.Small, theme.Bright, true)
			if p.own().width(where, theme.Small, true) > w {
				tip = full
			}
			x += w + 8
		}
		room := image.Rect(x, r.Min.Y, x1-4, r.Max.Y)
		p.own().text(room, text, theme.Small, theme.Soft, false)
		if p.own().width(text, theme.Small, false) > room.Dx() {
			tip = full
		}
		p.register(r, button{name: full, raw: true, role: "listitem", field: id, tip: tip, value: p.say(levelName(it.severity())), do: func() {
			if it.open != nil {
				it.open()
			}
		}})
	}
	p.scroll(o.area.Max.X, o.area.Min.Y, o.area.Max.Y, o.top, o.shown, len(list))
}

// outputLine is where row i of the panel lies.
func (e *studio) outputLine(i int) image.Rectangle {
	a := e.out.area
	y := a.Min.Y + outputRow*i
	return image.Rect(a.Min.X+outputInside-2, y, a.Max.X-outputInside, y+outputRow-1)
}

func (e *studio) paintLog(p painter, lines []logLine) {
	o := &e.out
	if len(lines) == 0 {
		e.paintEmptyOutput(p)
		return
	}
	top := e.logTop(lines)
	clock := o.area.Dx() >= 480
	for i, l := range lines[top:min(len(lines), top+o.shown)] {
		r := e.outputLine(i)
		switch {
		case l.n == o.picked:
			p.box(r, 4, theme.Selected, theme.Selected)
		case p.over(r):
			p.box(r, 4, theme.Steel, theme.Steel)
		}
		x := p.outputSeverity(r, l.level)
		if clock {
			p.text(image.Rect(x, r.Min.Y, x+62, r.Max.Y), l.at.Format("15:04:05"), theme.Small, theme.Quiet, false)
			x += 66
		}
		p.own().text(image.Rect(x, r.Min.Y, x+52, r.Max.Y), l.from, theme.Small, theme.Soft, true)
		x += 60
		room := image.Rect(x, r.Min.Y, r.Max.X-6, r.Max.Y)
		text := strings.ReplaceAll(l.text, "\t", "    ")
		p.own().text(room, text, theme.Small, theme.Bright, false)
		tip := ""
		if p.own().width(text, theme.Small, false) > room.Dx() {
			tip = l.text[:min(len(l.text), 600)]
		}
		p.register(r, button{name: l.text, raw: true, value: p.say(levelName(l.level)) + " · " + l.from + " · " + l.at.Format("15:04:05"), role: "listitem", selected: l.n == o.picked, field: fmt.Sprintf("output/line/%d", l.n), tip: strings.ToValidUTF8(tip, ""), do: func() {
			if o.picked == l.n {
				o.picked = 0
				return
			}
			o.picked = l.n
			if !o.scrolled { // the line must not run away
				o.scrolled, o.at = true, lines[top].n
			}
		}})
	}
	p.scroll(o.area.Max.X, o.area.Min.Y, o.area.Max.Y, top, o.shown, len(lines))
}

// logTop is the first line to show.
func (e *studio) logTop(lines []logLine) int {
	o := &e.out
	end := max(0, len(lines)-o.shown)
	if !o.scrolled {
		return end
	}
	at, _ := slices.BinarySearchFunc(lines, o.at, func(l logLine, n uint64) int {
		switch {
		case l.n < n:
			return -1
		case l.n > n:
			return 1
		}
		return 0
	})
	return min(at, end)
}

// moveOutput scrolls by rows. At its end the log follows new lines again.
func (e *studio) moveOutput(rows int) {
	o := &e.out
	e.painted = image.Point{}
	if o.tab == problemsTab {
		list, _ := e.filteredProblems(e.problems())
		o.top = max(0, min(o.top+rows, len(list)-o.shown))
		return
	}
	lines, _ := o.log.find(o.level, o.find.text)
	if len(lines) == 0 {
		return
	}
	end := max(0, len(lines)-o.shown)
	top := max(0, min(e.logTop(lines)+rows, end))
	o.scrolled, o.at = top < end, lines[top].n
}

// scrollOutput takes a turn of the wheel over the panel.
func (e *studio) scrollOutput(pt image.Point, dy float32) bool {
	o := &e.out
	if !e.outputShown() || e.menu != nil || e.panelOpen || !pt.In(e.outputRect(e.size)) {
		return false
	}
	o.wheel += dy * wheelRows
	if rows := int(o.wheel); rows != 0 {
		o.wheel -= float32(rows)
		e.moveOutput(rows)
	}
	return true
}

func (e *studio) copyLog() {
	o := &e.out
	lines, _ := o.log.find(o.level, o.find.text)
	if at := slices.IndexFunc(lines, func(l logLine) bool { return l.n == o.picked }); at >= 0 {
		lines = lines[at : at+1]
	}
	if e.win == nil {
		return
	}
	if err := e.win.ClipboardWrite(logText(lines)); err != nil {
		e.fail(fmt.Errorf("copy: %w", err))
		return
	}
	e.status = "Copied " + plural(len(lines), "line")
}

func logText(lines []logLine) string {
	var b strings.Builder
	for _, l := range lines {
		fmt.Fprintf(&b, "%s %s %s\n", l.at.Format("15:04:05"), l.from, l.text)
	}
	return b.String()
}

// outputKey takes a key press while the active search box has the keyboard.
func (e *studio) outputKey(key platform.Key, ctrl bool) bool {
	o := &e.out
	if !o.typing {
		return false
	}
	if !e.outputShown() || key == keyPlay || ctrl && key == platform.KeyS {
		o.typing = false
		e.painted = image.Point{}
		return false
	}
	find := o.search()
	old := find.text
	page := max(1, o.shown-1)
	switch key {
	case platform.KeyEscape:
		o.typing, *find = false, lineEdit{}
	case platform.KeyEnter, platform.KeyNumpadEnter, platform.KeyTab:
		o.typing, find.all = false, false
	case platform.KeyUp:
		e.moveOutput(-1)
	case platform.KeyDown:
		e.moveOutput(1)
	case platform.KeyPageUp:
		e.moveOutput(-page)
	case platform.KeyPageDown:
		e.moveOutput(page)
	default:
		if _, err := e.lineKey(find, key, ctrl, maxLogFind); err != nil {
			e.fail(err)
		}
	}
	if old != find.text {
		o.resetPosition()
	}
	e.painted = image.Point{}
	return true
}

func (e *studio) outputText(r rune) bool {
	if !e.out.typing {
		return false
	}
	if unicode.IsPrint(r) && !e.ctrl {
		_ = e.out.search().insert(string(r), maxLogFind)
		e.out.resetPosition()
		e.painted = image.Point{}
	}
	return true
}

// paintOutputButtons draws the count of the problems and the way to the log
// at the left of the status bar, and returns where the status may start.
func (e *studio) paintOutputButtons(p painter, y int) int {
	x := 8
	n, hard := 0, false
	for _, it := range e.problems() {
		n++
		hard = hard || !it.warn
	}
	icon, tint, count := "check", uint32(theme.Quiet), ""
	if n > 0 {
		icon, tint, count = "warning", theme.Warn, fmt.Sprint(n)
		if hard {
			tint = theme.Danger
		}
		if n >= maxProblems {
			count = fmt.Sprintf("%d+", maxProblems)
		}
	}
	draw := func(w int, icon string, tint uint32, label string, on bool, b button) {
		r := image.Rect(x, y+5, x+w, y+footH-5)
		if on {
			p.box(r, 5, theme.Selected, theme.Selected)
			if tint == theme.Quiet {
				tint = theme.Jade
			}
		} else if p.over(r) {
			p.box(r, 5, theme.Raised, theme.Bevel)
		}
		p.icon(icon, r.Min.X+15, y+footH/2, 14, tint)
		p.text(image.Rect(r.Min.X+26, r.Min.Y, r.Max.X, r.Max.Y), label, theme.Small, theme.Bright, true)
		b.selected = on
		p.register(r, b)
		x = r.Max.X + 2
	}
	w := 30
	if count != "" {
		w += p.width(count, theme.Small, true) + 5
	}
	value := "none"
	if n > 0 {
		value = count
	}
	label := count
	showLabels := p.size.X >= 1120 && e.conflict == nil && (e.failed == "" || e.status != e.failed) && e.program == nil
	if showLabels {
		label = p.say("Problems")
		if count != "" {
			label += "  " + count
		}
		w = p.own().width(label, theme.Small, true) + 36
	}
	draw(w, icon, tint, label, e.out.tab == problemsTab && e.outputShown(), button{name: "Problems", value: value, shortcut: "Ctrl+Shift+M", field: "output/problems", do: func() { e.openOutput(problemsTab) }})
	if e.viewIndex() < 2 {
		w, label = 30, ""
		if showLabels {
			label = "Log"
			w = p.width(label, theme.Small, true) + 36
		}
		draw(w, "console", theme.Quiet, label, e.out.tab == logTab && e.outputShown(), button{name: "Log", shortcut: "Ctrl+Shift+J", field: "output/log", do: func() { e.openOutput(logTab) }})
	}
	p.vline(x+1, y+9, y+footH-9, theme.Bevel)
	return x + 12
}

// paintNotice keeps the last error in sight, beside what Studio says now,
// and returns where that may go on.
func (e *studio) paintNotice(p painter, x, y int) int {
	it, ok := e.notice()
	if !ok || e.conflict != nil {
		return x
	}
	limit := p.size.X * 45 / 100
	if e.status == "" || e.noticed() {
		limit = p.size.X * 7 / 10
	}
	text := e.problemLabel(it)
	p = p.own()
	text = strings.Join(strings.Fields(text), " ")
	r := image.Rect(x, y+5, min(limit, x+p.width(text, theme.Small, false)+2), y+footH-5)
	ink := uint32(theme.Danger)
	if p.over(r) {
		ink = theme.Bright
	}
	p.text(r, text, theme.Small, ink, false)
	p.register(r, button{name: text, raw: true, field: "output/notice", tip: text, do: func() {
		if it.open != nil {
			it.open()
		} else if e.out.tab != problemsTab || !e.outputShown() {
			e.openOutput(problemsTab)
		}
	}})
	c := image.Rect(r.Max.X+4, y+7, r.Max.X+26, y+footH-7)
	p.iconButton(c, "close", 12, button{name: "Dismiss the error", field: "output/dismiss", do: func() { e.dismiss(it.key) }})
	return c.Max.X + 12
}

// noticed reports whether the status only repeats the error beside it.
func (e *studio) noticed() bool {
	_, ok := e.notice()
	return ok && e.conflict == nil && e.status == e.failed
}

// studioInput takes what is for Studio and not for the running Go game: the
// panel below it, and the keys of a game that is paused.
func (e *studio) studioInput(ev core.InputEvent, x, y float32) bool {
	g := &e.game
	keep := func() bool { // its release is not for the game either
		if g.captured == nil {
			g.captured = map[platform.Key]bool{}
		}
		g.captured[ev.Code] = true
		return true
	}
	switch {
	case ev.Kind == core.InputScroll:
		pt, _, ok := e.logicalAt(x, y)
		return ok && e.scrollOutput(pt, ev.Y)
	case ev.Kind == core.InputText:
		return e.outputText(rune(ev.X)) || e.held
	case ev.Kind != core.InputPress:
		return false
	case ev.Device == core.DeviceMouse:
		e.out.typing = false
		e.painted = image.Point{}
		return e.held && image.Pt(int(x), int(y)).In(e.panel(e.win.FramebufferSize()))
	case ev.Device != core.DeviceKeyboard:
		return e.held
	}
	switch ev.Code {
	case platform.KeyLeftControl, platform.KeyRightControl, platform.KeyLeftShift, platform.KeyRightShift:
		return false
	}
	if int(ev.Code) == int(platform.KeyF1)+e.options().PlayKey-1 {
		return false
	}
	if e.restartKey(ev.Code) {
		return true
	}
	if e.out.typing && e.outputKey(ev.Code, g.heldCtrl) {
		return keep()
	}
	if !e.held || e.access.focus != "" || g.heldCtrl || ev.Code == platform.KeyEscape {
		return false
	}
	switch ev.Code {
	case platform.KeySpace:
		e.hold(false)
	case platform.KeyPeriod:
		e.stepPlay()
	}
	return keep()
}

// overGame reports whether a control works while the Go preview has the
// keyboard and the mouse.
func overGame(b button) bool {
	return b.key == keyPlay || strings.HasPrefix(b.field, "worker/") || strings.HasPrefix(b.field, "play/") || strings.HasPrefix(b.field, "output/")
}
