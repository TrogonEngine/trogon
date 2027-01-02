package desk

import (
	"slices"

	"github.com/trogonengine/trogon/presentation/ui/core/button"
	"github.com/trogonengine/trogon/presentation/ui/core/popover"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/screen/designer"
	"github.com/trogonengine/trogon/presentation/ui/widget"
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
	// need is what the button works on: a tip has one text, whether the button
	// is off or not.
	tool := func(name, need string, do func() error, can func() bool) widget.Widget {
		b := button.New(button.Text(name), button.OnClick(func() { _ = do() }), // Message has the error
			button.PainterOpt(buttonPainter{s: d.s, from: icons[name], icon: true}), button.DisabledFn(func() bool { return d.inLook() || !can() }))
		return primitives.Sized(d.s.tip(b, d.s.t(name)+". "+d.s.t(need), popover.Bottom), primitives.Fixed(rowHeight), primitives.Fixed(rowHeight))
	}
	some := func() bool { return d.main != nil }
	inside := func() bool { return len(d.main) > 0 }
	single := func() bool { return some() && len(d.also) == 0 }
	group := func(w ...widget.Widget) widget.Widget {
		return primitives.HBox(w...).Gap(6).CrossAlign(primitives.CrossAxisCenter)
	}
	bar.ClearChildren()
	bar.AddChild(group(tool("Move up", "For one widget with another before it.", func() error { return d.ed.Shift(-1) }, func() bool { return d.canShift(-1) }),
		tool("Move down", "For one widget with another after it.", func() error { return d.ed.Shift(1) }, func() bool { return d.canShift(1) })))
	bar.AddChild(group(tool("Put in a row", "For the selected widgets.", func() error { return d.Wrap("Row") }, some),
		tool("Put in a column", "For the selected widgets.", func() error { return d.Wrap("Column") }, some),
		tool("Unwrap what is in it", "For one selected container with widgets in it.", d.ed.Unwrap, func() bool { return inside() && single() && len(d.ed.Selected().Kids()) > 0 })))
	bar.AddChild(group(tool("Duplicate", "For any widget but the screen itself.", d.Duplicate, inside), tool("Delete", "For any widget but the screen itself.", d.Delete, inside)))
	bar.AddChild(groups[len(groups)-1])
	if d.cfg.Theme != nil {
		const theme = "Colours and texts"
		var b *button.Widget
		b = button.New(button.Text(theme), button.OnClick(func() { d.cfg.Theme(below(b)) }), button.PainterOpt(buttonPainter{s: d.s}))
		bar.AddChild(d.s.tip(b, "Your own colours and text styles, for all screens of the project.", popover.Bottom))
	}
	if d.cfg.Over != nil {
		bar.AddChild(d.s.tip(button.New(button.Text("Play over the scene"), button.OnClick(d.cfg.Over), button.PainterOpt(buttonPainter{s: d.s})),
			"The scene runs, and this screen is on top as the player sees it.", popover.Bottom))
	}
	const compare = "Compare sizes"
	bar.AddChild(d.s.tip(button.New(button.Text(compare), button.OnClick(d.ToggleCompare),
		button.PainterOpt(buttonPainter{s: d.s, on: func() bool { return d.compare.on && !d.compare.variants }})),
		"Phone, tablet and desktop side by side.", popover.Bottom))
	bar.AddChild(d.s.tip(button.New(button.Text("Variations"), button.OnClick(d.ToggleVariations),
		button.PainterOpt(buttonPainter{s: d.s, on: func() bool { return d.compare.variants }}),
		button.DisabledFn(func() bool { return d.inLook() || d.ed.Err() != nil })),
		"Compare compact and spacious designs at this size.", popover.Bottom))
	return stock
}
