package studio

import (
	"fmt"
	"image"
	"slices"
	"strings"
	"unicode"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"

	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

func (e *studio) toggleSettings() {
	if e.apply != nil || e.draft != nil {
		e.togglePanel()
	}
}

func (e *studio) togglePanel() {
	if e.play != nil || e.design.live != nil || e.drag != nil || e.design.button {
		return
	}
	if e.draft != nil {
		e.draft = nil
		e.page = 0
	}
	e.panelOpen = !e.panelOpen
	e.searching, e.query, e.resultPage = false, "", 0
	e.ctrl, e.design.mods, e.design.held = false, 0, 0
	e.buttons = e.buttons[:0]
	e.painted = image.Point{}
	if !e.prefsFailed {
		e.prefsMessage = ""
	}
}

func durationLabel(seconds int) string {
	if seconds >= 3600 {
		return fmt.Sprintf("%d h", seconds/3600)
	}
	if seconds >= 60 {
		return fmt.Sprintf("%d min", seconds/60)
	}
	return fmt.Sprintf("%d sec", seconds)
}

const settingsRows = 6

func (e *studio) searchText(r rune) {
	if d := e.draft; d != nil && d.input != nil && unicode.IsPrint(r) {
		d.insert(string(r))
		e.painted = image.Point{}
		return
	}
	if !e.panelOpen || !e.searching || !unicode.IsPrint(r) || len([]rune(e.query)) >= 32 {
		return
	}
	e.query += string(r)
	e.resultPage = 0
	e.painted = image.Point{}
}

func (e *studio) settingsKey(key platform.Key, ctrl bool) {
	if e.projectKey(key, ctrl) {
		return
	}
	switch {
	case key == platform.KeyEscape:
		if e.query == "" && !e.searching && e.filtered() {
			e.draft.projectFilters = projectFilters{}
			e.resultPage = 0
			break
		}
		if e.query == "" && !e.searching {
			e.toggleSettings()
			return
		}
		e.query, e.searching, e.resultPage = "", false, 0
	case key == platform.KeyF && ctrl:
		e.searching = true
	case key == platform.KeyBackspace && e.searching && e.query != "":
		r := []rune(e.query)
		e.query = string(r[:len(r)-1])
		e.resultPage = 0
	case (e.query != "" || e.picking() || e.filtered()) && key == platform.KeyRight:
		e.resultPage++
	case (e.query != "" || e.picking() || e.filtered()) && key == platform.KeyLeft:
		e.resultPage = max(0, e.resultPage-1)
	case key == platform.KeyEnter:
		e.searching = false
	case key == platform.KeyTab || key == platform.KeyDown || key == platform.KeyUp:
		dir := 1
		if key == platform.KeyUp {
			dir = -1
		}
		s := e.options()
		n := len(s.sections())
		if e.draft != nil {
			n = len(e.draft.sections(e))
			e.draft.picker = nil
			e.draft.projectFilters = projectFilters{}
		}
		e.page = (e.page + dir + n) % n
		e.query, e.searching, e.resultPage = "", false, 0
	default:
		return
	}
	e.painted = image.Point{}
}

func (e *studio) matchingSettings(sections []settingsSection, q string) []setting {
	var rows []setting
	q = plainText(strings.TrimSpace(q))
	for _, page := range sections {
		for _, row := range page.rows {
			if strings.Contains(plainText(e.both(page.title)+" "+e.both(row.label)+" "+e.both(row.help)), q) {
				rows = append(rows, row)
			}
		}
	}
	return rows
}

func (e *studio) paintSettings(p painter) {
	opts := e.personal()
	pages := opts.sections()
	heading, icon := "Studio settings", "settings"
	if e.draft != nil {
		pages = e.draft.sections(e)
		heading, icon = "Project settings", "settings"
	}
	beside := e.settingsBeside()
	if beside {
		p.fill(image.Rect(e.viewRect(p.size).Max.X, 0, p.size.X, p.size.Y), theme.Edge)
	} else {
		p.fill(image.Rectangle{Max: p.size}, theme.Edge)
	}
	// Keep the five rows of a settings page visible at 960 × 600. On
	// larger displays share the extra height between rows in both columns.
	room := min(4, max(0, (p.size.Y-600)/32))
	pitch := 72 + 4*room
	width, height := min(952, p.size.X-80), 548+settingsRows*(pitch-72)
	x, y := (p.size.X-width)/2, (p.size.Y-height)/2
	if beside {
		width = besideWidth
		x = p.size.X - width - 16
	}
	e.paintWindowControls(p, min(topH, y))
	right, bottom, split := x+width, y+height, x+222
	inset := max(18, min(32, 26+(width-872)/8))
	left, edge := split+inset, right-inset
	p.box(image.Rect(x, y, right, bottom), 12, theme.Rail, theme.Bevel)
	p.box(image.Rect(x+1, y+1, split, bottom-1), 11, theme.Coal, theme.Coal)
	p.fill(image.Rect(split-12, y+1, split, bottom-1), theme.Coal)
	p.vline(split, y+1, bottom-1, theme.Seam)
	mid := 34
	if e.draft != nil {
		mid = 24 + room
	}
	p.icon(icon, x+31, y+mid, 20, theme.Jade)
	p.text(image.Rect(x+52, y, split-8, y+2*mid), heading, 17, theme.Bright, true)
	p.help(split-26, y+mid, heading)
	firstModule := slices.IndexFunc(pages, isModule)
	for i, page := range pages {
		if firstModule >= 0 && i > firstModule {
			break
		}
		if i == firstModule {
			page.title, page.icon = "Modules", "settings"
		}
		top, h := y+70+room+i*(40+2*room), 36+room
		if e.draft != nil {
			h = 29
			if firstModule >= 0 {
				h = 26
			}
			h += room
			top = y + 62 + 3*room + i*h
			if i >= 4 {
				top += 20 + 2*room
			}
			if i == 0 || i == 4 {
				group := "PROJECT"
				if i == 4 {
					group = "STUDIO"
				}
				p.text(image.Rect(x+26, top-19, split-10, top-1), group, theme.Caption, theme.Quiet, true)
			}
		}
		r := image.Rect(x+14, top, split-14, top+h)
		on := (e.page == i || i == firstModule && e.page >= i) && !e.filtered() && e.query == "" && (e.draft == nil || e.draft.mode == "")
		tint, fg := uint32(theme.Quiet), uint32(theme.Soft)
		if on {
			p.box(r, 6, theme.Selected, theme.Selected)
			tint, fg = theme.Jade, theme.Bright
		} else if p.over(r) {
			p.box(r, 6, theme.Steel, theme.Steel)
		}
		p.icon(page.icon, r.Min.X+20, top+h/2, 16, tint)
		p.text(image.Rect(r.Min.X+38, top, r.Max.X-4, top+h), page.title, theme.Body, fg, on)
		p.register(r, button{role: "tab", name: page.title, selected: on, field: "settings/" + page.icon, do: func() {
			if e.draft != nil {
				e.profilePage("")
			}
			e.page, e.query, e.resultPage, e.searching = i, "", 0, false
		}})
	}
	if e.draft != nil {
		e.profileTabs(p, x, bottom)
		if e.draft.mode != "" && !e.picking() {
			e.paintProfilePage(p, x, y, left, edge, bottom)
			return
		}
	}
	page := pages[e.page]
	title, rows := page.title, page.rows
	if isModule(page) {
		title = "Module settings"
	}
	projectSearch := e.draft != nil && !e.picking()
	if projectSearch {
		e.paintFilters(p, left, y)
	}
	if e.query != "" || e.picking() || e.filtered() {
		var matches []setting
		if e.picking() {
			matches = e.draft.pickRows(e.query)
		} else {
			matches = e.projectMatches(pages)
		}
		e.resultPage = min(e.resultPage, max(0, (len(matches)-1)/settingsRows))
		from := e.resultPage * settingsRows
		rows = matches[from:min(from+settingsRows, len(matches))]
		title = fmt.Sprintf("Search results (%d)", len(matches))
		if e.picking() {
			title = e.draft.picker.label
		}
		if e.filtered() && !e.picking() {
			title = fmt.Sprintf("Filtered (%d)", len(matches))
		}
		if len(matches) > settingsRows {
			px, py := left+170, y
			if projectSearch || beside {
				px, py = edge-120, y+55
			}
			p.put(image.Rect(px+29, py+14, px+90, py+54), fmt.Sprintf("%d / %d", e.resultPage+1, (len(matches)+settingsRows-1)/settingsRows), theme.Small, theme.Soft, true, alignMid)
			for i, label := range []string{"‹", "›"} {
				next := e.resultPage + i*2 - 1
				if next < 0 || next*settingsRows >= len(matches) {
					continue
				}
				l := px + i*89
				p.button(image.Rect(l, py+20, l+30, py+48), action{label: label}, button{field: fmt.Sprintf("settings/results/%d", next), do: func() { e.resultPage = next }})
			}
		}
	} else {
		p.button(image.Rect(edge-128, y+75, edge, y+103), action{label: "Reset section"}, button{field: "settings/section-reset", do: func() {
			if e.draft != nil {
				for _, row := range rows {
					row.control.reset()
				}
				return
			}
			opts.resetSection(e.page)
			e.change(opts)
		}})
	}
	e.paintShortcutsLink(p, title, image.Rect(edge-266, y+75, edge-136, y+103))
	search := image.Rect(edge-292, y+16, edge-40, y+52)
	p.text(image.Rect(left, y, min(left+167, search.Min.X-8), y+68), title, 17, theme.Bright, true)
	line, fg := uint32(theme.Bevel), uint32(theme.Quiet)
	if e.searching {
		line = theme.Jade
	}
	p.box(search, 6, theme.Coal, line)
	p.icon("search", search.Min.X+18, y+34, 15, theme.Quiet)
	label := e.query
	if label == "" && !e.searching {
		label = "Search settings"
		p.keycap(search.Max.X-10, y+34, "Ctrl+F", theme.Soft, theme.Bevel)
	} else {
		fg = theme.Bright
	}
	if e.searching {
		label += "|"
	}
	end := search.Max.X - 31
	if e.query == "" && !e.searching {
		end = search.Max.X - 72
	}
	p.named(e.query != "").text(image.Rect(search.Min.X+34, y+16, end, y+52), label, theme.Small, fg, false)
	if e.query != "" {
		clear := image.Rect(search.Max.X-31, y+18, search.Max.X-1, y+50)
		p.icon("close", clear.Min.X+15, y+34, 14, theme.Quiet)
		p.register(clear, button{name: "Clear search", field: "settings/clear", do: func() { e.query, e.resultPage = "", 0 }})
	}
	p.register(search, button{name: "Search settings", role: "searchbox", value: e.query, editing: e.searching, shortcut: "Ctrl+F", field: "settings/search", do: func() { e.searching = true }})
	close := image.Rect(edge-24, y+19, edge+6, y+49)
	if p.over(close) {
		p.box(close, 5, theme.Raised, theme.Raised)
	}
	p.icon("close", edge-9, y+34, 16, theme.Soft)
	p.register(close, button{name: "Close settings", shortcut: "Esc", field: "settings/close", do: e.toggleSettings})
	notice := "Applies to Studio across all your projects."
	if e.picking() {
		notice = "Type to filter, then select a value. Esc goes back."
		p.button(image.Rect(edge-92, y+75, edge, y+103), action{label: "Back"}, button{field: "project/back", do: e.closePicker})
	} else if e.query != "" || e.filtered() {
		notice = "Choose a section or press Esc to clear the search."
		if e.filtered() {
			notice = "Star a row to keep it in your personal favourites."
		}
		if e.draft != nil && e.draft.platform != "" {
			notice = "Module target · " + targetLabel(e.draft.platform)
		}
	} else {
		if isModule(page) {
			e.moduleBar(p, pages, left, y+75)
			notice = ""
			p.text(image.Rect(left+370, y+70, edge-130, y+108), rows[0].control.activation, theme.Caption, theme.Quiet, false)
		} else if e.draft != nil {
			switch page.icon {
			case "flag":
				notice = "Shared project information. Apply to save your changes."
			case "assets":
				notice = "Studio defaults apply on next open. Explicit flags win."
			case "light", "grid":
				notice = "Studio preview only. Changes take effect on Apply."
			case "play":
				notice = "Player defaults for games that read project settings."
			case "shaded-cube":
				notice = ""
				e.paintQuality(p, left, y+75)
			default:
				notice = "Inherit follows your personal Studio settings."
			}
		} else {
			switch page.icon {
			case "panel":
				notice = "Drag a scene panel title to swap sides."
				p.button(image.Rect(edge-276, y+75, edge-140, y+103), action{label: "Reset layout"}, button{field: "settings/layout-reset", do: func() {
					opts.HierarchyWidth, opts.InspectorWidth, opts.InspectorLeft, opts.ScalePercent = 0, 0, false, 100
					e.change(opts)
				}})
			case "screen":
				notice = "These defaults apply the next time Studio opens."
			case "meter":
				notice = "Only shadow changes apply immediately. Reopen for the rest."
			case "button":
				notice = "Assigned function keys are skipped automatically."
			case "save", "refresh":
				notice = "Studio always saves before an automatic restart."
			}
		}
	}
	noticeEnd := edge - 136
	if e.draft == nil && page.icon == "panel" && e.query == "" {
		noticeEnd = edge - 282
	}
	if p.width(notice, theme.Small, false) > noticeEnd-left {
		p.paragraph(left, noticeEnd, y+72, notice, theme.Quiet, 2)
	} else {
		p.text(image.Rect(left, y+70, noticeEnd, y+108), notice, theme.Small, theme.Quiet, false)
	}
	p.hline(left, edge, y+116, theme.Seam)
	rowHeight := pitch
	if len(rows) > 5 {
		rowHeight = 60
	}
	for i, row := range rows {
		cy := y + 116 + rowHeight/2 + i*rowHeight
		if i > 0 {
			p.hline(left, edge, cy-rowHeight/2, theme.Seam)
		}
		if e.picking() {
			e.paintChoice(p, row, left, edge, cy)
		} else if e.draft != nil {
			e.paintFavorite(p, row, left, cy)
			e.paintProjectControl(p, row, left+28, edge, cy)
		} else {
			e.paintSetting(p, &opts, row, left, edge, cy)
		}
	}
	if len(rows) == 0 {
		p.put(image.Rect(left, y+240, edge, y+290), "No matches found", theme.Title, theme.Soft, true, alignMid)
		hint := "Try a shorter search or choose a section."
		if e.filtered() {
			hint = "Clear a filter or choose a section to see more settings."
		}
		p.put(image.Rect(left, y+282, edge, y+318), hint, theme.Body, theme.Quiet, false, alignMid)
	}
	p.hline(x+1, right-1, bottom-70, theme.Seam)
	if e.picking() {
		p.text(image.Rect(left, bottom-70, edge, bottom), "Choose a value to return to the project draft.", theme.Small, theme.Quiet, false)
		return
	}
	if e.draft != nil {
		e.projectFooter(p, x, left, edge, bottom)
		return
	}
	p.button(image.Rect(x+24, bottom-52, split-24, bottom-20), action{label: "Reset all settings"}, button{field: "settings/reset", do: func() { e.change(DefaultSettings()) }})
	message, tint := e.prefsMessage, uint32(theme.Jade)
	if e.prefsFailed {
		tint = theme.Danger
	} else if message == "" {
		message, tint = "Changes are saved automatically for this user.", theme.Quiet
	}
	p.paragraph(left, edge-288, bottom-60, message, tint, 3)
	p.button(image.Rect(edge-272, bottom-52, edge-100, bottom-20), action{label: "Project settings", icon: "settings"}, button{field: "settings/project", do: e.openProjectPanel})
	p.button(image.Rect(edge-88, bottom-52, edge, bottom-20), action{label: "Done", primary: true}, button{field: "settings/done", do: e.toggleSettings})
}

func (e *studio) paintSetting(p painter, opts *Settings, row setting, left, edge, cy int) {
	c := uint32(theme.Bright)
	if row.disabled {
		c = theme.Quiet
	}
	text := edge - 176
	if row.pictures {
		text = edge - len(row.choices)*(pictureWidth(row)+4) - 8
	}
	top, long := cy-23, p.width(row.help, theme.Small, false) > text-left
	if long {
		top = cy - 29
	}
	end := p.text(image.Rect(left, top, text, top+23), row.label, theme.Body, c, true)
	if e.scoped != nil && e.shared.Values.Studio[row.id] != nil {
		p.text(image.Rect(end+12, top, text, top+23), "Project override", theme.Caption, theme.Jade, true)
	}
	if long {
		p.paragraph(left, text, top+22, row.help, theme.Quiet, 2)
	} else {
		p.text(image.Rect(left, cy, text, cy+23), row.help, theme.Small, theme.Quiet, false)
	}
	if row.pictures {
		if name := row.format(*row.number); end+10+p.width(name, theme.Small, true) <= text && (e.scoped == nil || e.shared.Values.Studio[row.id] == nil) {
			p.text(image.Rect(end+10, top, text, top+23), name, theme.Small, theme.Jade, true)
		}
		e.paintPictures(p, opts, row, edge, cy)
		return
	}
	if row.flag != nil {
		r := image.Rect(left, cy-25, edge, cy+25)
		p.switchControl(r, button{name: row.label, selected: *row.flag, disabled: row.disabled, field: "settings/" + row.id, do: func() { *row.flag = !*row.flag; e.change(*opts) }})
		return
	}
	r := image.Rect(edge-164, cy-17, edge, cy+17)
	p.box(r, 6, theme.Coal, theme.Bevel)
	p.put(image.Rect(r.Min.X+30, r.Min.Y, edge-30, r.Max.Y), row.format(*row.number), theme.Small, c, true, alignMid)
	for j, icon := range []string{"minus", "add"} {
		dir := 2*j - 1
		next := slices.Index(row.choices, *row.number) + dir
		if strings.HasSuffix(row.id, "-key") {
			used := e.usedFunctionKeys(opts)
			for next >= 0 && next < len(row.choices) && row.choices[next] != 0 && slices.Contains(used, row.choices[next]) {
				next += dir
			}
		}
		b := image.Rect(r.Min.X+132*j, cy-17, r.Min.X+132*j+32, cy+17)
		tint := uint32(theme.Bevel)
		if !row.disabled && next >= 0 && next < len(row.choices) {
			tint = theme.Soft
			if p.over(b) {
				p.box(b.Inset(2), 4, theme.Raised, theme.Raised)
				tint = theme.Bright
			}
			p.register(b, button{name: stepLabel(row.label, j), value: row.format(*row.number), field: "settings/" + row.id + "/" + icon, do: func() { *row.number = row.choices[next]; e.change(*opts) }})
		}
		p.icon(icon, b.Min.X+16, cy, 14, tint)
	}
}

const pictureH = 34

func pictureWidth(row setting) int {
	if row.id == "theme" {
		return 52
	}
	return 34
}

// paintPictures shows what each value looks like: a small Studio for a theme
// and a dot for an accent.
func (e *studio) paintPictures(p painter, opts *Settings, row setting, edge, cy int) {
	pictureW := pictureWidth(row)
	x := edge - len(row.choices)*(pictureW+4) + 4
	for i, value := range row.choices {
		r := image.Rect(x+i*(pictureW+4), cy-pictureH/2, x+i*(pictureW+4)+pictureW, cy+pictureH/2)
		look := *opts
		on := *row.number == value
		if row.id == "theme" {
			look.Theme = value
		} else {
			look.Accent = value
		}
		// Its own colours, not those of the theme in use.
		fill := func(r image.Rectangle, c uint32) { p.dst.fill(p.px(r), e.colourOf(&look, c)) }
		line := uint32(theme.Bevel)
		if on {
			line = theme.Jade
		} else if p.over(r) {
			line = theme.Bright
		}
		p.fill(r, line)
		in := r.Inset(2)
		fill(in, theme.Edge)
		if row.id == "theme" {
			fill(image.Rect(in.Min.X, in.Min.Y, in.Max.X, in.Min.Y+6), theme.Rail)
			fill(image.Rect(in.Min.X, in.Min.Y+7, in.Min.X+11, in.Max.Y), theme.Steel)
			fill(image.Rect(in.Min.X+2, in.Min.Y+11, in.Min.X+9, in.Min.Y+13), theme.Quiet)
			fill(image.Rect(in.Min.X+2, in.Min.Y+16, in.Min.X+9, in.Min.Y+18), theme.Jade)
			fill(image.Rect(in.Min.X+2, in.Min.Y+21, in.Min.X+9, in.Min.Y+23), theme.Quiet)
			fill(image.Rect(in.Max.X-10, in.Min.Y+7, in.Max.X, in.Max.Y), theme.Steel)
			fill(image.Rect(in.Max.X-8, in.Min.Y+11, in.Max.X-2, in.Min.Y+13), theme.Soft)
			fill(image.Rect(in.Max.X-8, in.Min.Y+16, in.Max.X-2, in.Min.Y+18), theme.Quiet)
			fill(image.Rect(in.Min.X+18, in.Min.Y+13, in.Min.X+31, in.Min.Y+23), theme.Raised)
			fill(image.Rect(in.Min.X+19, in.Min.Y+15, in.Min.X+30, in.Min.Y+21), theme.Selected)
			fill(image.Rect(in.Max.X-10, in.Min.Y+2, in.Max.X-2, in.Min.Y+5), theme.Orange)
		} else {
			fill(in.Inset(5), theme.Jade)
			fill(image.Rect(in.Min.X, in.Max.Y-3, in.Max.X, in.Max.Y), theme.Selected)
		}
		if on {
			p.box(image.Rect(r.Max.X-14, r.Max.Y-14, r.Max.X, r.Max.Y), 3, theme.Coal, theme.Jade)
			p.icon("check", r.Max.X-7, r.Max.Y-7, 10, theme.Jade)
		}
		p.register(r, button{role: "radio", name: row.label + ", " + row.format(value), selected: on, field: fmt.Sprintf("settings/%s/%d", row.id, value), tip: row.format(value),
			do: func() { *row.number = value; e.change(*opts) }})
	}
}

// besideWidth is the width of the settings while the scene shows beside them.
const besideWidth = 712

// settingsBeside reports whether the settings leave room for the scene, so
// that you see what an option of the view does.
func (e *studio) settingsBeside() bool {
	return e.panelOpen && e.draft == nil && !e.flat && !e.design.on && !e.char.on && e.game.host == nil
}
