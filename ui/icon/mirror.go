package icon

import (
	"strconv"
	"strings"
)

// Mirrored returns the icon flipped left to right, for a layout that reads
// right to left. Path operations and SVG path data are flipped; an icon made
// from full SVG XML ([FromSVGXML]) is returned as it is.
func (d IconData) Mirrored() IconData {
	if len(d.Ops) == 0 {
		return d
	}
	ops := make([]PathOp, len(d.Ops))
	for i, op := range d.Ops {
		ops[i] = op
		switch op.Cmd {
		case CmdMoveTo, CmdLineTo:
			ops[i].Params[0] = d.ViewBox - op.Params[0]
		case CmdQuadraticTo:
			ops[i].Params[0] = d.ViewBox - op.Params[0]
			ops[i].Params[2] = d.ViewBox - op.Params[2]
		case CmdCubicTo:
			ops[i].Params[0] = d.ViewBox - op.Params[0]
			ops[i].Params[2] = d.ViewBox - op.Params[2]
			ops[i].Params[4] = d.ViewBox - op.Params[4]
		}
	}
	d.Ops = ops
	if d.SVGData != "" {
		d.SVGData = pathData(ops)
	}
	return d
}

// pathData writes path operations as SVG path data.
func pathData(ops []PathOp) string {
	var b strings.Builder
	write := func(cmd byte, params []float32) {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteByte(cmd)
		for _, p := range params {
			b.WriteByte(' ')
			b.WriteString(strconv.FormatFloat(float64(p), 'f', -1, 32))
		}
	}
	for _, op := range ops {
		switch op.Cmd {
		case CmdMoveTo:
			write('M', op.Params[:2])
		case CmdLineTo:
			write('L', op.Params[:2])
		case CmdQuadraticTo:
			write('Q', op.Params[:4])
		case CmdCubicTo:
			write('C', op.Params[:6])
		case CmdClose:
			write('Z', nil)
		}
	}
	return b.String()
}

// alongText are words in the names of icons that point the way text reads,
// which a right-to-left layout shows the other way round.
var alongText = []string{
	"arrow_back", "arrow_forward", "arrow_left", "arrow_right", "chevron_left", "chevron_right",
	"back", "forward", "next", "previous", "undo", "redo", "reply", "send", "first_page", "last_page",
	"login", "logout", "exit", "list", "text",
}

// PointsAlongText reports whether the icon with a name points the way text
// reads, such as arrow_back or chevron_right, and so is mirrored in a
// right-to-left layout. Icons of things in the world, such as a clock, a
// check mark or media controls, are not.
func PointsAlongText(name string) bool {
	name = strings.ToLower(name)
	for _, word := range alongText {
		if strings.Contains(name, word) {
			return true
		}
	}
	return false
}
