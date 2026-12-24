package ui

import (
	"embed"
	"encoding/xml"
	"fmt"
	"image"
	"image/color"
	"math"
	"strconv"
	"strings"
)

// The editor's line icons are SVG files drawn on a 24-unit grid with round
// caps. Only the subset they use is read: path (M L H V C S Q A Z, absolute
// and relative), line, polyline, polygon, rect with rx, circle and ellipse,
// with stroke, fill, fill-opacity and stroke-width. Each icon is rasterised
// once per size into alpha layers, so it costs nothing per frame.
//
//go:embed icons/*.svg
var iconFiles embed.FS

type svgShape struct {
	paths   [][]vec2 // flattened subpaths in viewBox units
	closed  []bool
	stroke  bool
	fill    bool
	opacity float64
	colour  uint32 // fixed fill colour, or 0 for currentColor
	width   float64
}

type vec2 struct{ x, y float64 }

type svgIcon struct {
	w, h   float64
	shapes []svgShape
}

type svgNode struct {
	XMLName xml.Name
	Attrs   []xml.Attr `xml:",any,attr"`
	Nodes   []svgNode  `xml:",any"`
}

func (n svgNode) attr(name string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == name {
			return a.Value
		}
	}
	return ""
}

func num(s string) float64 {
	v, _ := strconv.ParseFloat(strings.TrimSpace(s), 64)
	return v
}

func loadIcon(name string) (svgIcon, error) {
	b, err := iconFiles.ReadFile("icons/" + name + ".svg")
	if err != nil {
		return svgIcon{}, err
	}
	var root svgNode
	if err := xml.Unmarshal(b, &root); err != nil {
		return svgIcon{}, fmt.Errorf("%s: %w", name, err)
	}
	icon := svgIcon{w: 24, h: 24}
	if vb := strings.Fields(root.attr("viewBox")); len(vb) == 4 {
		icon.w, icon.h = num(vb[2]), num(vb[3])
	}
	base := svgShape{stroke: root.attr("stroke") != "" && root.attr("stroke") != "none", fill: root.attr("fill") == "currentColor", opacity: 1, width: 2}
	if w := root.attr("stroke-width"); w != "" {
		base.width = num(w)
	}
	for _, n := range root.Nodes {
		s := base
		s.paths, s.closed = nil, nil
		switch f := n.attr("fill"); {
		case f == "none":
			s.fill = false
		case f == "currentColor":
			s.fill = true
		case strings.HasPrefix(f, "#"):
			c, err := strconv.ParseUint(f[1:], 16, 32)
			if err != nil {
				return svgIcon{}, fmt.Errorf("%s: fill %q", name, f)
			}
			s.fill, s.colour = true, uint32(c)|0xff000000
		}
		if st := n.attr("stroke"); st == "none" {
			s.stroke = false
		}
		if o := n.attr("fill-opacity"); o != "" {
			s.opacity = num(o)
		}
		if err := s.add(n); err != nil {
			return svgIcon{}, fmt.Errorf("%s: %w", name, err)
		}
		icon.shapes = append(icon.shapes, s)
	}
	return icon, nil
}

func (s *svgShape) sub(pts []vec2, closed bool) {
	if len(pts) > 0 {
		s.paths = append(s.paths, pts)
		s.closed = append(s.closed, closed)
	}
}

func points(list string) []vec2 {
	f := strings.FieldsFunc(list, func(r rune) bool { return r == ' ' || r == ',' || r == '\n' || r == '\t' })
	var out []vec2
	for i := 0; i+1 < len(f); i += 2 {
		out = append(out, vec2{num(f[i]), num(f[i+1])})
	}
	return out
}

func ellipse(cx, cy, rx, ry float64) []vec2 {
	const n = 48
	out := make([]vec2, n)
	for i := range out {
		a := 2 * math.Pi * float64(i) / n
		out[i] = vec2{cx + rx*math.Cos(a), cy + ry*math.Sin(a)}
	}
	return out
}

func (s *svgShape) add(n svgNode) error {
	a := func(k string) float64 { return num(n.attr(k)) }
	switch n.XMLName.Local {
	case "path":
		return s.path(n.attr("d"))
	case "line":
		s.sub([]vec2{{a("x1"), a("y1")}, {a("x2"), a("y2")}}, false)
	case "polyline":
		s.sub(points(n.attr("points")), false)
	case "polygon":
		s.sub(points(n.attr("points")), true)
	case "circle":
		s.sub(ellipse(a("cx"), a("cy"), a("r"), a("r")), true)
	case "ellipse":
		s.sub(ellipse(a("cx"), a("cy"), a("rx"), a("ry")), true)
	case "rect":
		x, y, w, h, r := a("x"), a("y"), a("width"), a("height"), a("rx")
		r = min(r, w/2, h/2)
		d := fmt.Sprintf("M%g %gh%gq%g 0 %g %gv%gq0 %g %g %gh%gq%g 0 %g %gv%gq0 %g %g %gz",
			x+r, y, w-2*r, r, r, r, h-2*r, r, -r, r, -(w - 2*r), -r, -r, -r, -(h - 2*r), -r, r, -r)
		return s.path(d)
	default:
		return fmt.Errorf("unsupported element %q", n.XMLName.Local)
	}
	return nil
}

// tokens splits path data into commands and numbers, including the
// compact forms "1.5.5" and "2-3".
func tokens(d string) []string {
	var out []string
	cur := ""
	dot := false
	flush := func() {
		if cur != "" {
			out = append(out, cur)
		}
		cur, dot = "", false
	}
	for i := 0; i < len(d); i++ {
		c := d[i]
		switch {
		case strings.IndexByte("MmLlHhVvCcSsQqAaZz", c) >= 0:
			flush()
			out = append(out, string(c))
		case c == '-':
			if cur != "" && !strings.HasSuffix(cur, "e") {
				flush()
			}
			cur += "-"
		case c == '.':
			if dot {
				flush()
			}
			cur += "."
			dot = true
		case c >= '0' && c <= '9' || c == 'e':
			cur += string(c)
		default:
			flush()
		}
	}
	flush()
	return out
}

func (s *svgShape) path(d string) error {
	t := tokens(d)
	var pts []vec2
	var pos, start, ctrl vec2
	var cmd byte
	i := 0
	next := func() float64 {
		if i >= len(t) {
			return 0
		}
		v := num(t[i])
		i++
		return v
	}
	isNum := func() bool { return i < len(t) && strings.IndexByte("MmLlHhVvCcSsQqAaZz", t[i][0]) < 0 }
	cubic := func(p1, p2, p3 vec2) {
		p0 := pos
		for k := 1; k <= 16; k++ {
			u := float64(k) / 16
			v := 1 - u
			pts = append(pts, vec2{
				v*v*v*p0.x + 3*v*v*u*p1.x + 3*v*u*u*p2.x + u*u*u*p3.x,
				v*v*v*p0.y + 3*v*v*u*p1.y + 3*v*u*u*p2.y + u*u*u*p3.y,
			})
		}
		ctrl, pos = p2, p3
	}
	for i < len(t) {
		if !isNum() {
			cmd = t[i][0]
			i++
		}
		rel := cmd >= 'a'
		off := func(p vec2) vec2 {
			if rel {
				return vec2{p.x + pos.x, p.y + pos.y}
			}
			return p
		}
		upper := cmd &^ 0x20
		if upper != 'C' && upper != 'S' && upper != 'Q' {
			ctrl = pos
		}
		switch upper {
		case 'M':
			s.sub(pts, false)
			pos = off(vec2{next(), next()})
			start, pts = pos, []vec2{pos}
			if rel {
				cmd = 'l'
			} else {
				cmd = 'L'
			}
		case 'L':
			pos = off(vec2{next(), next()})
			pts = append(pts, pos)
		case 'H':
			x := next()
			if rel {
				x += pos.x
			}
			pos.x = x
			pts = append(pts, pos)
		case 'V':
			y := next()
			if rel {
				y += pos.y
			}
			pos.y = y
			pts = append(pts, pos)
		case 'C':
			p1 := off(vec2{next(), next()})
			p2 := off(vec2{next(), next()})
			cubic(p1, p2, off(vec2{next(), next()}))
		case 'S':
			p1 := vec2{2*pos.x - ctrl.x, 2*pos.y - ctrl.y}
			p2 := off(vec2{next(), next()})
			cubic(p1, p2, off(vec2{next(), next()}))
		case 'Q':
			q := off(vec2{next(), next()})
			end := off(vec2{next(), next()})
			cubic(vec2{pos.x + 2*(q.x-pos.x)/3, pos.y + 2*(q.y-pos.y)/3}, vec2{end.x + 2*(q.x-end.x)/3, end.y + 2*(q.y-end.y)/3}, end)
		case 'A':
			rx, ry, rot := next(), next(), next()
			large, sweep := next() != 0, next() != 0
			end := off(vec2{next(), next()})
			pts = append(pts, arc(pos, end, rx, ry, rot, large, sweep)...)
			pos = end
		case 'Z':
			pts = append(pts, start)
			s.sub(pts, true)
			pos, pts = start, []vec2{start}
		default:
			return fmt.Errorf("path command %q", cmd)
		}
	}
	if len(pts) > 1 {
		s.sub(pts, false)
	}
	return nil
}

// arc flattens an SVG elliptical arc using the endpoint-to-centre
// conversion from the SVG specification, appendix B.2.4.
func arc(p0, p1 vec2, rx, ry, deg float64, large, sweep bool) []vec2 {
	if rx == 0 || ry == 0 || p0 == p1 {
		return []vec2{p1}
	}
	rx, ry = math.Abs(rx), math.Abs(ry)
	phi := deg * math.Pi / 180
	cos, sin := math.Cos(phi), math.Sin(phi)
	dx, dy := (p0.x-p1.x)/2, (p0.y-p1.y)/2
	x1 := cos*dx + sin*dy
	y1 := -sin*dx + cos*dy
	if l := x1*x1/(rx*rx) + y1*y1/(ry*ry); l > 1 {
		rx, ry = rx*math.Sqrt(l), ry*math.Sqrt(l)
	}
	num := rx*rx*ry*ry - rx*rx*y1*y1 - ry*ry*x1*x1
	den := rx*rx*y1*y1 + ry*ry*x1*x1
	k := math.Sqrt(max(0, num/den))
	if large == sweep {
		k = -k
	}
	cx1, cy1 := k*rx*y1/ry, -k*ry*x1/rx
	cx := cos*cx1 - sin*cy1 + (p0.x+p1.x)/2
	cy := sin*cx1 + cos*cy1 + (p0.y+p1.y)/2
	angle := func(ux, uy, vx, vy float64) float64 {
		return math.Atan2(ux*vy-uy*vx, ux*vx+uy*vy)
	}
	t1 := angle(1, 0, (x1-cx1)/rx, (y1-cy1)/ry)
	dt := angle((x1-cx1)/rx, (y1-cy1)/ry, (-x1-cx1)/rx, (-y1-cy1)/ry)
	if !sweep && dt > 0 {
		dt -= 2 * math.Pi
	} else if sweep && dt < 0 {
		dt += 2 * math.Pi
	}
	n := max(4, int(math.Ceil(math.Abs(dt)/(math.Pi/16))))
	out := make([]vec2, n)
	for i := range out {
		t := t1 + dt*float64(i+1)/float64(n)
		x, y := rx*math.Cos(t), ry*math.Sin(t)
		out[i] = vec2{cos*x - sin*y + cx, sin*x + cos*y + cy}
	}
	out[n-1] = p1
	return out
}

// iconLayer is one colour of a rasterised icon: alpha coverage and either
// a fixed colour or zero for the caller's colour.
type iconLayer struct {
	mask   *image.Alpha
	colour uint32
}

// rasterIcon draws an icon at size px (height) with 4x4 supersampling.
// A shape's fill and stroke are combined; fill opacity scales the fill.
func rasterIcon(icon svgIcon, size int) []iconLayer {
	const n = 4
	scale := icon.h / float64(size)
	w := int(math.Round(icon.w / scale))
	var layers []iconLayer
	layer := func(c uint32) *image.Alpha {
		for _, l := range layers {
			if l.colour == c {
				return l.mask
			}
		}
		m := image.NewAlpha(image.Rect(0, 0, w, size))
		layers = append(layers, iconLayer{m, c})
		return m
	}
	for _, s := range icon.shapes {
		m := layer(s.colour)
		half := s.width / 2
		for y := range size {
			for x := range w {
				var cover float64
				for i := range n * n {
					px := (float64(n*x+i%n) + .5) / n * scale
					py := (float64(n*y+i/n) + .5) / n * scale
					switch {
					case s.stroke && nearPath(s.paths, s.closed, px, py, half):
						cover++
					case s.fill && insidePath(s.paths, px, py):
						cover += s.opacity
					}
				}
				if cover == 0 {
					continue
				}
				a := min(255, int(m.AlphaAt(x, y).A)+int(cover*255/(n*n)+.5))
				m.SetAlpha(x, y, color.Alpha{A: uint8(a)})
			}
		}
	}
	return layers
}

func nearPath(paths [][]vec2, closed []bool, x, y, r float64) bool {
	for k, p := range paths {
		seg := len(p)
		if !closed[k] {
			seg--
		}
		if len(p) == 1 && (x-p[0].x)*(x-p[0].x)+(y-p[0].y)*(y-p[0].y) <= r*r {
			return true
		}
		for i := range seg {
			a, b := p[i], p[(i+1)%len(p)]
			dx, dy := b.x-a.x, b.y-a.y
			t := 0.
			if l := dx*dx + dy*dy; l > 0 {
				t = max(0, min(1, ((x-a.x)*dx+(y-a.y)*dy)/l))
			}
			u, v := x-a.x-t*dx, y-a.y-t*dy
			if u*u+v*v <= r*r {
				return true
			}
		}
	}
	return false
}

// insidePath uses the non-zero winding rule over all subpaths, each
// treated as closed, which is how SVG fills an open path too.
func insidePath(paths [][]vec2, x, y float64) bool {
	wind := 0
	for _, p := range paths {
		for i := range p {
			a, b := p[i], p[(i+1)%len(p)]
			if a.y <= y {
				if b.y > y && (b.x-a.x)*(y-a.y)-(x-a.x)*(b.y-a.y) > 0 {
					wind++
				}
			} else if b.y <= y && (b.x-a.x)*(y-a.y)-(x-a.x)*(b.y-a.y) < 0 {
				wind--
			}
		}
	}
	return wind != 0
}
