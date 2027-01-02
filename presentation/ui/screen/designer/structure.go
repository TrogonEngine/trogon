package designer

import (
	"path"
	"strings"

	"github.com/trogonengine/trogon/presentation/ui/core/treeview"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

const imageType = "Image"

// Keep a short, useful name next to the icon. The widget type is shown
// separately, so the designer can scan names down the same column.
func structureLabel(n *screen.Node) string {
	name := n.Get("id").Text
	if name == "" {
		switch n.Type {
		case imageType:
			if src := n.Get("source").Text; src != "" {
				name = path.Base(src)
			}
		case "Column", "Row":
			kids := n.Kids()
			if len(kids) == 0 || kids[0].Type != imageType {
				return n.Type
			}
			for _, kid := range kids {
				if kid.Get("text").Kind == screen.String {
					name = kid.Get("text").Text
					break
				}
			}
		default:
			return caption(n)
		}
	}
	if name == "" {
		return n.Type
	}
	return n.Type + "  " + strings.Join(strings.Fields(name), " ")
}

// structurePainter keeps the hierarchy guides on the centerlines of the
// disclosure arrows. Background and text follow the host's design colors.
type structurePainter struct {
	treeview.Painter
	ink, active widget.Color
}

func (p structurePainter) PaintRowBackground(c widget.Canvas, s treeview.RowPaintState) {
	if s.Hovered && !s.Selected {
		c.DrawRoundRect(s.Bounds.Inset(geometry.Insets{Top: 1, Bottom: 1}), p.ink.WithAlpha(.06), 4)
	}
}

func (p structurePainter) PaintSelection(c widget.Canvas, s treeview.RowPaintState) {
	if !s.Selected {
		return
	}
	b := s.Bounds.Inset(geometry.Insets{Top: 1, Bottom: 1})
	c.DrawRoundRect(b, p.active.WithAlpha(.14), 4)
	c.DrawRoundRect(geometry.NewRect(b.Min.X, b.Min.Y+3, 3, b.Height()-6), p.active, 1.5)
	if s.Focused {
		c.StrokeRoundRect(b, p.active.WithAlpha(.65), 4, 1)
	}
}

func (p structurePainter) PaintExpandIcon(c widget.Canvas, s treeview.ExpandIconState) {
	pt := s.Bounds.Center()
	ink := p.ink.WithAlpha(.65)
	if s.Hovered {
		ink = p.active
	}
	if s.Expanded {
		c.DrawLine(pt.Add(geometry.Pt(-3.5, -2)), pt.Add(geometry.Pt(0, 1.5)), ink, 1.5)
		c.DrawLine(pt.Add(geometry.Pt(0, 1.5)), pt.Add(geometry.Pt(3.5, -2)), ink, 1.5)
		return
	}
	c.DrawLine(pt.Add(geometry.Pt(-1.5, -3.5)), pt.Add(geometry.Pt(2, 0)), ink, 1.5)
	c.DrawLine(pt.Add(geometry.Pt(2, 0)), pt.Add(geometry.Pt(-1.5, 3.5)), ink, 1.5)
}

func (p structurePainter) PaintConnectorLines(c widget.Canvas, s treeview.ConnectorState) {
	r := s.RowBounds
	mid := r.Center().Y
	color := p.ink.WithAlpha(.16)
	for i, more := range s.ParentHasMore {
		x := r.Min.X + (float32(i)+.5)*s.IndentWidth
		last := i == s.Depth-1
		if !more && !last {
			continue
		}
		bottom := r.Max.Y
		if !more {
			bottom = mid
		}
		c.DrawLine(geometry.Pt(x, r.Min.Y), geometry.Pt(x, bottom), color, 1)
		if last {
			length := s.IndentWidth - 6
			if !s.HasChildren {
				length += s.IndentWidth - 2
			}
			c.DrawLine(geometry.Pt(x, mid), geometry.Pt(x+length, mid), color, 1)
		}
	}
}

func (p structurePainter) PaintLabel(c widget.Canvas, s treeview.LabelState) {
	b := s.Bounds
	b.Max.X -= 7
	if b.Width() < 10 {
		return
	}
	kind, name, named := strings.Cut(s.Text, "  ")
	if !named || name == "" {
		name = kind
	} else if space := c.MeasureText(kind, 11, false) + 10; b.Width()-space > 46 {
		c.DrawText(kind, b, 11, p.ink.WithAlpha(.60), false, widget.TextAlignRight)
		b.Max.X -= space
	}
	fg := p.ink.WithAlpha(.92)
	if s.Selected {
		fg = p.active
	}
	c.DrawText(fitLabel(c, name, b.Width(), s.Selected), b, 13, fg, s.Selected, widget.TextAlignLeft)
}

func fitLabel(c widget.Canvas, name string, width float32, bold bool) string {
	if c.MeasureText(name, 13, bold) <= width {
		return name
	}
	rs := []rune(name)
	lo, hi := 0, len(rs)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if c.MeasureText(string(rs[:mid])+"…", 13, bold) > width {
			hi = mid - 1
		} else {
			lo = mid
		}
	}
	return string(rs[:lo]) + "…"
}

func (s Style) structureBar(tree *treeview.Widget, root state.Signal[*treeview.TreeNode], count state.Signal[string]) widget.Widget {
	_, expand := s.tool("ui-expand-tree", "Expand all", tree.ExpandAll, nil)
	_, collapse := s.tool("ui-collapse-tree", "Collapse branches", func() {
		if r := root.Get(); r != nil {
			tree.CollapseAll()
			r.Expanded = true
			tree.InvalidateData()
			tree.ScrollToNode(r.ID)
		}
	}, nil)
	title := primitives.HBox(s.text("Structure", 13).Bold(), s.text("", 12).ContentSignal(count).Color(s.color("onSurface").WithAlpha(.65))).Gap(8).CrossAlign(primitives.CrossAxisCenter)
	row := primitives.HBox(primitives.Expanded(title), expand, collapse).Gap(4).PaddingXY(panelInset, 6).CrossAlign(primitives.CrossAxisCenter)
	line := func() widget.Widget { return primitives.Box().Height(1).Background(s.color("onSurface").WithAlpha(.1)) }
	return primitives.VBox(line(), row, line()).CrossAlign(primitives.CrossAxisStretch)
}

func reveal(tree *treeview.Widget, root *treeview.TreeNode, p screen.Path) {
	if p == nil || root == nil {
		return
	}
	for _, i := range p {
		if i < 0 || i >= len(root.Children) {
			return
		}
		root.Expanded = true
		root = root.Children[i]
	}
	tree.InvalidateData()
	tree.ScrollToNode(root.ID)
}
