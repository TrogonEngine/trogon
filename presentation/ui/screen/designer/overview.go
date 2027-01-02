package designer

import (
	"fmt"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/geometry"
	"github.com/trogonengine/trogon/presentation/ui/screen"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

// overview is the inspector when nothing is selected. Named widgets double
// as shortcuts into a deeply nested screen, even when a branch is collapsed.
func (s Style) overview(ed *Editor) widget.Widget {
	panel := primitives.VBox().Gap(8).PaddingTop(2).CrossAlign(primitives.CrossAxisStretch)
	subtle := s.color("onSurface").WithAlpha(.74)
	panel.AddChild(s.text(ed.Name(), 16).Bold().MaxLines(1).Ellipsis())
	f := ed.File()
	if f == nil || f.Root == nil {
		panel.AddChild(s.text("Fix the screen file to inspect its widgets.", 13).Color(subtle))
		return panel
	}
	var named []*screen.Node
	count := 0
	f.Root.Walk(func(n *screen.Node) bool {
		count++
		if n != f.Root && n.Get("id").Text != "" {
			named = append(named, n)
		}
		return true
	})
	size := ed.Size()
	label := "widgets"
	if count == 1 {
		label = "widget"
	}
	panel.AddChild(s.text(fmt.Sprintf("%.0f × %.0f   ·   %d %s", size.Width, size.Height, count, label), 13).Color(subtle))
	panel.AddChild(primitives.Box().Height(1).Background(subtle.WithAlpha(.15)))
	add := func(n *screen.Node, name string) {
		p := itemPainter{toolPainter{style: s, icon: ed.icon(n.Type)}}
		b := button.New(button.Text(name), button.A11yHint("Select "+name), button.PainterOpt(p), button.OnClick(func() { ed.Select(n) }))
		panel.AddChild(primitives.Sized(b, primitives.Fill(), primitives.Fixed(itemHeight)))
	}
	panel.AddChild(s.section("Root"))
	add(f.Root, f.Root.Type)
	if len(named) > 0 {
		panel.AddChild(s.section("Named widgets"))
		for _, n := range named {
			add(n, n.Get("id").Text+"   ·   "+n.Type)
		}
	}
	panel.AddChild(primitives.Box(s.text("Select a widget on the canvas or in Structure to edit its properties.", 13).Color(subtle)).PaddingTop(10))
	return panel
}

type overviewKey struct {
	file *screen.File
	size geometry.Size
}
