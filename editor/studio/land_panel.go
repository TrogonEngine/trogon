package studio

import (
	"errors"
	"fmt"
	"image"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/trogonengine/trogon/core/contracts/platform"
	"github.com/trogonengine/trogon/worlds/terrain"
	theme "github.com/trogonengine/ui/style/studio"
)

type landscapePanel struct {
	*landscapeEdit
	s       *sheet
	active  int // -1 while choosing a tool or placing a first point
	brush   terrain.Layer
	height  *int32 // centimetres for the next point, nil follows the ground on roads
	view    image.Rectangle
	overlay *image.RGBA
}

func (e *studio) editLandscape() {
	edit, err := e.newLandscapeEdit()
	if err != nil {
		e.fail(err)
		return
	}
	d := &landscapePanel{landscapeEdit: edit, active: -1}
	s := &sheet{name: "terrain-layers", title: "Terrain layers", side: true, leavePreview: edit.revert}
	d.s = s
	s.rows = d.rows
	s.paintChart = d.paint
	s.stroke = d.click
	s.key = func(k platform.Key, ctrl bool) bool {
		if ctrl && (k == platform.KeyZ || k == platform.KeyY) {
			d.history(k == platform.KeyY || e.access.shift)
			return true
		}
		return false
	}
	s.foot = []popupItem{
		{action{label: "Apply to scene", primary: true}, func() { d.report(d.apply()) }},
		{action{label: "Cancel", key: "Esc"}, e.closeSheet},
	}
	d.show()
}

func (d *landscapePanel) report(err error) bool {
	if err != nil {
		d.s.problem = sentence(err)
		return false
	}
	d.s.problem = ""
	d.s.stale = true
	return true
}

func (d *landscapePanel) show() {
	d.e.showSheet(d.s)
	if d.e.sheet == d.s {
		d.report(d.preview(d.layers))
	}
}

func (d *landscapePanel) selectLayer(i int, brush terrain.Layer) {
	d.active, d.brush, d.height = i, brush, nil
	switch d.layer().Mode {
	case "river":
		h := int32(-150)
		d.height = &h
	case "sculpt":
		h := int32(100)
		d.height = &h
	}
	d.s.index, d.s.top, d.s.placed, d.s.stale = 0, 0, false, true
	d.s.problem = ""
}
func (d *landscapePanel) layer() terrain.Layer {
	if d.active < 0 {
		return d.brush
	}
	return d.layers[d.active]
}
func (d *landscapePanel) history(forward bool) {
	if forward && len(d.redo) == 0 || !forward && len(d.undo) == 0 {
		return
	}
	if d.report(d.restore(forward)) {
		d.selectLayer(-1, terrain.Layer{})
	}
}

func (d *landscapePanel) replace(l terrain.Layer) error {
	next := slices.Clone(d.layers)
	index := d.active
	if index < 0 {
		if len(l.Points) == 0 {
			// A tool with no points is just a brush setting.
			check := l
			check.Points = []terrain.ControlPoint{{}}
			if l.Mode == "river" {
				check.Points[0].HeightCM = -1
			}
			if _, err := terrain.CompileLandscape([]terrain.Layer{check}); err != nil {
				return err
			}
			d.brush = l
			return nil
		}
		index = len(next)
		next = append(next, l)
	} else {
		next[index] = l
	}
	if err := d.change(next); err != nil {
		return err
	}
	d.active = index
	return nil
}

func (d *landscapePanel) click(pt image.Point, first bool) {
	l := d.layer()
	if !first || l.Mode == "" || l.Disabled {
		return
	}
	hit, ok := d.e.floorAt(d.view, pt)
	if !ok {
		d.s.problem = "Click closer to the terrain."
		return
	}
	round := func(x float32) int32 { return int32(math.Round(float64(x))) }
	p := terrain.ControlPoint{X: round(hit[0]), Z: round(hit[2])}
	if d.height != nil {
		p.HeightCM = *d.height
	} else if l.Mode == "road" {
		y, ok := d.e.floorHeight(float32(p.X), float32(p.Z))
		if !ok {
			return
		}
		p.HeightCM = round(y * 100)
	}
	l.Points = append(slices.Clip(l.Points), p)
	d.report(d.replace(l))
}

func (d *landscapePanel) paint(p painter, _ image.Rectangle) {
	d.drawLayer(p, d.s, d.layer())
}

func (d *landscapePanel) drawLayer(p painter, s *sheet, l terrain.Layer) {
	d.view = d.e.viewRect(p.size)
	s.canvas = d.view
	s.canvas.Max.X = min(s.canvas.Max.X, s.area.Min.X)
	if s.canvas.Empty() || len(l.Points) == 0 && l.Mode != "plant" {
		return
	}
	g := d.e.viewFrame(d.view)
	a := p.axisLayer(s.canvas)
	if l.Mode == "plant" {
		d.e.visitVisibleSites(g, s.canvas, func(pt axisPoint, registered bool) {
			ink := uint32(theme.Jade)
			if !registered {
				ink = theme.Orange
			}
			a.square(pt, 3, theme.Edge)
			a.square(pt, 2, ink)
		})
	}
	if !l.Disabled && len(l.Points) > 0 {
		d.footprint(a, g, l.Points[len(l.Points)-1], float32(l.Radius))
	}
	for i, v := range l.Points {
		x, z := float32(v.X), float32(v.Z)
		y, ok := d.e.floorHeight(x, z)
		if !ok {
			continue
		}
		pt, ok := projectKey(g, vec{x, y, z})
		if !ok || !axisPixel(pt).In(s.canvas) {
			continue
		}
		ink := uint32(theme.Jade)
		if i == len(l.Points)-1 {
			ink = theme.Orange
		}
		a.square(pt, 6, theme.Edge)
		a.square(pt, 4, ink)
	}
	a.draw(&d.overlay)
}

// Follow the ground around the most recent dab, including steep banks.
func (d *landscapePanel) footprint(a *axisLayer, g gizmoFrame, v terrain.ControlPoint, radius float32) {
	const segments = 32
	var last axisPoint
	var visible bool
	for i := 0; i <= segments; i++ {
		sin, cos := math.Sincos(2 * math.Pi * float64(i) / segments)
		x, z := float32(v.X)+radius*float32(cos), float32(v.Z)+radius*float32(sin)
		y, ground := d.e.floorHeight(x, z)
		pt, ok := projectKey(g, vec{x, y, z})
		if visible && ok && ground {
			a.stroke(last, pt, 1.5, theme.Orange, 210)
		}
		last, visible = pt, ok && ground
	}
}

func (d *landscapePanel) ask(title, note, text string, commit func(string) error) {
	q := &sheet{name: "terrain-layer-input", title: title, ask: title, note: note, text: text, done: "Preview", back: d.show, dismiss: d.show}
	q.enter = func(input string) error {
		if err := commit(strings.TrimSpace(input)); err != nil {
			return err
		}
		d.show()
		return nil
	}
	d.e.showSheet(q)
}

func pointText(points []terrain.ControlPoint) string {
	var text []string
	for _, p := range points {
		text = append(text, fmt.Sprintf("%d %d %d", p.X, p.Z, p.HeightCM))
	}
	return strings.Join(text, ", ")
}

func parsePoints(input string) ([]terrain.ControlPoint, error) {
	var points []terrain.ControlPoint
	for _, row := range strings.Split(input, ",") {
		fields := strings.Fields(row)
		if len(fields) != 3 {
			return nil, errors.New("enter X Z height for each point, separated by commas")
		}
		var p terrain.ControlPoint
		for i, v := range []*int32{&p.X, &p.Z, &p.HeightCM} {
			n, err := strconv.ParseInt(fields[i], 10, 32)
			if err != nil {
				return nil, errors.New("use whole metres for X and Z and centimetres for height")
			}
			*v = int32(n)
		}
		points = append(points, p)
	}
	return points, nil
}
