package studio

import (
	"errors"
	"fmt"
	"image"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/trogonengine/trogon/core"
	"github.com/trogonengine/trogon/core/contracts/platform"
	theme "github.com/trogonengine/ui/style/studio"
)

// The output panel lies under the view and shows the problems or the log.
// The view gets smaller for it, so that nothing of the scene is covered.
type output struct {
	problems
	log logStore

	tab    outputTab
	level  logLevel // the lowest that shows
	find   lineEdit
	typing bool // the search field has the keyboard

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
	outputHead   = 38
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
			if !matches(query, p.where+" "+p.text) {
				continue
			}
			row := sheetRow{id: p.key, icon: "warning", label: strings.TrimPrefix(p.where+": "+p.text, ": "), dim: p.warn, do: func() {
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

func (e *studio) paintOutput(p painter) {
	o := &e.out
	o.area = image.Rectangle{}
	if !e.outputShown() {
		return
	}
	r := e.outputRect(p.size)
	p.fill(r, theme.Rail)
	p.hline(r.Min.X, r.Max.X, r.Min.Y+outputHead-1, theme.Seam)
	mid := r.Min.Y + outputHead/2
	x := r.Min.X + outputInside
	list := e.problems()
	for _, t := range []struct {
		tab   outputTab
		label string
		count int
	}{{problemsTab, "Problems", len(list)}, {logTab, "Log", 0}} {
		label := t.label
		if t.count > 0 {
			label = fmt.Sprintf("%s  %d", label, t.count)
		}
		on := o.tab == t.tab
		w := p.width(label, theme.Small, true) + 20
		b := image.Rect(x, mid-13, x+w, mid+13)
		ink := uint32(theme.Quiet)
		switch {
		case on:
			p.box(b, 5, theme.Raised, theme.Bevel)
			ink = theme.Bright
		case p.over(b):
			ink = theme.Bright
		}
		p.put(b, label, theme.Small, ink, on, alignMid)
		p.register(b, button{name: t.label, role: "tab", selected: on, field: "output/tab/" + t.label, do: func() {
			if o.tab != t.tab {
				e.openOutput(t.tab)
			}
		}})
		x = b.Max.X + 4
	}
	end := r.Max.X - outputInside
	tool := func(icon, name, tip string, off bool, do func()) {
		b := image.Rect(end-26, mid-13, end, mid+13)
		if off {
			p.icon(icon, (b.Min.X+b.Max.X)/2, mid, 14, 0x5f666d)
			p.register(b, button{name: name, field: "output/" + icon, tip: tip, disabled: true})
		} else {
			p.iconButton(b, icon, 14, button{name: name, field: "output/" + icon, tip: tip, do: do})
		}
		end = b.Min.X - 2
	}
	tool("close", "Close the panel", "", false, func() { e.openOutput(o.tab) })
	x = p.help(x+2, mid, map[outputTab]string{problemsTab: "Problems", logTab: "Log"}[o.tab])
	o.area = image.Rect(r.Min.X, r.Min.Y+outputHead+2, r.Max.X, r.Max.Y-4)
	o.shown = max(1, o.area.Dy()/outputRow)
	if o.tab == problemsTab {
		tool("check", "Dismiss all", "Take away the errors that happened. What is still wrong stays.", len(o.events) == 0, func() {
			for _, p := range slices.Clone(o.events) {
				e.dismiss(p.key)
			}
		})
		e.paintProblems(p, list)
		return
	}
	lines, gen := o.log.find(o.level, o.find.text)
	o.drawn = gen
	tool("trash", "Clear the log", "", len(lines) == 0 && o.find.text == "" && o.level == logInfo, func() { o.log.clear(); o.picked, o.scrolled = 0, false })
	tool("copy", "Copy", "Copy the line that is selected, or all that shows here.", len(lines) == 0, e.copyLog)
	names := []string{"All", "Warnings", "Errors"}
	b := image.Rect(end-86, mid-13, end-2, mid+13)
	p.button(b, action{label: names[o.level]}, button{name: "Show in the log", value: names[o.level], field: "output/level", tip: "All lines, warnings and errors, or only errors.", do: func() {
		o.level, o.scrolled = (o.level+1)%3, false
	}})
	end = b.Min.X - 6
	if find := image.Rect(max(x+6, end-220), mid-13, end, mid+13); find.Dx() >= 60 {
		e.paintLogFind(p, find)
	}
	e.paintLog(p, lines)
}

func (e *studio) paintLogFind(p painter, r image.Rectangle) {
	o := &e.out
	in := p.well(r, o.typing)
	switch {
	case o.typing:
		p.line(in, &o.find)
	case o.find.text != "":
		p.own().text(in, o.find.text, theme.Small, theme.Bright, false)
	default:
		p.text(in, "Find in the log", theme.Small, theme.Quiet, false)
	}
	p.register(r, button{name: "Find in the log", role: "searchbox", value: o.find.text, editing: o.typing, field: "output/find", do: func() {
		e.leaveControls()
		o.typing, o.find = true, startLine(o.find.text)
	}})
}

func (e *studio) paintProblems(p painter, list []problem) {
	o := &e.out
	o.top = max(0, min(o.top, len(list)-o.shown))
	if len(list) == 0 {
		p.text(image.Rect(o.area.Min.X+outputInside+4, o.area.Min.Y, o.area.Max.X, o.area.Min.Y+outputRow), emptyProblems, theme.Small, theme.Quiet, false)
		return
	}
	for i, it := range list[o.top:min(len(list), o.top+o.shown)] {
		r := e.outputLine(i)
		tint := uint32(theme.Danger)
		if it.warn {
			tint = theme.Warn
		}
		mid, x1 := (r.Min.Y+r.Max.Y)/2, r.Max.X-6
		id := "output/problem/" + it.key
		if p.over(r) {
			p.box(r, 4, theme.Steel, theme.Steel)
		}
		if it.event { // inside the row, so it comes first
			x1 -= 24
			p.iconButton(image.Rect(x1, r.Min.Y, x1+22, r.Max.Y), "close", 12, button{name: "Dismiss " + it.text, field: id + "/dismiss", do: func() { e.dismiss(it.key) }})
		}
		if it.source != nil {
			x1 -= 24
			p.iconButton(image.Rect(x1, r.Min.Y, x1+22, r.Max.Y), "text", 13, button{name: "Open script in editor", field: id + "/source", tip: "Open script in editor", do: it.source})
		}
		x1 = e.paintFix(p, r, x1, it)
		x := r.Min.X + 6
		p.icon("warning", x+7, mid, 13, tint)
		x += 22
		if it.where != "" {
			x = p.text(image.Rect(x, r.Min.Y, x+min(180, r.Dx()/3), r.Max.Y), it.where, theme.Small, theme.Bright, true) + 10
		}
		room := image.Rect(x, r.Min.Y, x1-4, r.Max.Y)
		p.text(room, it.text, theme.Small, theme.Soft, false)
		tip := ""
		if p.width(it.text, theme.Small, false) > room.Dx() {
			tip = it.text
		}
		p.register(r, button{name: strings.TrimPrefix(it.where+": "+it.text, ": "), role: "listitem", field: id, tip: tip, do: func() {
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
		p.text(image.Rect(o.area.Min.X+outputInside+4, o.area.Min.Y, o.area.Max.X, o.area.Min.Y+outputRow), o.emptyLog(), theme.Small, theme.Quiet, false)
		return
	}
	top := e.logTop(lines)
	clock := o.area.Dx() >= 480
	for i, l := range lines[top:min(len(lines), top+o.shown)] {
		r := e.outputLine(i)
		ink := uint32(theme.Soft)
		switch l.level {
		case logWarn:
			ink = theme.Warn
		case logError:
			ink = theme.Danger
		}
		switch {
		case l.n == o.picked:
			p.box(r, 4, theme.Selected, theme.Selected)
		case p.over(r):
			p.box(r, 4, theme.Steel, theme.Steel)
		}
		x := r.Min.X + 6
		if clock {
			p.text(image.Rect(x, r.Min.Y, x+62, r.Max.Y), l.at.Format("15:04:05"), theme.Small, theme.Quiet, false)
			x += 66
		}
		p.own().text(image.Rect(x, r.Min.Y, x+46, r.Max.Y), l.from, theme.Small, theme.Quiet, false)
		x += 50
		room := image.Rect(x, r.Min.Y, r.Max.X-6, r.Max.Y)
		text := strings.ReplaceAll(l.text, "\t", "    ")
		p.own().text(room, text, theme.Small, ink, false)
		tip := ""
		if p.width(text, theme.Small, false) > room.Dx() {
			tip = l.text[:min(len(l.text), 600)]
		}
		p.register(r, button{name: l.text, value: l.from, role: "listitem", selected: l.n == o.picked, field: fmt.Sprintf("output/line/%d", l.n), tip: strings.ToValidUTF8(tip, ""), do: func() {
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
		o.top = max(0, min(o.top+rows, len(e.problems())-o.shown))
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

// outputKey takes a key press while the search of the log has the keyboard.
func (e *studio) outputKey(key platform.Key, ctrl bool) bool {
	o := &e.out
	if !o.typing {
		return false
	}
	if o.tab != logTab || !e.outputShown() || key == keyPlay || ctrl && key == platform.KeyS {
		o.typing = false
		e.painted = image.Point{}
		return false
	}
	page := max(1, o.shown-1)
	switch key {
	case platform.KeyEscape:
		o.typing, o.find = false, lineEdit{}
	case platform.KeyEnter, platform.KeyNumpadEnter, platform.KeyTab:
		o.typing, o.find.all = false, false
	case platform.KeyUp:
		e.moveOutput(-1)
	case platform.KeyDown:
		e.moveOutput(1)
	case platform.KeyPageUp:
		e.moveOutput(-page)
	case platform.KeyPageDown:
		e.moveOutput(page)
	default:
		if _, err := e.lineKey(&o.find, key, ctrl, maxLogFind); err != nil {
			e.fail(err)
		}
	}
	e.painted = image.Point{}
	return true
}

func (e *studio) outputText(r rune) bool {
	if !e.out.typing {
		return false
	}
	if unicode.IsPrint(r) && !e.ctrl {
		_ = e.out.find.insert(string(r), maxLogFind)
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
		if on || p.over(r) {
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
	draw(w, icon, tint, count, e.out.tab == problemsTab && e.outputShown(), button{name: "Problems", value: value, shortcut: "Ctrl+Shift+M", field: "output/problems", do: func() { e.openOutput(problemsTab) }})
	if e.viewIndex() < 2 {
		draw(30, "console", theme.Quiet, "", e.out.tab == logTab && e.outputShown(), button{name: "Log", shortcut: "Ctrl+Shift+J", field: "output/log", do: func() { e.openOutput(logTab) }})
	}
	return x + 8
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
	text := it.text
	if it.where != "" {
		text = it.where + ": " + text
	}
	text = strings.Join(strings.Fields(text), " ")
	r := image.Rect(x, y+5, min(limit, x+p.width(text, theme.Small, false)+2), y+footH-5)
	ink := uint32(theme.Danger)
	if p.over(r) {
		ink = theme.Bright
	}
	p.text(r, text, theme.Small, ink, false)
	p.register(r, button{name: text, field: "output/notice", tip: text, do: func() {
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
