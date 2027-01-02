package studio

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/trogonengine/trogon/foundation/core/contracts/platform"
	"github.com/trogonengine/trogon/presentation/text/shape"
	"github.com/trogonengine/trogon/presentation/ui/style"
	theme "github.com/trogonengine/trogon/presentation/ui/style/studio"
)

// painter draws Studio's controls. Callers work in the window's logical
// points; the painter rounds edges to the overlay's own pixels, so text and
// hairlines stay sharp on a scaled display.
type painter struct {
	e    *studio
	dst  target
	size image.Point // logical
	out  image.Point // the overlay's pixels
	raw  bool        // text is not translated; see lang.go
}

const (
	topH     = 56 // the title bar
	footH    = 36 // the status bar
	headH    = 42 // a panel's title
	rowH     = 32
	ctlH     = 32 // a button
	stepW    = 28 // each of a stepper's - and +
	rowInset = 10 // leave room for the scrollbar outside highlighted rows
	pad      = 18 // a panel's side margin
)

// toPixels maps a logical point to an overlay of size out.
func toPixels(p, size, out image.Point) image.Point {
	return image.Pt((p.X*out.X+size.X/2)/size.X, (p.Y*out.Y+size.Y/2)/size.Y)
}

func (p painter) px(r image.Rectangle) image.Rectangle {
	return image.Rectangle{Min: toPixels(r.Min, p.size, p.out), Max: toPixels(r.Max, p.size, p.out)}
}

func (p painter) scale() float64 { return float64(p.out.X) / float64(p.size.X) }

func rgba(c uint32) color.RGBA {
	return color.RGBA{R: uint8(c >> 16), G: uint8(c >> 8), B: uint8(c), A: 255}
}

func (p painter) fill(r image.Rectangle, c uint32) { p.dst.fill(p.px(r), p.tint(c)) }

// hline and vline are hairlines: one overlay pixel at least.
// picture shows img, which has the pixel size of r, in r.
func (p painter) picture(r image.Rectangle, img *image.RGBA) { p.dst.picture(p.px(r).Min, img) }

func (p painter) hline(x0, x1, y int, c uint32) { p.fill(image.Rect(x0, y, x1, y+1), c) }
func (p painter) vline(x, y0, y1 int, c uint32) { p.fill(image.Rect(x, y0, x+1, y1), c) }

// styled draws a box in a style given in logical pixels.
func (p painter) styled(r image.Rectangle, s style.Style) {
	s.Fill.Top, s.Fill.Bottom = p.tintColor(s.Fill.Top), p.tintColor(s.Fill.Bottom)
	s.Border.Color, s.Border.Low = p.tintColor(s.Border.Color), p.tintColor(s.Border.Low)
	p.dst.box(p.px(r), s.Scale(p.scale()))
}

// box draws a rounded box. A border equal to the fill draws none.
func (p painter) box(r image.Rectangle, radius int, fill, border uint32) {
	s := style.Style{Fill: style.Solid(style.RGB(fill)), Radius: float64(radius)}
	if border != fill {
		s.Border = style.Stroke{Color: style.RGB(border), Width: 1}
	}
	p.styled(r, s)
}

func (p painter) icon(name string, x, y, size int, c uint32) {
	if name == noIcon {
		return
	}
	p.dst.icon(name, toPixels(image.Pt(x, y), p.size, p.out), max(1, int(math.Round(float64(size)*p.scale()))), p.tint(c))
}

// Labels are shaped once and kept while consecutive frames show them.
type labelKey struct {
	text string
	size float64
	c    uint32
	bold bool
}

type label struct {
	img    *image.RGBA
	ascent float64
}

type fitKey struct {
	labelKey
	width int
}

type labels struct {
	shaper    shape.Shaper
	old, live map[labelKey]label
	widths    map[labelKey]float64
	fits      map[fitKey]string
}

// begin starts a frame and drops what the previous one did not draw.
func (l *labels) begin() {
	l.old, l.live = l.live, make(map[labelKey]label, len(l.live))
	if len(l.widths) > 4096 {
		l.widths, l.fits = nil, nil
	}
	if l.widths == nil {
		l.widths, l.fits = map[labelKey]float64{}, map[fitKey]string{}
	}
}

func (l *labels) width(s string, size float64, bold bool) float64 {
	k := labelKey{text: s, size: size, bold: bold}
	w, ok := l.widths[k]
	if !ok {
		w = l.shaper.Layout(s, size, bold).Width()
		l.widths[k] = w
	}
	return w
}

// fit shortens s with an ellipsis until it is at most width wide.
func (l *labels) fit(s string, size float64, bold bool, width int) string {
	if l.width(s, size, bold) <= float64(width) {
		return s
	}
	k := fitKey{labelKey{text: s, size: size, bold: bold}, width}
	if out, ok := l.fits[k]; ok {
		return out
	}
	r := []rune(s)
	lo, hi := 0, len(r) // the longest prefix that fits
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if l.width(strings.TrimRight(string(r[:mid]), " ")+"…", size, bold) <= float64(width) {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	out := ""
	if lo > 0 {
		out = strings.TrimRight(string(r[:lo]), " ") + "…"
	}
	l.fits[k] = out
	return out
}

func (l *labels) get(k labelKey) label {
	if v, ok := l.live[k]; ok {
		return v
	}
	v, ok := l.old[k]
	if !ok {
		line := l.shaper.Layout(k.text, k.size, k.bold).(*shape.Line)
		a, d, ia, id := line.Box()
		a, d = math.Ceil(max(a, ia)), math.Ceil(max(d, id))
		v = label{img: line.Render(int(math.Ceil(line.Width()))+2, int(a+d), 1, a, rgba(k.c)), ascent: a}
	}
	l.live[k] = v
	return v
}

// width is a label's advance in logical pixels.
func (p painter) width(s string, size int, bold bool) int {
	s = p.say(s)
	k := p.scale()
	return int(math.Ceil(p.e.labels.width(s, float64(size)*k, bold) / k))
}

// align places a label across its box.
type align int

const (
	alignLeft align = iota
	alignMid
	alignRight
)

// put draws one line centred vertically in r on its cap height, cut with
// an ellipsis where r ends. It returns the x where the text ends.
func (p painter) put(r image.Rectangle, s string, size int, c uint32, bold bool, a align) int {
	if s == "" || r.Empty() {
		return r.Min.X
	}
	s = p.say(s)
	k, b := p.scale(), p.px(r)
	px := float64(size) * k
	s = p.e.labels.fit(s, px, bold, b.Dx())
	if s == "" {
		return r.Min.X
	}
	w := p.e.labels.width(s, px, bold)
	x := b.Min.X
	switch a {
	case alignMid:
		x += int(math.Round((float64(b.Dx()) - w) / 2))
	case alignRight:
		x = b.Max.X - int(math.Round(w))
	}
	// Inter's capitals are 0.727 em high.
	base := float64(b.Min.Y) + (float64(b.Dy())+.727*px)/2
	p.dst.text(image.Pt(x, int(math.Round(base))), labelKey{s, px, p.tint(c), bold})
	return r.Min.X + int(math.Ceil((float64(x-b.Min.X)+w)/k))
}

func (p painter) text(r image.Rectangle, s string, size int, c uint32, bold bool) int {
	return p.put(r, s, size, c, bold, alignLeft)
}

// paragraph wraps s to width and draws at most lines of it from y. It
// returns the y below them.
func (p painter) paragraph(x0, x1, y int, s string, c uint32, lines int) int {
	const step = 17
	s = p.say(s)
	p = p.own()
	line := ""
	flush := func() {
		if line != "" && lines > 0 {
			p.text(image.Rect(x0, y, x1, y+step), line, theme.Small, c, false)
			y += step
			lines--
		}
		line = ""
	}
	words := strings.Fields(s)
	for i, w := range words {
		next := strings.TrimSpace(line + " " + w)
		if line != "" && p.width(next, theme.Small, false) > x1-x0 {
			if lines == 1 {
				line = strings.Join(append([]string{line}, words[i:]...), " ")
				break
			}
			flush()
			next = w
		}
		line = next
	}
	flush()
	return y
}

// keycap draws a shortcut chip whose right edge is at x and returns its
// left edge.
func (p painter) keycap(x, y int, key string, c, border uint32) int {
	w := max(18, p.width(key, theme.Caption, false)+10)
	r := image.Rect(x-w, y-9, x, y+9)
	p.styled(r, style.Style{Border: style.Stroke{Color: style.RGB(border), Width: 1}, Radius: 4})
	p.put(r, key, theme.Caption, c, false, alignMid)
	return r.Min.X
}

// over reports whether the pointer is on r and free to press it.
func (p painter) over(r image.Rectangle) bool {
	return p.e.mouse.In(r) && p.e.drag == nil
}

// action is what a button shows.
type action struct {
	icon, label, key string
	tint             uint32 // the icon's colour; 0 for the label's
	primary          bool
	off              bool // shown, but not available
	mark             bool // a tick stands for the icon: this is on
	rule             bool // in a menu, a line above starts a new group
}

func press(k platform.Key, ctrl bool) button { return button{key: k, ctrl: ctrl} }

func (p painter) register(r image.Rectangle, b button) {
	b.bounds, b.shortcut = r, p.e.keyText(b.shortcut)
	p.e.buttons = append(p.e.buttons, p.e.explain(b))
}

// button draws a framed button and registers it.
// actionWidth reserves space for the same parts as painter.content. Measure
// at logical scale so a change of pixel density never moves a hit target.
func (p painter) actionWidth(a action) int {
	p.out = p.size
	w := p.width(a.label, theme.Body, true) + 24
	if a.icon != "" {
		w += 24
	}
	if key := p.e.keyText(a.key); key != "" && p.e.options().ButtonKeys {
		w += max(18, p.width(key, theme.Caption, false)+10) + 6
	}
	return w
}

func (p painter) button(r image.Rectangle, a action, b button) {
	var state style.State
	switch {
	case a.off:
		state = style.Disabled
	case p.over(r):
		state = style.Hovered
	}
	look := theme.Default().Button(a.primary, state)
	p.styled(r, look)
	c := look.Text.Color
	p.content(r, a, uint32(c.R)<<16|uint32(c.G)<<8|uint32(c.B), true)
	b.shortcut, b.disabled = a.key, a.off
	if b.name == "" {
		b.name = a.label
	}
	if b.name == "" {
		b.name = humanize(a.icon)
	}
	if a.label == "‹" && b.name == a.label {
		b.name = "Previous results"
	}
	if a.label == "›" && b.name == a.label {
		b.name = "Next results"
	}
	p.register(r, b)
}

// item draws a borderless menu row, for lists of commands.
func (p painter) item(r image.Rectangle, a action, b button) {
	if p.over(r) {
		p.box(r, 4, theme.Steel, theme.Steel)
	}
	if a.tint == 0 {
		a.tint = theme.Quiet
	}
	p.content(r, a, theme.Soft, false)
	b.name, b.shortcut, b.disabled = a.label, a.key, a.off
	p.register(r, b)
}

func (p painter) content(r image.Rectangle, a action, c uint32, bold bool) {
	tint, quiet, rim := a.tint, uint32(theme.Quiet), uint32(theme.Bevel)
	if a.primary {
		quiet, rim = c, 0xb0560f
	}
	if tint == 0 || a.off {
		tint = c
	}
	mid := (r.Min.Y + r.Max.Y) / 2
	if a.label == "" {
		p.icon(a.icon, (r.Min.X+r.Max.X)/2, mid, 16, tint)
		return
	}
	x, x1 := r.Min.X+10, r.Max.X-10
	a.key = p.e.keyText(a.key)
	if a.key != "" && p.e.options().ButtonKeys {
		x1 = p.keycap(x1+2, mid, a.key, quiet, rim) - 6
	}
	if a.mark {
		a.icon, tint = "check", theme.Jade
	}
	if a.icon != "" {
		p.icon(a.icon, x+7, mid, 15, tint)
		x += 24
	}
	size := theme.Body
	if p.width(a.label, size, bold) > x1-x {
		size = theme.Small
	}
	p.text(image.Rect(x, r.Min.Y, x1, r.Max.Y), a.label, size, c, bold)
}

// panel fills a dock and draws its title bar. It returns the y below it.
func (p painter) panel(r image.Rectangle, title, note string) int {
	p.fill(r, theme.Rail)
	p.fill(image.Rect(r.Min.X, r.Min.Y, r.Max.X, r.Min.Y+headH-1), theme.Coal)
	p.hline(r.Min.X, r.Max.X, r.Min.Y+headH-1, theme.Seam)
	x := p.text(image.Rect(r.Min.X+pad, r.Min.Y, r.Max.X-pad, r.Min.Y+headH), title, theme.Body, theme.Bright, true)
	x = p.help(x+4, r.Min.Y+headH/2, title)
	p.put(image.Rect(x+6, r.Min.Y, r.Max.X-pad, r.Min.Y+headH), note, theme.Small, theme.Quiet, false, alignRight)
	return r.Min.Y + headH
}

// section starts a group inside a panel: a hairline across r, then a
// title. It returns the y of the group's first row.
func (p painter) section(r image.Rectangle, y int, title, note string) int {
	p.fill(image.Rect(r.Min.X, y, r.Max.X, y+32), theme.Coal)
	p.hline(r.Min.X, r.Max.X, y, theme.Seam)
	return p.heading(r, y+8, title, note)
}

func (p painter) heading(r image.Rectangle, y int, title, note string) int {
	x := p.text(image.Rect(r.Min.X+pad, y, r.Max.X-pad, y+24), title, theme.Small, theme.Soft, true)
	p.put(image.Rect(x+10, y, r.Max.X-pad, y+24), note, theme.Caption, theme.Quiet, false, alignRight)
	return y + 28
}

// entryRow is one row of a list.
type entryRow struct {
	icon, label, note string
	tint, noteTint    uint32
	indent            int
	selected, marked  bool
}

func (p painter) row(r image.Rectangle, it entryRow, b button) {
	fg, bold := uint32(theme.Soft), false
	switch {
	case it.selected:
		p.box(r, 4, theme.Selected, theme.Selected)
		fg, bold = theme.Bright, true
	case it.marked:
		p.box(r, 4, 0x1d2d2b, 0x1d2d2b)
		fg = theme.Bright
	case p.over(r):
		p.box(r, 4, theme.Steel, theme.Steel)
	}
	tint := it.tint
	if tint == 0 {
		tint = theme.Quiet
		if it.selected || it.marked {
			tint = theme.Jade
		}
	}
	x := r.Min.X + 8 + 14*it.indent
	if it.icon != "" {
		p.icon(it.icon, x+7, (r.Min.Y+r.Max.Y)/2, 14, tint)
		x += 24
	}
	// The name may take the row; the note gives way first.
	x1 := r.Max.X - 8
	name := min(p.width(it.label, theme.Body, bold), x1-x)
	noteTint := it.noteTint
	if noteTint == 0 {
		noteTint = theme.Quiet
		if it.selected {
			noteTint = theme.Soft
		}
	}
	if room := image.Rect(x+name+10, r.Min.Y, x1, r.Max.Y); room.Dx() >= 24 {
		p.put(room, it.note, theme.Small, noteTint, false, alignRight)
	}
	p.text(image.Rect(x, r.Min.Y, x1, r.Max.Y), it.label, theme.Body, fg, bold)
	b.name, b.value, b.role, b.selected = it.label, it.note, "listitem", it.selected || it.marked
	p.register(r, b)
}

// scroll marks which part of a longer list shows, at the panel's edge.
func (p painter) scroll(x, y0, y1, start, shown, total int) {
	if total <= shown || y1-y0 < 24 {
		return
	}
	h := max(20, (y1-y0)*shown/total)
	y := y0 + (y1-y0-h)*start/max(1, total-shown)
	p.box(image.Rect(x-6, y, x-3, min(y1, y+h)), 1, theme.Bevel, theme.Bevel)
}

// well draws a recessed field and returns the room for its text.
func (p painter) well(r image.Rectangle, focus bool) image.Rectangle {
	var state style.State
	switch {
	case focus:
		state = style.Focused
	case p.over(r):
		state = style.Hovered
	}
	p.styled(r, theme.Default().Field(state))
	return image.Rect(r.Min.X+10, r.Min.Y, r.Max.X-8, r.Max.Y)
}

// stepper draws a value with - and + as one control and registers the two
// buttons, which minus and plus describe. A nil pair shows the value alone.
func (p painter) stepper(r image.Rectangle, axis, value string, tint uint32, pair *[2]button) {
	in := p.well(r, p.e.numbers.frames(r))
	if axis != "" {
		p.text(image.Rect(in.Min.X, r.Min.Y, in.Min.X+12, r.Max.Y), axis, theme.Small, tint, true)
		in.Min.X += 20
	}
	if pair != nil {
		const w = stepW
		in.Max.X = r.Max.X - 2*w - 4
		for i, b := range pair {
			cell := image.Rect(r.Max.X-(2-i)*w, r.Min.Y, r.Max.X-(1-i)*w, r.Max.Y)
			fg := uint32(theme.Quiet)
			if p.over(cell) {
				p.box(cell.Inset(2), 3, theme.Raised, theme.Raised)
				fg = theme.Bright
			}
			p.vline(cell.Min.X, r.Min.Y+1, r.Max.Y-1, theme.Seam)
			p.icon([]string{"minus", "add"}[i], (cell.Min.X+cell.Max.X)/2, (cell.Min.Y+cell.Max.Y)/2, 12, fg)
			name := stepName(axis, b.field, i)
			if axis == "" && b.name != "" {
				name = stepLabel(b.name, i)
			}
			b.name, b.value = name, value
			p.register(cell, b)
		}
	}
	p.text(in, value, theme.Small, theme.Bright, false)
}

// pair draws a quiet name with its value aligned right.
func (p painter) pair(x0, x1, y int, name, value string, c uint32) int {
	x := p.text(image.Rect(x0, y, x1, y+20), name, theme.Small, theme.Quiet, false)
	p.put(image.Rect(x+8, y, x1, y+20), value, theme.Small, c, false, alignRight)
	return y + 20
}

// verdict is a state in one line: an icon and what it means.
func (p painter) verdict(x0, x1, y int, icon, s string, c uint32) int {
	p.icon(icon, x0+7, y+11, 14, c)
	p.text(image.Rect(x0+22, y, x1, y+22), s, theme.Body, theme.Bright, true)
	return y + 24
}

// humanize turns a schema name such as step_height into Step height.
func humanize(s string) string {
	s = strings.ReplaceAll(s, "_", " ")
	if base, lane, ok := strings.Cut(s, "."); ok && len(lane) == 1 {
		s = base + " " + strings.ToUpper(lane)
	}
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// outline strokes r's edges inside it.
func outline(fill func(image.Rectangle, uint32), r image.Rectangle, c uint32, width int) {
	for _, edge := range []image.Rectangle{
		{Min: r.Min, Max: image.Pt(r.Max.X, r.Min.Y+width)}, {Min: image.Pt(r.Min.X, r.Max.Y-width), Max: r.Max},
		{Min: r.Min, Max: image.Pt(r.Min.X+width, r.Max.Y)}, {Min: image.Pt(r.Max.X-width, r.Min.Y), Max: r.Max},
	} {
		fill(edge, c)
	}
}

func (p painter) switchControl(r image.Rectangle, b button) {
	edge, cy := r.Max.X, (r.Min.Y+r.Max.Y)/2
	b.role = "switch"
	b.value = fmt.Sprint(b.selected)
	bg, fg, knob := uint32(theme.Raised), uint32(theme.Soft), edge-31
	if b.selected {
		bg, fg, knob = theme.Jade, theme.Coal, edge-11
	}
	if b.disabled {
		bg, fg = theme.Steel, theme.Quiet
	} else {
		if p.over(r) {
			p.box(image.Rect(edge-46, cy-15, edge+4, cy+15), 14, theme.Bevel, theme.Bevel)
		}
		p.register(r, b)
	}
	p.box(image.Rect(edge-42, cy-11, edge, cy+11), 11, bg, bg)
	p.box(image.Rect(knob-8, cy-8, knob+8, cy+8), 8, fg, fg)
}

// Step only along the visible dominant axis, even for huge offscreen tiles.
func strokeSegment(fill func(image.Rectangle, uint32), vp image.Rectangle, a, b image.Point, radius int, ink uint32) {
	lo, hi := vp.Min.X, vp.Max.X
	steep := math.Abs(float64(b.Y-a.Y)) > math.Abs(float64(b.X-a.X))
	if steep {
		a, b = image.Pt(a.Y, a.X), image.Pt(b.Y, b.X)
		lo, hi = vp.Min.Y, vp.Max.Y
	}
	if a.X > b.X {
		a, b = b, a
	}
	dy := float64(b.Y-a.Y) / float64(max(1, b.X-a.X))
	for x := max(lo, a.X); x <= min(hi-1, b.X); x++ {
		y := a.Y + int(math.Round(float64(x-a.X)*dy))
		q := image.Pt(x, y)
		if steep {
			q = image.Pt(y, x)
		}
		fill(image.Rectangle{Min: q, Max: q.Add(image.Pt(1, 1))}.Inset(-radius), ink)
	}
}
