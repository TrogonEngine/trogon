package studio

import (
	"cmp"
	"fmt"
	"image"
	"image/draw"
	"math"
	"slices"
	"sort"
	"time"

	"github.com/trogonengine/trogon/foundation/core/contracts/agent"
	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
	"github.com/trogonengine/trogon/testing/playtest"
)

// Replay is a read-only snapshot. An agent can continue playing while a
// person reviews earlier frames. A seek never writes to the shared world.
type agentReplay struct {
	e        *studio
	s        *sheet
	entries  []historyEntry
	hasMoves bool
	liveEdit bool
	frames   []replaySample
	at       int
	selected *historyEntry
	flat     bool
	speed    int
	started  time.Time
	origin   uint64
	last     int
	scaled   *image.RGBA
}

func newAgentReplay(e *studio, h *agentHistory) *agentReplay {
	r := &agentReplay{e: e, liveEdit: h.HandEdited, flat: h.Mode == "2d", speed: 1, last: -1}
	// A missing picture still has a tick. Older runs and hosts without
	// a renderer can be reviewed using recorded positions.
	points := map[uint64]replaySample{}
	for _, m := range h.Entries {
		item := *m
		r.liveEdit = r.liveEdit || m.Method == agent.MethodPlayEdit
		if m.After != nil {
			v := *m.After
			item.After = &v
		}
		r.entries = append(r.entries, item)
		r.hasMoves = r.hasMoves || m.Method == agent.MethodPlayDo
		for _, f := range []replaySample{{Tick: m.From, Position: item.Before}, {Tick: m.To, Position: item.After}} {
			if p, ok := points[f.Tick]; !ok || p.Position == nil {
				points[f.Tick] = f
			}
		}
	}
	for _, f := range h.Samples {
		points[f.Tick] = f
	}
	for _, m := range h.Entries {
		if m.Event != "" {
			f := points[m.EventTick]
			f.Tick, f.Event = m.EventTick, m.Event
			points[f.Tick] = f
		}
	}
	for _, f := range points {
		r.frames = append(r.frames, f)
	}
	slices.SortFunc(r.frames, func(a, b replaySample) int { return cmp.Compare(a.Tick, b.Tick) })
	return r
}

func (e *studio) showAgentReplay(a *historyArchive, h *agentHistory, focus *historyEntry, back func()) {
	if len(h.Entries) == 0 {
		e.sheet.problem = e.say("Waiting for an agent to inspect or play this session.")
		return
	}
	r := newAgentReplay(e, h)
	s := &sheet{name: "agent-replay", title: "Agent replay", note: e.historyName(h) + "    /    " + h.Scene, chart: 256, back: back}
	r.s = s
	s.paintChart, s.rows, s.key, s.stroke, s.animate = r.paint, r.rows, r.key, r.stroke, r.advance
	s.foot = []popupItem{{action{label: "Back", key: "Esc"}, back}}
	if e.play == nil && r.hasMoves {
		s.foot = append(s.foot, popupItem{action{label: "Compare run", icon: "refresh"}, r.compareSaved}, popupItem{action{label: "Save test", icon: "save"}, func() {
			if _, err := r.saveTest(e.root, h.Scene); err != nil {
				s.problem = sentence(err)
				return
			}
			e.checkTests()
		}})
	}
	if h.bytes > 0 {
		i := len(s.foot)
		label := func() string {
			if h.keepPictures {
				return "Forget pictures"
			}
			return "Keep pictures"
		}
		s.foot = append(s.foot, popupItem{action{label: label()}, func() {
			h.keepPictures = !h.keepPictures
			// Live sessions are committed once, when sharing stops.
			if slices.Contains(a.sessions, h) {
				if err := a.save(); err != nil {
					h.keepPictures = !h.keepPictures
					s.problem = sentence(err)
					return
				}
			}
			s.foot[i].label = label()
			if h.keepPictures {
				e.status = "Replay pictures will be kept in the local cache"
			} else {
				e.status = "Replay pictures will stay in memory only"
			}
		}})
	}
	if slices.ContainsFunc(r.frames, func(f replaySample) bool { return f.Event != "" && f.Event != "goal" }) {
		s.foot = append(s.foot, popupItem{action{label: "Next issue", icon: "warning"}, r.nextIssue})
	}
	if focus != nil {
		r.selectEntry(focus)
	}
	e.showSheet(s)
}

func (r *agentReplay) nextIssue() {
	for offset := 1; offset <= len(r.frames); offset++ {
		i := (r.at + offset) % len(r.frames)
		if event := r.frames[i].Event; event != "" && event != "goal" {
			r.seek(i)
			return
		}
	}
}

func (r *agentReplay) end() uint64 { return r.frames[len(r.frames)-1].Tick }

func (r *agentReplay) index(tick uint64) int {
	return max(0, sort.Search(len(r.frames), func(i int) bool { return r.frames[i].Tick > tick })-1)
}

func (r *agentReplay) seek(at int) {
	r.started = time.Time{}
	r.selected = nil
	r.at = max(0, min(len(r.frames)-1, at))
	r.s.placed = false
}

func (r *agentReplay) selectEntry(m *historyEntry) {
	tick := m.To
	if m.Event != "" {
		tick = m.EventTick
	}
	r.seek(r.index(tick))
	// Several inspections or a zero-tick condition can share a tick.
	for i := range r.entries {
		if r.entries[i].Number == m.Number {
			r.selected = &r.entries[i]
			break
		}
	}
}

func (r *agentReplay) toggle(now time.Time) {
	if !r.started.IsZero() {
		r.seek(r.at)
		return
	}
	if r.at == len(r.frames)-1 {
		r.seek(0)
	}
	r.origin = r.frames[r.at].Tick
	r.selected = nil
	r.started = now
	r.s.placed = false
}

// The simulation advances at 60 ticks per second. Use preview ticks, never
// the request clock or the number of pictures successfully captured.
func (r *agentReplay) advance(now time.Time) bool {
	if r.started.IsZero() || now.Before(r.started) {
		return false
	}
	elapsed := uint64(now.Sub(r.started).Seconds() * 60 * []float64{0.5, 1, 2}[r.speed])
	if elapsed >= r.end()-r.origin {
		r.seek(len(r.frames) - 1)
		return true
	}
	next := r.index(r.origin + elapsed)
	if next == r.at {
		return false
	}
	r.at = next
	return true
}

func (r *agentReplay) key(k platform.Key, ctrl bool) bool {
	if ctrl {
		return false
	}
	switch k {
	case platform.KeySpace:
		r.toggle(time.Now())
	case platform.KeyLeft:
		r.seek(r.at - 1)
	case platform.KeyRight:
		r.seek(r.at + 1)
	case platform.KeyHome:
		r.seek(0)
	case platform.KeyEnd:
		r.seek(len(r.frames) - 1)
	default:
		return false
	}
	return true
}

func (r *agentReplay) stroke(pt image.Point, _ bool) {
	rail := r.s.scrub
	width := max(1, rail.Dx()-1)
	start := r.frames[0].Tick
	tick := start + uint64(math.Round(float64(max(0, min(pt.X-rail.Min.X, width)))/float64(width)*float64(r.end()-start)))
	i := r.index(tick)
	if i+1 < len(r.frames) && tick-r.frames[i].Tick > r.frames[i+1].Tick-tick {
		i++
	}
	r.seek(i)
}

func (r *agentReplay) entry() *historyEntry {
	if r.selected != nil {
		return r.selected
	}
	tick := r.frames[r.at].Tick
	var last *historyEntry
	for i := range r.entries {
		m := &r.entries[i]
		if m.Event != "" && m.EventTick == tick || m.From < tick && tick <= m.To {
			return m
		}
		if m.From == tick && last == nil {
			last = m
		}
	}
	return last
}

func (r *agentReplay) rows(string) []sheetRow {
	active := r.entry()
	var rows []sheetRow
	for i := range r.entries {
		m := &r.entries[i]
		if r.hasMoves && (m.Method == agent.MethodPlayLook || m.Method == agent.MethodPlayRelease) {
			continue
		}
		title, icon := r.e.historyAction(m)
		note := r.e.historyTicks(m)
		if m.Event != "" || m.Ended == agent.PlayUnmet {
			note = r.e.historyOutcome(m) + "    /    " + note
			if m.Event != "goal" {
				icon = "warning"
			}
		}
		rows = append(rows, sheetRow{id: fmt.Sprintf("move-%d", m.Number), icon: icon, raw: true, label: fmt.Sprintf("%02d    %s", m.Number, title), note: note, mark: m == active, do: func() { r.selectEntry(m) }})
	}
	return rows
}

func (r *agentReplay) paint(p painter, area image.Rectangle) {
	f := r.frames[r.at]
	view := area
	view.Max.Y -= 48
	view.Max.X = view.Min.X + view.Dx()*3/5
	p.box(view, 4, theme.Edge, theme.Seam)
	view = view.Inset(2)
	size := p.px(view).Size()
	if r.last != r.at || r.scaled != nil && r.scaled.Rect.Size() != size {
		r.last, r.scaled = r.at, nil
		if img := f.decode(); img != nil && size.X > 0 && size.Y > 0 {
			w := max(1, min(size.X, size.Y*img.Rect.Dx()/img.Rect.Dy()))
			h := max(1, min(size.Y, size.X*img.Rect.Dy()/img.Rect.Dx()))
			r.scaled = image.NewRGBA(image.Rectangle{Max: size})
			small := scaleImage(img, image.Pt(w, h))
			at := image.Pt((size.X-w)/2, (size.Y-h)/2)
			draw.Draw(r.scaled, small.Rect.Add(at), small, image.Point{}, draw.Src)
		}
	}
	if r.scaled != nil {
		p.picture(view, r.scaled)
	} else {
		r.path(p, view)
	}
	x, z, y := view.Max.X+18, area.Max.X, area.Min.Y
	line := func(label string, ink uint32, bold bool) {
		p.text(image.Rect(x, y, z, y+22), label, theme.Body, ink, bold)
		y += 23
	}
	line(fmt.Sprintf(r.e.say("Tick %d / %d"), f.Tick, r.end()), theme.Jade, true)
	m := r.entry()
	if m != nil {
		action, _ := r.e.historyAction(m)
		line(action, theme.Bright, true)
	} else {
		line("Local play", theme.Soft, true)
	}
	if f.Event != "" {
		color := uint32(theme.Warn)
		if f.Event == "goal" {
			color = theme.Jade
		}
		line(r.e.historyOutcome(&historyEntry{Method: agent.MethodPlayDo, Event: f.Event}), color, true)
	} else if m != nil && m.To == f.Tick && m.Event == "" {
		line(r.e.historyOutcome(m), theme.Soft, false)
	} else {
		y += 23
	}
	y += 8
	p.hline(x, z, y, theme.Seam)
	y += 8
	if v := f.Position; v != nil {
		line("Position", theme.Quiet, false)
		line(fmt.Sprintf("%.2f, %.2f, %.2f", v[0], v[1], v[2]), theme.Soft, false)
	}
	if m != nil && m.Source != nil && f.Tick >= m.EventTick {
		open := r.e.agentOpenSource(m.Source)
		p.button(image.Rect(x, view.Max.Y-34, z, view.Max.Y-4), open.action, button{field: "sheet/agent-replay/source", do: open.do})
	} else {
		p.text(image.Rect(x, view.Max.Y-29, z, view.Max.Y-4), "Space to play    /    ← → to step", theme.Small, theme.Quiet, false)
	}
	r.controls(p, area)
}

func (r *agentReplay) controls(p painter, area image.Rectangle) {
	y := area.Max.Y - 20
	x := area.Min.X
	btn := func(w int, id, label string, disabled bool, do func()) {
		p.button(image.Rect(x, y-15, x+w, y+15), action{label: label, off: disabled}, button{field: "sheet/agent-replay/" + id, do: do})
		x += w + 6
	}
	label := "Play"
	if !r.started.IsZero() {
		label = "Pause"
	}
	btn(31, "prev", "‹", r.at == 0, func() { r.seek(r.at - 1) })
	btn(68, "play", label, len(r.frames) == 1, func() { r.toggle(time.Now()) })
	btn(31, "next", "›", r.at == len(r.frames)-1, func() { r.seek(r.at + 1) })
	btn(50, "speed", []string{"½×", "1×", "2×"}[r.speed], false, func() {
		r.speed = (r.speed + 1) % 3
		if !r.started.IsZero() {
			r.started, r.origin = time.Now(), r.frames[r.at].Tick
		}
	})
	rail := image.Rect(x+8, y-16, area.Max.X-6, y+16)
	if rail.Dx() < 8 {
		return
	}
	r.s.scrub = rail
	start := r.frames[0].Tick
	at := func(tick uint64) int {
		return rail.Min.X + int(math.Round(float64(tick-start)*float64(rail.Dx()-1)/float64(max(1, r.end()-start))))
	}
	cursor := at(r.frames[r.at].Tick)
	p.box(image.Rect(rail.Min.X, y-3, rail.Max.X, y+3), 3, theme.Steel, theme.Steel)
	if cursor > rail.Min.X {
		p.fill(image.Rect(rail.Min.X, y-3, cursor, y+3), theme.Jade)
	}
	for _, m := range r.entries {
		if m.Method == agent.MethodPlayMark || m.Method == agent.MethodPlayBack || m.Method == agent.MethodPlayTry {
			px := at(m.To)
			p.box(image.Rect(px-3, y+6, px+4, y+13), 2, theme.Jade, theme.Jade)
		}
		if m.Method != agent.MethodPlayDo {
			continue
		}
		px := at(m.To)
		p.fill(image.Rect(px-1, y-5, px+1, y+5), theme.Soft)
	}
	for _, f := range r.frames {
		if f.Event == "" {
			continue
		}
		px := at(f.Tick)
		ink := uint32(theme.Warn)
		if f.Event == "goal" {
			ink = theme.Jade
		}
		p.box(image.Rect(px-4, y-13, px+5, y-5), 3, ink, ink)
	}
	p.box(image.Rect(cursor-5, y-6, cursor+6, y+6), 5, theme.Orange, theme.Orange)
	p.register(rail, button{name: "Timeline", field: "sheet/agent-replay/seek", role: "slider", value: fmt.Sprint(r.frames[r.at].Tick), slide: func(dir int) { r.seek(r.at + dir) }, do: func() { r.seek(r.at + 1) }})
}

func (r *agentReplay) path(p painter, view image.Rectangle) {
	bounds := view.Inset(20)
	bounds.Min.Y += 14
	d := 2
	if r.flat {
		d = 1
	}
	minX, minY, maxX, maxY := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, f := range r.frames {
		if v := f.Position; v != nil {
			minX, minY, maxX, maxY = min(minX, v[0]), min(minY, v[d]), max(maxX, v[0]), max(maxY, v[d])
		}
	}
	if math.IsInf(minX, 1) {
		if m := r.entry(); m != nil && m.Source != nil && m.EventTick == r.frames[r.at].Tick {
			x, y := bounds.Min.X, (bounds.Min.Y+bounds.Max.Y)/2
			p.icon("warning", x+9, y-16, 18, theme.Warn)
			p.text(image.Rect(x+26, y-30, bounds.Max.X, y), "Script error", theme.Title, theme.Warn, true)
			p.own().text(image.Rect(x, y+4, bounds.Max.X, y+30), fmt.Sprintf("%s:%d", m.Source.File, m.Source.Line), theme.Body, theme.Bright, false)
		} else {
			p.text(bounds, "No picture recorded", theme.Body, theme.Quiet, false)
		}
		return
	}
	p.text(image.Rect(view.Min.X+10, view.Min.Y+4, view.Max.X, view.Min.Y+28), "Recorded path", theme.Small, theme.Quiet, true)
	scale := min(float64(bounds.Dx())/max(0.01, maxX-minX), float64(bounds.Dy())/max(0.01, maxY-minY))
	point := func(v *playtest.Vec) image.Point {
		dx, dy := v[0]-(minX+maxX)/2, v[d]-(minY+maxY)/2
		if r.flat {
			dy = -dy
		}
		return bounds.Min.Add(bounds.Size().Div(2)).Add(image.Pt(int(dx*scale), int(dy*scale)))
	}
	var prev image.Point
	var connected bool
	for i, f := range r.frames {
		if f.Position == nil {
			connected = false
			continue
		}
		at := point(f.Position)
		ink := uint32(theme.Steel)
		if i <= r.at {
			ink = theme.Jade
		}
		if connected {
			strokeSegment(p.fill, view, prev, at, 1, ink)
		}
		prev, connected = at, true
	}
	if v := r.frames[r.at].Position; v != nil {
		at := point(v)
		p.box(image.Rect(at.X-6, at.Y-6, at.X+7, at.Y+7), 6, theme.Orange, theme.Orange)
	}
}
