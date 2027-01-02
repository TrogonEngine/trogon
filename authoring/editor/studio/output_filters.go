package studio

import (
	"fmt"
	"image"
	"slices"
	"strconv"
	"strings"

	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// The two tabs keep their queries and filters independently.
func (o *output) search() *lineEdit {
	if o.tab == problemsTab {
		return &o.problemFind
	}
	return &o.find
}

func (o *output) severity() *logLevel {
	if o.tab == problemsTab {
		return &o.problemLevel
	}
	return &o.level
}

func (o *output) resetPosition() {
	o.wheel = 0
	if o.tab == problemsTab {
		o.top = 0
		return
	}
	o.scrolled, o.picked = false, 0
}

func (o *output) clearFilters() {
	*o.search(), *o.severity(), o.typing = lineEdit{}, logInfo, false
	o.resetPosition()
}

func (it problem) severity() logLevel {
	if it.warn {
		return logWarn
	}
	return logError
}

// Translate Studio's labels separately from paths, object names and diagnostics.
func (e *studio) problemParts(it problem) (where, text string) {
	where, text = it.where, it.text
	if it.label {
		where = e.say(where)
	}
	if !it.raw {
		text = e.say(text)
	} else if detail, ok := strings.CutPrefix(text, "Script paused"+statusGap); ok {
		text = e.say("Script paused") + statusGap + detail
	}
	return where, text
}

func (e *studio) problemLabel(it problem) string {
	where, text := e.problemParts(it)
	return strings.TrimPrefix(where+": "+text, ": ")
}

func (e *studio) matchesProblem(it problem, query string) bool {
	if query == "" {
		return true
	}
	return matches(query, it.where+" "+it.text+" "+e.problemLabel(it))
}

// list is the snapshot returned by problems, never the live slices.
func (e *studio) filteredProblems(list []problem) ([]problem, outputCounts) {
	var counts outputCounts
	rows := list[:0]
	for _, it := range list {
		if !e.matchesProblem(it, e.out.problemFind.text) {
			continue
		}
		level := it.severity()
		counts.add(level)
		if e.out.problemLevel == logInfo || e.out.problemLevel == level {
			rows = append(rows, it)
		}
	}
	return rows, counts
}

func (e *studio) paintOutput(p painter) {
	o := &e.out
	o.area = image.Rectangle{}
	if !e.outputShown() {
		return
	}
	r := e.outputRect(p.size)
	p.fill(r, theme.Rail)
	header := image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+32)
	if r.Dx() >= 800 {
		header.Max.Y += 6
	}
	p.fill(header, theme.Coal)
	p.hline(r.Min.X, r.Max.X, header.Max.Y, theme.Seam)
	problems := e.problems()
	var lines []logLine
	var counts outputCounts
	total := len(problems)
	if o.tab == problemsTab {
		problems, counts = e.filteredProblems(problems)
	} else {
		lines, counts, o.drawn = o.log.filter(o.level, o.find.text)
		if o.picked != 0 && !slices.ContainsFunc(lines, func(l logLine) bool { return l.n == o.picked }) {
			o.picked = 0
		}
	}
	filters := e.paintOutputHeader(p, header, total, lines)
	top := header.Max.Y + 2
	if r.Dx() < 800 {
		filters = image.Rect(r.Min.X+8, top+2, r.Max.X-8, top+28)
		top = filters.Max.Y + 6
	}
	o.area = image.Rect(r.Min.X, top, r.Max.X, r.Max.Y-3)
	o.shown = max(1, o.area.Dy()/outputRow)
	e.paintOutputFilters(p, filters, counts)
	if o.tab == problemsTab {
		e.paintProblems(p, problems)
	} else {
		e.paintLog(p, lines)
	}
}

func (e *studio) paintOutputHeader(p painter, r image.Rectangle, total int, lines []logLine) image.Rectangle {
	o := &e.out
	x, y := r.Min.X+8, (r.Min.Y+r.Max.Y)/2-16
	title := ""
	for _, t := range []struct {
		tab   outputTab
		label string
	}{{problemsTab, "Problems"}, {logTab, "Log"}} {
		label := t.label
		if t.tab == problemsTab && total > 0 {
			label = fmt.Sprintf("Problems  %d", total)
		}
		on := o.tab == t.tab
		b := image.Rect(x, r.Min.Y, x+p.width(label, theme.Small, true)+16, r.Max.Y)
		ink := uint32(theme.Quiet)
		if on {
			title = t.label
			ink = theme.Bright
			p.fill(image.Rect(x, r.Max.Y-2, b.Max.X, r.Max.Y), theme.Jade)
		} else if p.over(b) {
			ink = theme.Bright
		}
		p.put(b, label, theme.Small, ink, on, alignMid)
		p.register(b, button{name: t.label, role: "tab", selected: on, field: "output/tab/" + t.label, do: func() {
			if !on {
				e.openOutput(t.tab)
			}
		}})
		x = b.Max.X + 2
	}
	end := r.Max.X - 6
	tool := func(icon, name, tip string, off bool, do func()) {
		box := image.Rect(end-26, y+3, end, y+29)
		b := button{name: name, field: "output/" + icon, tip: tip, disabled: off, do: do}
		if off {
			p.icon(icon, end-13, y+16, 14, theme.Bevel)
			p.register(box, b)
		} else {
			p.iconButton(box, icon, 14, b)
		}
		end = box.Min.X - 2
	}
	tool("close", "Close the panel", "", false, func() { e.openOutput(o.tab) })
	p.help(end-helpSize, y+16, title)
	end -= helpSize + 4
	if o.tab == problemsTab {
		tool("check", "Dismiss all", "Take away the errors that happened. What is still wrong stays.", len(o.events) == 0, func() {
			for _, it := range slices.Clone(o.events) {
				e.dismiss(it.key)
			}
		})
		return image.Rect(x+10, y+3, end-8, y+29)
	}
	tool("trash", "Clear the log", "Clear all lines, including hidden ones.", len(lines) == 0 && o.level == logInfo && o.find.text == "", func() { o.log.clear(); o.clearFilters() })
	copyLabel := "Copy matching lines"
	if o.picked != 0 {
		copyLabel = "Copy selected line"
	}
	tool("copy", copyLabel, copyLabel, len(lines) == 0, e.copyLog)
	return image.Rect(x+10, y+3, end-8, y+29)
}

func (e *studio) paintOutputFilters(p painter, r image.Rectangle, counts outputCounts) {
	o := &e.out
	level := o.severity()
	names := [3]string{"All", "Warnings", "Errors"}
	fields := [3]string{"output/all", "output/level", "output/errors"}
	right := r.Max.X
	// Drop only the visible numbers at the narrowest dock widths.
	widths := [3]int{}
	for i, name := range names {
		widths[i] = p.width(name, theme.Small, true) + 16
	}
	countsWidth := 0
	for i := range names {
		countsWidth += p.width(strconv.Itoa(counts[i]), theme.Small, true) + 8
	}
	showCounts := r.Dx()-widths[0]-widths[1]-widths[2]-countsWidth >= 136
	for i := len(names) - 1; i >= 0; i-- {
		name, n := names[i], strconv.Itoa(counts[i])
		width := widths[i]
		if showCounts {
			width += p.width(n, theme.Small, true) + 8
		}
		box := image.Rect(right-width, r.Min.Y, right, r.Max.Y)
		on := *level == logLevel(i)
		ink := uint32(theme.Soft)
		if on {
			p.box(box, 5, theme.Selected, theme.Selected)
			ink = theme.Jade
		} else if p.over(box) {
			p.box(box, 5, theme.Raised, theme.Raised)
		}
		p.text(image.Rect(box.Min.X+8, box.Min.Y, right, box.Max.Y), name, theme.Small, ink, true)
		if showCounts {
			if counts[i] != 0 && i != 0 {
				ink = levelInk(logLevel(i))
			}
			p.put(image.Rect(box.Min.X, box.Min.Y, right-8, box.Max.Y), n, theme.Small, ink, true, alignRight)
		}
		p.register(box, button{name: name, value: n, field: fields[i], selected: on, do: func() { *level = logLevel(i); o.resetPosition() }})
		right = box.Min.X - 3
	}
	r.Max.X = right - 5
	e.paintOutputFind(p, r)
}

func (e *studio) paintOutputFind(p painter, r image.Rectangle) {
	o := &e.out
	find := o.search()
	name := "Find in the log"
	if o.tab == problemsTab {
		name = "Find a problem"
	}
	in := p.well(r, o.typing)
	if find.text != "" {
		c := image.Rect(r.Max.X-25, r.Min.Y+1, r.Max.X-1, r.Max.Y-1)
		p.iconButton(c, "close", 12, button{name: "Clear search", field: "output/clear-search", do: func() {
			*find = lineEdit{}
			o.resetPosition()
			o.typing = true
		}})
		r.Max.X, in.Max.X = c.Min.X, c.Min.X-2
	}
	if in.Dx() > 90 {
		p.icon("search", in.Min.X+6, r.Min.Y+13, 13, theme.Quiet)
		in.Min.X += 19
	}
	switch {
	case o.typing:
		p.own().line(in, find)
	case find.text != "":
		p.own().text(in, find.text, theme.Small, theme.Bright, false)
	default:
		placeholder := name
		if p.width(placeholder, theme.Small, false) > in.Dx() {
			placeholder = "Search"
		}
		p.text(in, placeholder, theme.Small, theme.Quiet, false)
	}
	p.register(r, button{name: name, role: "searchbox", value: find.text, editing: o.typing, field: "output/find", do: func() {
		e.leaveControls()
		o.typing, *find = true, startLine(find.text)
	}})
}

func levelInk(level logLevel) uint32 {
	return [...]uint32{theme.Quiet, theme.Warn, theme.Danger}[level]
}

func levelName(level logLevel) string {
	return [...]string{"Info", "Warning", "Error"}[level]
}

func (p painter) outputSeverity(r image.Rectangle, level logLevel) int {
	mid, x := (r.Min.Y+r.Max.Y)/2, r.Min.X+6
	ink := levelInk(level)
	if level == logInfo {
		p.box(image.Rect(x+4, mid-3, x+10, mid+3), 3, ink, ink)
	} else {
		icon := "warning"
		if level == logError {
			icon = "close"
		}
		p.icon(icon, x+7, mid, 13, ink)
	}
	x += 20
	if r.Dx() >= 580 {
		p.named(level == logInfo).text(image.Rect(x, r.Min.Y, x+58, r.Max.Y), levelName(level), theme.Small, ink, true)
		x += 64
	}
	return x
}

func (e *studio) paintEmptyOutput(p painter) {
	o := &e.out
	r := o.area
	mid := (r.Min.Y + r.Max.Y) / 2
	filtered := o.search().text != "" || *o.severity() != logInfo
	title, description, icon, ink := "No problems found", "Files and scripts with errors appear here.", "check", uint32(theme.Jade)
	if o.tab == logTab {
		title, description, icon, ink = "No messages yet", o.emptyLog(), "console", theme.Soft
	}
	if filtered {
		title, icon, ink = "No matches found", "search", theme.Soft
		if o.tab == problemsTab {
			description = "Try another name or clear the filters."
		}
	}
	x, end := r.Min.X+16, r.Max.X-16
	if filtered {
		a := action{label: "Clear filters"}
		w := p.actionWidth(a)
		p.button(image.Rect(end-w, mid-15, end, mid+15), a, button{field: "output/reset", do: o.clearFilters})
		end -= w + 14
	}
	if end-x >= 286 {
		p.box(image.Rect(x, mid-18, x+36, mid+18), 8, theme.Coal, theme.Bevel)
		p.icon(icon, x+18, mid, 18, ink)
		x += 50
	}
	h := 20 + min(2, len(p.wrap(description, end-x)))*17
	p.text(image.Rect(x, mid-h/2, end, mid-h/2+20), title, theme.Body, theme.Bright, true)
	p.paragraph(x, end, mid-h/2+22, description, theme.Quiet, 2)
}
