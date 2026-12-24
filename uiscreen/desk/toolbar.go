package desk

import (
	"slices"

	"github.com/trogonengine/ui/core/button"
	"github.com/trogonengine/ui/core/popover"
	"github.com/trogonengine/ui/primitives"
	"github.com/trogonengine/ui/screen/designer"
	"github.com/trogonengine/ui/widget"
)

// box is what the parts of the stock designer have in common.
type box interface {
	widget.Widget
	ClearChildren()
	AddChild(widget.Widget)
}

// newToolbar takes the toolbar of the stock designer and replaces its edits
// by those that work on several widgets. The menus of sizes stay.
func newToolbar(d *Desk, look designer.Style) widget.Widget {
	stock := designer.NewToolbar(d.ed, d.Canvas(), look, nil)
	bar, ok := stock.(box)
	if !ok || len(bar.Children()) < 2 {
		return stock
	}
	icons, groups := buttonsOf(stock), slices.Clone(bar.Children())
	tool := func(name string, do func() error, can func() bool) widget.Widget {
		b := button.New(button.Text(name), button.OnClick(func() { _ = do() }), // Message has the error
			button.PainterOpt(buttonPainter{s: d.s, from: icons[name], icon: true}), button.DisabledFn(func() bool { return d.inLook() || !can() }))
		return primitives.Sized(d.s.tip(b, name, popover.Bottom), primitives.Fixed(rowHeight), primitives.Fixed(rowHeight))
	}
	some := func() bool { return d.main != nil }
	inside := func() bool { return len(d.main) > 0 }
	single := func() bool { return some() && len(d.also) == 0 }
	group := func(w ...widget.Widget) widget.Widget {
		return primitives.HBox(w...).Gap(6).CrossAlign(primitives.CrossAxisCenter)
	}
	bar.ClearChildren()
	bar.AddChild(group(tool("Move up", func() error { return d.ed.Shift(-1) }, func() bool { return d.canShift(-1) }),
		tool("Move down", func() error { return d.ed.Shift(1) }, func() bool { return d.canShift(1) })))
	bar.AddChild(group(tool("Put in a row", func() error { return d.Wrap("Row") }, some),
		tool("Put in a column", func() error { return d.Wrap("Column") }, some),
		tool("Unwrap what is in it", d.ed.Unwrap, func() bool { return inside() && single() && len(d.ed.Selected().Kids()) > 0 })))
	bar.AddChild(group(tool("Duplicate", d.Duplicate, inside), tool("Delete", d.Delete, inside)))
	bar.AddChild(groups[len(groups)-1])
	const compare = "Compare sizes"
	bar.AddChild(d.s.tip(button.New(button.Text(compare), button.OnClick(d.ToggleCompare),
		button.PainterOpt(buttonPainter{s: d.s, on: func() bool { return d.compare.on }})),
		"Phone, tablet and desktop side by side.", popover.Bottom))
	return stock
}
