package studio

import (
	"fmt"
	"image"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/trogonengine/trogon/authoring/editor/panels/character"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

const (
	stageBarH   = 46
	transportH  = 88
	stageGap    = 6 // between controls
	stageInset  = 12
	stageThumbW = 52
	stageCardH  = 64
)

// stageRects splits the window under the title bar.
func (st *stage) rects(size image.Point) (bar, view, side, foot image.Rectangle) {
	all := image.Rect(0, topH+1, size.X, size.Y-footH-1)
	if st.focus {
		return bar, all, side, foot
	}
	bar = image.Rect(0, all.Min.Y, size.X, all.Min.Y+stageBarH)
	view = image.Rect(0, bar.Max.Y, size.X, all.Max.Y-transportH-1)
	foot = image.Rect(0, view.Max.Y+1, size.X, all.Max.Y)
	if !st.hidePanel {
		w := max(320, min(380, size.X*3/10))
		side = image.Rect(size.X-w, bar.Max.Y, size.X, all.Max.Y)
		view.Max.X, foot.Max.X = side.Min.X-1, side.Min.X-1
	}
	return bar, view, side, foot
}

// choices is a row of options of which one is on.
type choice struct {
	label, field string
	on, off      bool
	do           func()
}

func (p painter) choices(r image.Rectangle, list []choice) {
	if len(list) == 0 {
		return
	}
	p.box(r, 6, theme.Coal, theme.Seam)
	w := r.Dx() - 4
	for i, c := range list {
		b := image.Rect(r.Min.X+2+w*i/len(list), r.Min.Y+2, r.Min.X+2+w*(i+1)/len(list), r.Max.Y-2)
		fg := uint32(theme.Quiet)
		switch {
		case c.off:
			fg = 0x5f666d
		case c.on:
			p.box(b, 5, theme.Selected, theme.Jade)
			fg = theme.Bright
		case p.over(b):
			p.box(b, 5, theme.Steel, theme.Steel)
			fg = theme.Bright
		}
		p.put(b.Inset(3), c.label, theme.Small, fg, c.on, alignMid)
		p.register(b, button{name: c.label, role: "radio", field: c.field, selected: c.on, disabled: c.off, do: c.do})
	}
}

// plain is a button with its label in the middle.
func (p painter) plain(r image.Rectangle, label string, b button) {
	fill, fg := uint32(theme.Steel), uint32(theme.Soft)
	if p.over(r) {
		fill, fg = theme.Raised, theme.Bright
	}
	p.box(r, 6, fill, theme.Bevel)
	p.put(r, label, theme.Small, fg, true, alignMid)
	b.name = label
	p.register(r, b)
}

// chip is a small button that fits its label, for the overlays.
func (p painter) chip(x, y int, icon, label, field string, on bool, do func()) int {
	w := 30
	if label != "" {
		w = p.width(label, theme.Small, true) + 20
		if icon != "" {
			w += 20
		}
	}
	r := image.Rect(x, y, x+w, y+30)
	fill, edge, fg := uint32(theme.Rail), uint32(theme.Bevel), uint32(theme.Soft)
	if on {
		fill, edge, fg = theme.Selected, theme.Jade, theme.Bright
	} else if p.over(r) {
		fill, fg = theme.Raised, theme.Bright
	}
	p.box(r, 6, fill, edge)
	at := r.Min.X + 10
	if icon != "" {
		if label == "" {
			p.icon(icon, (r.Min.X+r.Max.X)/2, y+15, 15, fg)
		} else {
			p.icon(icon, at+6, y+15, 14, fg)
			at += 20
		}
	}
	p.text(image.Rect(at, y, r.Max.X, r.Max.Y), label, theme.Small, fg, true)
	b := button{name: label, field: field, selected: on, do: do}
	if label == "" {
		b.name = humanize(path.Base(field))
	}
	p.register(r, b)
	return r.Max.X
}

func (e *studio) paintStage(p painter) {
	st := e.char.stage
	st.sync(e)
	bar, view, side, foot := st.rects(p.size)
	st.thumbSize = p.px(image.Rect(0, 0, stageThumbW, stageCardH-12)).Size()
	if !e.figures.active {
		a, _ := e.figureShown()
		a.weights = nil
		e.drawCharacter(p, view, a.asm, st.pose, a.mesh, e.char.slotID())
	}
	if !side.Empty() {
		e.paintStageSide(p, side)
	}
	e.paintStageOverlays(p, view)
	if !bar.Empty() {
		e.paintStageBar(p, bar)
		e.paintTransport(p, foot)
	}
	if st.menu {
		e.paintSceneryMenu(p, view)
	}
	if st.help {
		e.paintStageHelp(p, view)
	}
}

func (e *studio) paintStageBar(p painter, r image.Rectangle) {
	st := e.char.stage
	p.fill(r, theme.Rail)
	p.hline(r.Min.X, r.Max.X, r.Max.Y-1, theme.Seam)
	mid := (r.Min.Y + r.Max.Y) / 2
	x := p.text(image.Rect(pad, r.Min.Y, r.Max.X, r.Max.Y), "Character Studio", theme.Title, theme.Bright, true) + 16
	var groups []choice
	for _, g := range []string{character.GroupMain, character.GroupMinor} {
		n := len(st.cards(g))
		groups = append(groups, choice{label: fmt.Sprintf("%s  %d", humanize(g), n), field: "stage/group/" + g, on: st.group == g, off: n == 0, do: func() { st.group, st.scroll = g, 0 }})
	}
	tabs := image.Rect(x, mid-15, x+168, mid+15)
	p.choices(tabs, groups)

	right := r.Max.X - pad
	place := func(w int, a action, field string, on bool, do func()) {
		b := image.Rect(right-w, mid-15, right, mid+15)
		a.primary = false
		p.button(b, a, button{field: field, selected: on, do: do})
		if on {
			p.hline(b.Min.X+6, b.Max.X-6, b.Max.Y-2, theme.Jade)
		}
		right = b.Min.X - stageGap
	}
	wide := r.Dx() >= 1240
	label := func(s string) string {
		if wide {
			return s
		}
		return ""
	}
	size := func(w int) int {
		if wide {
			return w
		}
		return 34
	}
	place(34, action{icon: "help"}, "stage/help", st.help, func() { st.help = !st.help })
	place(34, action{icon: "expand"}, "stage/focus viewport", false, func() { st.focus = true })
	place(34, action{icon: "side-panel"}, "stage/side panel", !st.hidePanel, func() { st.hidePanel = !st.hidePanel })
	place(size(82), action{icon: "settings", label: label("Build")}, "stage/build", false, e.buildCharacter)
	place(size(116), action{icon: "cube", label: label("Export GLB")}, "stage/export", false, e.exportCharacter)
	place(size(108), action{icon: "camera", label: label("Save PNG")}, "stage/photograph", st.shot, func() { st.photograph(e) })
	note := path.Base(filepathSlash(e.root))
	if note == "." || note == "/" {
		note = "Project"
	}
	p.put(image.Rect(tabs.Max.X+14, r.Min.Y, right-8, r.Max.Y), note+"  /  "+e.onStage().Name, theme.Small, theme.Quiet, false, alignLeft)
}

func filepathSlash(s string) string { return strings.ReplaceAll(s, "\\", "/") }

func (e *studio) paintStageOverlays(p painter, v image.Rectangle) {
	st := e.char.stage
	x, y := v.Min.X+stageInset, v.Min.Y+stageInset
	for _, name := range []string{"Body", "Face", "Legs"} {
		x = p.chip(x, y, "", name, "stage/frame/"+name, st.framing == name, func() { st.frame(e, name, false) }) + stageGap
	}

	// From the right: the backdrop switch, then the light.
	name := sceneries[st.scenery].name
	w := p.width(name, theme.Small, true) + 40
	x = v.Max.X - stageInset - 30
	p.chip(x, y, "panel", "", "stage/backdrop", st.backdrop, func() { st.backdrop = !st.backdrop; st.changed() })
	x -= w + stageGap
	p.chip(x, y, "light", name, "stage/scenery", st.menu, func() { st.menu = !st.menu })
	if st.focus {
		p.chip(x-36, y, "expand", "", "stage/leave focus", true, func() { st.focus = false })
	}

	y = v.Max.Y - stageInset - 30
	x = v.Min.X + stageInset
	for _, a := range stageAngles {
		on := !st.spin && sameAngle(st.goal.yaw, a.yaw) && st.goal.pitch == 0
		x = p.chip(x, y, "", a.name, "stage/angle/"+a.name, on, func() { st.turn(a.yaw) }) + stageGap
	}
	p.chip(x, y, "rotate-tool", "Spin", "stage/spin", st.spin, func() { st.spin = !st.spin })

	x = v.Max.X - stageInset - 3*30 - 2*stageGap
	if x > v.Min.X+430 {
		x = p.chip(x, y, "minus", "", "stage/zoom out", false, func() { st.zoom(2) }) + stageGap
		x = p.chip(x, y, "add", "", "stage/zoom in", false, func() { st.zoom(-2) }) + stageGap
		p.chip(x, y, "refresh", "", "stage/reset view", false, func() { st.frame(e, "Body", false); st.turn(0) })
	}

	if mate := st.partner(e); mate != nil && e.figures.active {
		m := &e.char.mesh
		here := e.onStage()
		names := [2]string{here.Name, mate.Preset.Name()}
		if st.pair == pairVersions {
			names = [2]string{fmt.Sprintf("A   V%d", here.Version), fmt.Sprintf("B   V%d", max(1, mate.Preset.Version))}
		}
		for i, s := range names {
			at := vec{m.center[0] + st.spread(e)*float32(2*i-1), m.center[1] + m.extent[1]*.57, m.center[2]}
			c := st.project(at, v)
			half := p.width(s, theme.Small, true)/2 + 12
			b := image.Rect(c.X-half, c.Y-12, c.X+half, c.Y+12)
			if b.In(v.Inset(4)) && b.Min.Y > v.Min.Y+stageInset+34 {
				p.box(b, 12, theme.Rail, theme.Bevel)
				p.put(b, s, theme.Small, theme.Bright, true, alignMid)
			}
		}
	}
	if st.note != "" && st.asm == nil {
		b := image.Rect(v.Min.X+40, v.Min.Y+70, v.Max.X-40, v.Min.Y+150)
		p.box(b, 6, theme.Coal, theme.Warn)
		p.paragraph(b.Min.X+14, b.Max.X-14, b.Min.Y+10, st.note, theme.Bright, 4)
	}
}

func sameAngle(a, b float64) bool {
	d := a - b
	for d > 180 {
		d -= 360
	}
	for d < -180 {
		d += 360
	}
	return d > -.5 && d < .5
}

func (e *studio) paintSceneryMenu(p painter, v image.Rectangle) {
	st := e.char.stage
	r := image.Rect(v.Max.X-stageInset-200, v.Min.Y+stageInset+36, v.Max.X-stageInset, 0)
	r.Max.Y = r.Min.Y + 12 + rowH*len(sceneries)
	e.cover(r)
	p.box(r, 7, theme.Rail, theme.Bevel)
	for i, s := range sceneries {
		y := r.Min.Y + 6 + i*rowH
		p.row(image.Rect(r.Min.X+6, y, r.Max.X-6, y+rowH-2), entryRow{icon: "light", label: s.name, selected: i == st.scenery}, button{field: "stage/light/" + s.name, do: func() { st.scenery, st.menu = i, false; st.changed() }})
	}
}

// cover takes away the buttons under a card.
func (e *studio) cover(r image.Rectangle) {
	e.buttons = slices.DeleteFunc(e.buttons, func(b button) bool { return b.bounds.Overlaps(r) })
}

var stageHelp = [][2]string{
	{"Drag", "Orbit"}, {"Shift+drag", "Pan"}, {"Wheel", "Zoom"},
	{"Space", "Play or pause"}, {"↑ ↓", "Previous or next clip"}, {"← →", "Step one frame"}, {"Home", "Back to the start"},
	{"B F L", "Body, face, legs"}, {"1 – 5", "Front, ¾, left, right, back"}, {"R", "Spin"}, {"− + 0", "Zoom, reset"},
	{"M", "Mute"}, {"P", "Side panel"}, {"V", "Viewport only"}, {"E", "Build: parts, rig, poses"},
	{"Ctrl+P", "Save PNG to captures/"}, {"Ctrl+G", "Export GLB to exports/"},
}

func (e *studio) paintStageHelp(p painter, v image.Rectangle) {
	st := e.char.stage
	const line = 22
	h := 52 + line*len(stageHelp)
	c := v.Min.Add(v.Size().Div(2))
	r := image.Rect(c.X-180, c.Y-h/2, c.X+180, c.Y+h/2).Intersect(v)
	e.cover(r)
	p.box(r, 8, theme.Rail, theme.Bevel)
	p.text(image.Rect(r.Min.X+pad, r.Min.Y+8, r.Max.X, r.Min.Y+36), "Shortcuts", theme.Title, theme.Bright, true)
	b := image.Rect(r.Max.X-40, r.Min.Y+8, r.Max.X-10, r.Min.Y+38)
	p.button(b, action{icon: "close"}, button{field: "stage/close help", do: func() { st.help = false }})
	for i, s := range stageHelp {
		y := r.Min.Y + 42 + i*line
		if y+line > r.Max.Y {
			break
		}
		p.text(image.Rect(r.Min.X+pad, y, r.Min.X+120, y+line), s[0], theme.Small, theme.Jade, true)
		p.text(image.Rect(r.Min.X+120, y, r.Max.X-pad, y+line), s[1], theme.Small, theme.Soft, false)
	}
}

func (e *studio) paintTransport(p painter, r image.Rectangle) {
	st := e.char.stage
	p.fill(r, theme.Rail)
	d := st.duration()
	y := r.Min.Y + 10
	x := r.Min.X + pad
	icon := func(name, field string, on bool, do func()) {
		b := image.Rect(x, y, x+34, y+34)
		p.button(b, action{icon: name, primary: field == "play or pause"}, button{field: "stage/" + field, name: humanize(field), selected: on, do: do})
		x = b.Max.X + stageGap
	}
	icon("previous", "previous clip", false, func() { st.step(e, -1) })
	play := "play"
	if st.playing && st.bind == 0 {
		play = "pause"
	}
	icon(play, "play or pause", st.playing, st.toggle)
	icon("next", "next clip", false, func() { st.step(e, 1) })
	right := r.Max.X - pad
	toggle := func(name, label string, w int, on bool, do func()) {
		b := image.Rect(right-w, y+2, right, y+32)
		fg, edge, fill := uint32(theme.Quiet), uint32(theme.Bevel), uint32(theme.Steel)
		if on {
			fg, edge, fill = theme.Jade, theme.Jade, theme.Selected
		} else if p.over(b) {
			fg, fill = theme.Bright, theme.Raised
		}
		p.box(b, 6, fill, edge)
		if label == "" {
			p.icon(name, (b.Min.X+b.Max.X)/2, y+17, 16, fg)
			label = name
		} else {
			p.put(b, label, theme.Small, fg, true, alignMid)
		}
		p.register(b, button{name: humanize(name), value: label, role: "switch", selected: on, field: "stage/" + name, do: do})
		right = b.Min.X - stageGap
	}
	sound := "sound"
	if st.mute || st.speed != normalSpeed {
		sound = "mute"
	}
	toggle(sound, "", 34, !st.mute, func() { st.mute = !st.mute; st.follow(e, true) })
	toggle("loop", "", 34, st.loop, func() { st.loop = !st.loop })
	toggle("speed", fmt.Sprintf("%gx", stageSpeeds[st.speed]), 48, st.speed != normalSpeed, func() { st.speed = (st.speed + 1) % len(stageSpeeds) })

	frame, note := 0, ""
	if st.pose != nil {
		frame = int(st.at / st.pose.FrameTime())
	}
	switch {
	case st.bind != 0:
		note = "Reference pose"
	case st.line != "":
		note = "Speech"
		if v := e.char.ed.Preset(); v != nil {
			if l, ok := v.Line(st.line); ok && l.Text != "" {
				note = l.Text
			}
		}
	case st.clip >= 0:
		note = st.kind
		if n := len(st.sets(st.kind)); n > 1 {
			note += fmt.Sprintf("  ·  Set %d", min(st.set, n-1)+1)
		}
	}
	clock := fmt.Sprintf("%05.2f / %05.2f s", st.at.Seconds(), d.Seconds())
	count := fmt.Sprintf("Frame %d", frame)
	cw := max(p.width(clock, theme.Small, false), 118)
	if right-x > cw+220 {
		p.put(image.Rect(right-cw-8, y, right-8, y+18), clock, theme.Small, theme.Bright, false, alignRight)
		p.put(image.Rect(right-cw-8, y+17, right-8, y+34), count, theme.Caption, theme.Quiet, false, alignRight)
		right -= cw + 16
	}
	p.text(image.Rect(x+8, y, right, y+18), st.title(), theme.Body, theme.Bright, true)
	p.text(image.Rect(x+8, y+17, right, y+34), note, theme.Caption, theme.Quiet, false)

	// The scrubber.
	bar := image.Rect(r.Min.X+pad, r.Min.Y+56, r.Max.X-pad, r.Min.Y+76)
	track := image.Rect(bar.Min.X, bar.Min.Y+7, bar.Max.X, bar.Min.Y+13)
	p.box(track, 3, theme.Coal, theme.Seam)
	k := 0.
	if d > 0 {
		k = float64(st.at) / float64(d)
	}
	at := track.Min.X + int(k*float64(track.Dx()))
	if at-track.Min.X > 6 {
		p.box(image.Rect(track.Min.X, track.Min.Y, at, track.Max.Y), 3, theme.Orange, theme.Orange)
	}
	p.box(image.Rect(at-6, bar.Min.Y+4, at+6, bar.Min.Y+16), 6, theme.Bright, theme.Bright)
	p.register(bar, button{name: "Timeline", role: "slider", value: clock, field: "stage/timeline", do: func() {}, begin: func(pt image.Point) {
		if d == 0 {
			return
		}
		st.bind = 0
		st.drag = &stageDrag{last: pt, bar: bar}
		st.dragTo(e, pt)
	}})
}

// column stacks controls in the side panel and leaves out what is scrolled
// away.
type column struct {
	painter
	x0, x1, y, top, bottom int
}

func (c *column) next(h, gap int) (image.Rectangle, bool) {
	r := image.Rect(c.x0, c.y, c.x1, c.y+h)
	c.y += h + gap
	return r, r.Min.Y >= c.top && r.Max.Y <= c.bottom
}

func (c *column) label(s, note string) {
	if r, ok := c.next(20, 4); ok {
		x := c.text(r, s, theme.Small, theme.Soft, true)
		c.put(image.Rect(x+8, r.Min.Y, r.Max.X, r.Max.Y), note, theme.Caption, theme.Quiet, false, alignRight)
	}
}

func (c *column) line() {
	if r, ok := c.next(1, 10); ok {
		c.hline(r.Min.X-pad, r.Max.X+pad, r.Min.Y, theme.Seam)
	}
}

func (c *column) options(list []choice) {
	if r, ok := c.next(30, 8); ok {
		c.choices(r, list)
	}
}

// tiles lays options out in rows of n.
func (c *column) tiles(list []choice, n, h int) {
	for len(list) > 0 {
		row := list[:min(n, len(list))]
		list = list[len(row):]
		r, ok := c.next(h, stageGap)
		if !ok {
			continue
		}
		for i, t := range row {
			w := (r.Dx() - (n-1)*stageGap) / n
			b := image.Rect(r.Min.X+i*(w+stageGap), r.Min.Y, r.Min.X+i*(w+stageGap)+w, r.Max.Y)
			fill, edge, fg := uint32(theme.Steel), uint32(theme.Bevel), uint32(theme.Soft)
			if t.on {
				fill, edge, fg = theme.Selected, theme.Jade, theme.Bright
			} else if c.over(b) {
				fill, fg = theme.Raised, theme.Bright
			}
			c.box(b, 6, fill, edge)
			in := b.Inset(10)
			if t.on {
				c.box(image.Rect(b.Max.X-14, b.Min.Y+8, b.Max.X-8, b.Min.Y+14), 3, theme.Jade, theme.Jade)
				in.Max.X -= 8
			}
			c.text(image.Rect(in.Min.X, b.Min.Y, in.Max.X, b.Max.Y), t.label, theme.Small, fg, t.on)
			c.register(b, button{name: t.label, role: "radio", field: t.field, selected: t.on, do: t.do})
		}
	}
	c.y += 4
}

func (e *studio) paintStageSide(p painter, r image.Rectangle) {
	st := e.char.stage
	p.fill(r, theme.Rail)
	p.vline(r.Min.X, r.Min.Y, r.Max.Y, theme.Seam)
	foot := r.Max.Y - 40
	c := &column{painter: p, x0: r.Min.X + pad, x1: r.Max.X - pad, y: r.Min.Y + 12 - st.scroll, top: r.Min.Y + 1, bottom: foot - 4}
	start := c.y

	e.paintRoster(c)
	c.line()
	ed := e.char.ed
	if asm := ed.Assembly(); asm != nil {
		c.options([]choice{
			{label: "Presets", field: "stage/tab/presets", on: st.tab == 0, do: func() { st.setTab(0) }},
			{label: "Speech", field: "stage/tab/speech", on: st.tab == 1, do: func() { st.setTab(1) }},
			{label: "Performance", field: "stage/tab/performance", on: st.tab == 2, do: func() { st.setTab(2) }},
		})
		switch st.tab {
		case 0:
			e.paintStagePresets(c)
		case 1:
			e.paintSpeech(c, true)
		case 2:
			e.paintPerformance(c)
		}
	}

	// Keep the scroll within the content now that its height is known.
	total := c.y - start + 12
	room := foot - r.Min.Y
	if most := max(0, total-room); st.scroll > most {
		st.scroll = most
		e.painted = image.Point{}
	}
	st.scrollRoom = max(0, total-room)
	p.scroll(r.Max.X-1, r.Min.Y+4, foot-4, st.scroll, room, total)

	p.fill(image.Rect(r.Min.X+1, foot, r.Max.X, r.Max.Y), theme.Rail)
	p.hline(r.Min.X, r.Max.X, foot, theme.Seam)
	rate := "Paused"
	switch {
	case st.playing && st.fps > 0:
		rate = fmt.Sprintf("%d fps", st.fps)
	case st.playing:
		rate = "Starting"
	}
	p.text(image.Rect(c.x0, foot, c.x1, r.Max.Y), "Preview  ·  "+rate, theme.Small, theme.Quiet, false)
	q := stageQualities[st.quality]
	if st.quality == 0 && st.reduced > 0 {
		q += " (" + strings.ToLower(stageQualities[st.reduced+1]) + ")"
	}
	b := image.Rect(c.x1-160, foot+5, c.x1, r.Max.Y-5)
	p.plain(b, "Quality  "+q, button{field: "stage/quality", do: func() {
		st.quality, st.reduced = (st.quality+1)%len(stageQualities), 0
		st.changed()
	}})
}

func (st *stage) setTab(i int) { st.tab, st.scroll = i, 0 }

func (e *studio) paintRoster(c *column) {
	st := e.char.stage
	here := e.onStage()
	cards := st.cards(st.group)
	c.label("Characters", fmt.Sprintf("%d", len(cards)))
	for i := 0; i < len(cards); i += 2 {
		r, ok := c.next(stageCardH, stageGap)
		if !ok {
			continue
		}
		for k, en := range cards[i:min(i+2, len(cards))] {
			w := (r.Dx() - stageGap) / 2
			b := image.Rect(r.Min.X+k*(w+stageGap), r.Min.Y, r.Min.X+k*(w+stageGap)+w, r.Max.Y)
			on := en.ID == here.ID
			beside := !on && st.pair == pairCompare && en.Path == st.compare
			fill, edge := uint32(theme.Steel), uint32(theme.Bevel)
			switch {
			case on:
				fill, edge = theme.Selected, theme.Jade
			case beside:
				edge = theme.Orange
			case c.over(b):
				fill = theme.Raised
			}
			c.box(b, 7, fill, edge)
			t := image.Rect(b.Min.X+6, b.Min.Y+6, b.Min.X+6+stageThumbW, b.Max.Y-6)
			if img := st.thumbs[en.Path]; img != nil && img.Rect.Size() == st.thumbSize {
				c.picture(t, img)
			} else {
				c.box(t, 4, theme.Coal, theme.Coal)
				icon := "person"
				if st.failed[en.Path] {
					icon = "warning"
				}
				c.icon(icon, (t.Min.X+t.Max.X)/2, (t.Min.Y+t.Max.Y)/2, 20, theme.Quiet)
			}
			c.text(image.Rect(t.Max.X+9, b.Min.Y+12, b.Max.X-6, b.Min.Y+32), en.Name, theme.Body, theme.Bright, true)
			note := fmt.Sprintf("V%d", en.Version)
			if n := len(st.versions(en.ID)); n > 1 {
				note = fmt.Sprintf("%d versions", n)
			}
			if en.Problem != nil {
				note = "Cannot open"
			} else if beside {
				note = "Comparing"
			}
			c.text(image.Rect(t.Max.X+9, b.Min.Y+32, b.Max.X-6, b.Min.Y+50), note, theme.Caption, theme.Quiet, false)
			c.register(b, button{name: en.Name, role: "radio", field: "stage/cast/" + en.Path, selected: on, do: func() {
				if st.picking {
					st.picking = false
					if en.ID != here.ID && en.Problem == nil {
						st.setPair(e, pairCompare, en.Path)
					}
					return
				}
				if !on {
					e.openCast(en.Path)
				}
			}})
		}
	}
	versions := st.versions(here.ID)
	var rigs []choice
	other := ""
	for _, en := range versions {
		if en.Path != here.Path {
			other = en.Path
		}
		rigs = append(rigs, choice{label: fmt.Sprintf("V%d", en.Version), field: fmt.Sprintf("stage/version/%d", en.Version), on: en.Path == here.Path, do: func() { e.openCast(en.Path) }})
	}
	compare := "Compare"
	if st.picking {
		compare = "Pick a card"
	}
	rigs = append(rigs,
		choice{label: "A / B", field: "stage/versions", on: st.pair == pairVersions, off: other == "", do: func() { st.setPair(e, pairVersions, other) }},
		choice{label: compare, field: "stage/compare", on: st.pair == pairCompare || st.picking, off: len(st.roster) < 2, do: func() {
			if st.pair == pairCompare {
				st.setPair(e, pairCompare, "")
				return
			}
			st.picking = !st.picking
		}},
		choice{label: "Pose", field: "stage/pose", off: len(e.char.ed.Preset().Lines) == 0, do: func() {
			e.buildCharacter()
			if err := e.editPose(false); err != nil {
				e.fail(err)
			}
		}})
	c.options(rigs)

	pre := e.char.ed.Preset()
	for _, group := range pre.LookGroups() {
		now := st.looks[here.Path][group]
		list := []choice{{label: "Original", field: "stage/look/" + group + "/original", on: now == "", do: func() { st.wear(here.Path, group, "") }}}
		for _, l := range pre.Looks {
			if l.Group == group {
				list = append(list, choice{label: l.Name, field: "stage/look/" + group + "/" + l.Name, on: now == l.Name, do: func() { st.wear(here.Path, group, l.Name) }})
			}
		}
		c.label(group, "")
		c.options(list)
	}
	c.label("Gaze and reference", "")
	glance := func(n int) func() { return func() { st.glance = n; st.seek(st.at) } }
	c.options([]choice{
		{label: "Ahead", field: "stage/glance/ahead", on: st.glance == 0, do: glance(0)},
		{label: "Side glance ‹", field: "stage/glance/left", on: st.glance > 0, do: glance(1)},
		{label: "Side glance ›", field: "stage/glance/right", on: st.glance < 0, do: glance(-1)},
	})
	reference := func(n int, yaw float64) func() {
		return func() {
			if st.bind == n {
				st.bind = 0
			} else {
				st.bind = n
				st.turn(yaw)
			}
			st.changed()
		}
	}
	c.options([]choice{
		{label: "Moving", field: "stage/reference/off", on: st.bind == 0, do: func() { st.bind = 0; st.changed() }},
		{label: "Pose front", field: "stage/reference/front", on: st.bind == 1, do: reference(1, 0)},
		{label: "Pose profile", field: "stage/reference/profile", on: st.bind == 2, do: reference(2, 90)},
	})
}

func (e *studio) paintStagePresets(c *column) {
	st := e.char.stage
	c.options([]choice{
		{label: "Motion", field: "stage/sub/motion", on: st.sub == 0, do: func() { st.sub = 0 }},
		{label: "Expression", field: "stage/sub/expression", on: st.sub == 1, do: func() { st.sub = 1 }},
		{label: "Voice", field: "stage/sub/voice", on: st.sub == 2, do: func() { st.sub = 2 }},
	})
	switch st.sub {
	case 0:
		e.paintMotions(c)
	case 1:
		e.paintExpressions(c)
	case 2:
		e.paintSpeech(c, false)
	}
}

func (e *studio) paintMotions(c *column) {
	st := e.char.stage
	var kinds []choice
	for _, k := range []string{character.KindMove, character.KindIdle, character.KindGesture} {
		n := len(st.list(k))
		if n == 0 && k == character.KindGesture {
			continue
		}
		kinds = append(kinds, choice{label: k, field: "stage/kind/" + k, on: st.kind == k, off: n == 0, do: func() { st.kind, st.set, st.page = k, 0, 0 }})
	}
	c.options(kinds)
	sets := st.sets(st.kind)
	if len(sets) == 0 {
		c.paragraphs("No motion fits this skeleton. Put glTF clips in the project's animations folder.")
		return
	}
	st.set = max(0, min(st.set, len(sets)-1))
	if len(sets) > 1 {
		var list []choice
		for i := range sets {
			list = append(list, choice{label: fmt.Sprintf("Set %d", i+1), field: fmt.Sprintf("stage/set/%d", i+1), on: st.set == i, do: func() { st.set, st.page = i, 0 }})
		}
		c.options(list)
	}
	set := sets[st.set]
	at := slices.Index(set, st.clip)
	if r, ok := c.next(30, 8); ok {
		w := 86
		c.plain(image.Rect(r.Min.X, r.Min.Y, r.Min.X+w, r.Max.Y), "Previous", button{field: "stage/list/previous", do: func() { st.step(e, -1) }})
		c.plain(image.Rect(r.Max.X-w, r.Min.Y, r.Max.X, r.Max.Y), "Next", button{field: "stage/list/next", do: func() { st.step(e, 1) }})
		n := "–"
		if at >= 0 {
			n = fmt.Sprint(at + 1)
		}
		c.put(image.Rect(r.Min.X+w, r.Min.Y, r.Max.X-w, r.Max.Y), fmt.Sprintf("%s / %d", n, len(set)), theme.Small, theme.Soft, false, alignMid)
	}
	pages := (len(set) + clipPage - 1) / clipPage
	st.page = max(0, min(st.page, pages-1))
	var list []choice
	for _, i := range set[st.page*clipPage : min(len(set), (st.page+1)*clipPage)] {
		list = append(list, choice{label: st.clips[i].Name, field: "stage/clip/" + st.clips[i].Source + "/" + st.clips[i].Name, on: i == st.clip, do: func() { st.choose(e, i) }})
	}
	c.tiles(list, 2, 38)
	if pages > 1 {
		var list []choice
		for i := range min(pages, 8) {
			list = append(list, choice{label: fmt.Sprint(i + 1), field: fmt.Sprintf("stage/page/%d", i+1), on: i == st.page, do: func() { st.page = i }})
		}
		c.options(list)
	}
	if st.note != "" {
		c.paragraphs(st.note)
	}
}

func (c *column) paragraphs(s string) {
	if r, ok := c.next(54, 6); ok {
		c.paragraph(r.Min.X, r.Max.X, r.Min.Y, s, theme.Quiet, 3)
	}
}

func (e *studio) paintExpressions(c *column) {
	st := e.char.stage
	var list []choice
	for _, x := range st.expressions(e.char.ed.Preset(), e.char.ed.Assembly()) {
		list = append(list, choice{label: x[1], field: "stage/face/" + x[1], on: st.face == x[0], do: func() { st.face = x[0]; st.changed() }})
	}
	c.label("Laid over the motion", "")
	c.tiles(list, 2, 38)
	if len(list) == 1 {
		c.paragraphs("The head and face have no expression controls. Store faces 1 to 3 in Build.")
	}
}

// paintSpeech lists the lines. The full form follows the words being said.
func (e *studio) paintSpeech(c *column, full bool) {
	st := e.char.stage
	pre := e.char.ed.Preset()
	c.label("Lines", fmt.Sprint(len(pre.Lines)))
	if r, ok := c.next(30, 4); ok {
		c.row(r, entryRow{icon: "stop", label: "Silent", selected: st.line == ""}, button{field: "stage/line/", do: func() { st.say(e, "") }})
	}
	for _, l := range pre.Lines {
		r, ok := c.next(30, 4)
		if !ok {
			continue
		}
		icon := "text"
		if l.Audio != "" {
			icon = "speech"
		}
		label := l.Text
		if label == "" {
			label = lineName(l.ID)
		}
		c.row(r, entryRow{icon: icon, label: label, note: fmt.Sprintf("%.1f s", l.Length.Seconds()), selected: l.ID == st.line}, button{field: "stage/line/" + l.ID, do: func() { st.say(e, l.ID) }})
	}
	if len(pre.Lines) == 0 {
		c.paragraphs("This character has no lines yet. Build adds them.")
	}
	if !full {
		return
	}
	l, ok := pre.Line(st.line)
	if !ok {
		c.paragraphs("Pick a line to hear it and to follow its mouth shapes.")
		return
	}
	c.y += 4
	c.line()
	c.label("Now", l.ID)
	if r, ok := c.next(54, 6); ok {
		c.paragraph(r.Min.X, r.Max.X, r.Min.Y, l.Text, theme.Bright, 3)
	}
	if r, ok := c.next(34, 8); ok {
		c.box(r, 5, theme.Coal, theme.Seam)
		cues := l.Script.Speech.Cues
		for i, q := range cues {
			end := l.Length
			if i+1 < len(cues) {
				end = cues[i+1].At
			}
			if q.Viseme == "" {
				continue
			}
			x := func(t time.Duration) int {
				return r.Min.X + 2 + int(float64(r.Dx()-4)*float64(t)/float64(l.Length))
			}
			b := image.Rect(x(q.At), r.Min.Y+4, max(x(end)-1, x(q.At)+1), r.Max.Y-4)
			col := uint32(theme.Bevel)
			if st.at >= q.At && st.at < end {
				col = theme.Orange
			}
			c.fill(b, col)
		}
	}
	if r, ok := c.next(20, 6); ok {
		c.pair(r.Min.X, r.Max.X, r.Min.Y, "Mouth", orElse(strings.TrimPrefix(l.Viseme(st.at), "viseme."), "rest"), theme.Jade)
	}
	if r, ok := c.next(20, 8); ok {
		sound := "no recording"
		if l.Audio != "" {
			sound = path.Base(l.Audio)
			if st.voice != nil && st.voice.note != "" {
				sound = st.voice.note
			} else if st.speed != normalSpeed {
				sound = "silent at this speed"
			}
		}
		c.pair(r.Min.X, r.Max.X, r.Min.Y, "Voice", sound, theme.Soft)
	}
	if r, ok := c.next(30, 8); ok {
		c.button(r, action{icon: "text", label: "Edit line"}, button{field: "stage/edit line", do: func() {
			e.char.line = slices.IndexFunc(pre.Lines, func(o character.Line) bool { return o.ID == l.ID })
			e.buildCharacter()
			e.beginDialogue(false)
		}})
	}
}

// paintPerformance puts a motion, a face and a voice together.
func (e *studio) paintPerformance(c *column) {
	st := e.char.stage
	layer := func(name, value, field string, d func(int)) {
		if r, ok := c.next(ctlH, 8); ok {
			c.text(image.Rect(r.Min.X, r.Min.Y, r.Min.X+84, r.Max.Y), name, theme.Small, theme.Soft, true)
			var pair [2]button
			for i, s := range []int{-1, 1} {
				pair[i] = button{field: "stage/layer/" + field, step: s, do: func() { d(s) }}
			}
			c.stepper(image.Rect(r.Min.X+84, r.Min.Y, r.Max.X, r.Max.Y), "", value, 0, &pair)
		}
	}
	c.label("Play these together", "")
	motion := "Base pose"
	if st.clip >= 0 {
		motion = st.clips[st.clip].Name
	}
	layer("Motion", motion, "motion", func(d int) {
		n := len(st.clips) + 1
		st.clip = (st.clip+1+d+n)%n - 1
		if st.clip >= 0 {
			st.kind = st.clips[st.clip].Kind()
		}
		st.perform(e, st.line != "")
	})
	faces := st.expressions(e.char.ed.Preset(), e.char.ed.Assembly())
	at := max(0, slices.IndexFunc(faces, func(x [2]string) bool { return x[0] == st.face }))
	layer("Expression", faces[at][1], "expression", func(d int) { st.face = faces[(at+d+len(faces))%len(faces)][0]; st.changed() })
	lines := e.char.ed.Preset().Lines
	voice := "Silent"
	k := slices.IndexFunc(lines, func(l character.Line) bool { return l.ID == st.line })
	if k >= 0 {
		voice = lineName(lines[k].ID)
	}
	layer("Voice", voice, "voice", func(d int) {
		n := len(lines) + 1
		if i := (k+1+d+n)%n - 1; i >= 0 {
			st.say(e, lines[i].ID)
		} else {
			st.say(e, "")
		}
	})
	if r, ok := c.next(ctlH, 8); ok {
		c.text(r, "Motion under the voice", theme.Small, theme.Soft, false)
		c.switchControl(image.Rect(r.Max.X-46, r.Min.Y, r.Max.X, r.Max.Y), button{name: "Motion under the voice", selected: st.body, field: "stage/body", do: func() { st.body = !st.body; st.perform(e, true) }})
	}
	if r, ok := c.next(ctlH, 8); ok {
		c.button(r, action{icon: "play", label: "Play from the start", primary: true}, button{field: "stage/perform", do: func() {
			st.playing, st.bind, st.cycle = true, 0, 0
			st.seek(0)
			st.follow(e, true)
		}})
	}
	c.paragraphs("Off, a line uses the body motion it was authored with. Export writes every motion and line on its own.")
}

func (e *studio) scrollStage(pt image.Point, dy float32) {
	st := e.char.stage
	_, view, side, _ := st.rects(e.size)
	switch {
	case pt.In(side):
		st.scroll = max(0, min(st.scrollRoom, st.scroll-int(dy*48)))
	case pt.In(view):
		st.zoom(-float64(dy))
	}
	e.painted = image.Point{}
}

// pressStage starts to turn the camera, on the empty part of the viewport.
func (e *studio) pressStage(pt image.Point) {
	st := e.char.stage
	if st.menu || st.help {
		st.menu, st.help = false, false
		e.painted = image.Point{}
		return
	}
	if _, view, _, _ := st.rects(e.size); pt.In(view) {
		st.spin = false
		st.goal = st.camera
		st.drag = &stageDrag{last: pt}
	}
}

func (e *studio) releaseStage() {
	if st := e.char.stage; st != nil && st.drag != nil {
		if !st.drag.bar.Empty() {
			st.follow(e, true)
		}
		st.drag = nil
		e.painted = image.Point{}
	}
}

var stageHints = [][2]string{{"Drag", "Orbit"}, {"Space", "Play"}, {"↑ ↓", "Clip"}, {"B F L", "Framing"}, {"E", "Build"}, {"/", "All shortcuts"}}
