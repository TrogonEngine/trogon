package screen

import (
	"math"
	"path"

	"github.com/trogonengine/trogon/presentation/ui/core/gridview"
	"github.com/trogonengine/trogon/presentation/ui/core/listview"
	"github.com/trogonengine/trogon/presentation/ui/drawing/primitives"
	"github.com/trogonengine/trogon/presentation/ui/state"
	"github.com/trogonengine/trogon/presentation/ui/widget"
)

const (
	itemsProp    = "items"
	iconsProp    = "icons"
	tileGapProp  = "gap"
	selectedProp = "selected"
	labelProp    = "label"
	onChangeProp = "onChange"
)

// The screen types share a zero-based selection with Dropdown. Game code
// can use the same writable signal in a menu, a list and a grid.
func selectedIndex(a *Args) state.Signal[int] {
	s := set(a, selectedProp, a.LiveNumber(selectedProp, -1))
	if a.named(selectedProp) {
		s = state.NewSignal(0.0)
	}
	return settable[float64, int]{
		mapped[float64, int]{s.AsReadonly(), func(v float64) int { return int(math.Round(v)) }}, s,
		func(v int) float64 { return float64(v) },
	}
}

func choiceProps(extra ...Prop) []Prop {
	return props([]Prop{
		{Name: itemsProp, Kind: KindTexts, Live: true, Doc: "Labels, from a list of strings or the program."},
		{Name: selectedProp, Kind: KindNumber, Live: true, Doc: "Selected index from zero. Use -1 for no selection."},
		{Name: labelProp, Kind: KindText, Doc: "Accessible name of the list."},
	}, extra, []Prop{{Name: onChangeProp, Kind: KindAction, Doc: "Runs after a different item is selected."}, enabled})
}

type choices struct {
	items    state.ReadonlySignal[[]string]
	count    state.ReadonlySignal[int]
	selected state.Signal[int]
	style    TextStyle
}

func newChoices(a *Args) choices {
	items := a.LiveTexts(itemsProp)
	index := selectedIndex(a)
	if v := a.values[selectedProp]; v.Kind == Number && (v.Num() < -1 || v.Num() != float64(int(v.Num()))) {
		a.Failf(selectedProp, "selected must be a whole number from -1")
	}
	return choices{items, mapSignal(items, func(s []string) int { return len(s) }), index, a.Look().Text[bodyStyle]}
}

// Cached visible cells must follow the labels, even when only the text
// changes or the source shrinks before the next layout.
func (c choices) label(index int) *primitives.BoxWidget {
	label := mapSignal(c.items, func(items []string) string {
		if index < 0 || index >= len(items) {
			return ""
		}
		return items[index]
	})
	text := primitives.Text("").ContentSignal(label).MaxLines(1).Ellipsis()
	if !c.style.Color.IsTransparent() {
		text.Color(c.style.Color)
	}
	if c.style.Size > 0 {
		text.FontSize(c.style.Size)
	}
	if c.style.Font != "" {
		text.FontFamily(c.style.Font)
	}
	return primitives.HBox(text).PaddingXY(10, 0).CrossAlign(primitives.CrossAxisCenter)
}

func choiceSize(a *Args, name string, def float32) float32 {
	n := a.Number(name, def)
	if n < 1 {
		a.Failf(name, "%s must be at least 1", name)
		return def
	}
	return n
}

func listViewProps() []Prop {
	return choiceProps(
		Prop{Name: "rowHeight", Kind: KindNumber, Doc: "Height of a row. The default is 40."},
		Prop{Name: "divider", Kind: KindBool, Doc: "Draw lines between rows. On by default."},
	)
}

func newListView(a *Args) widget.Widget {
	c := newChoices(a)
	height := choiceSize(a, "rowHeight", 40)
	options := []listview.Option{
		listview.ScrollYSignal(state.NewSignal(float32(0))),
		listview.ItemCountReadonlySignal(c.count),
		listview.BuildItem(func(row listview.ItemContext) widget.Widget {
			return c.label(row.Index).PaddingRight(24).Height(height)
		}),
		listview.FixedItemHeight(height),
		listview.Divider(a.Bool("divider", true)),
		listview.SelectionModeOpt(listview.SelectionSingle),
		listview.SelectedIndexSignal(c.selected),
		listview.A11yLabel(a.String(labelProp)),
	}
	if do := a.Action(onChangeProp); do != nil {
		options = append(options, listview.OnSelectionChange(func(int) { do() }))
	}
	if off := disabled(a); off != nil {
		options = append(options, listview.DisabledFn(off))
	}
	if p := a.Look().ListView; p != nil {
		options = append(options, listview.PainterOpt(p))
	}
	return listview.New(options...)
}

// gridIcons loads literal asset paths once per screen build, not during
// drawing. Repeated filenames share one image and one file watcher entry.
func gridIcons(a *Args) []primitives.ImageSource {
	names := a.values[iconsProp].List
	if len(names) == 0 {
		return nil
	}
	icons := make([]primitives.ImageSource, len(names))
	cache := make(map[string]primitives.ImageSource)
	for i, entry := range names {
		if entry.Text == "" {
			continue
		}
		if a.Files() == nil {
			a.Failf(iconsProp, "tile icons need a file system")
			return nil
		}
		name := path.Join(path.Dir(a.b.name), entry.Text)
		if cache[name] == nil {
			img, err := readImage(a, name)
			if err != nil {
				a.Failf(iconsProp, "cannot show %s: %v", entry.Text, err)
				return nil
			}
			cache[name] = img
		}
		icons[i] = cache[name]
	}
	return icons
}

func gridViewProps() []Prop {
	return choiceProps(
		Prop{Name: iconsProp, Kind: KindTexts, Doc: "PNG or JPEG paths, one per tile. Empty slots show just the label."},
		Prop{Name: "cellWidth", Kind: KindNumber, Doc: "Width of a tile. The default is 96."},
		Prop{Name: "cellHeight", Kind: KindNumber, Doc: "Height of a tile. The default is 56."},
		Prop{Name: tileGapProp, Kind: KindNumber, Doc: "Space between tiles. The default is 6."},
	)
}

func newGridView(a *Args) widget.Widget {
	c := newChoices(a)
	gap := a.Number(tileGapProp, 6)
	if gap < 0 {
		a.Failf(tileGapProp, "gap cannot be negative")
		gap = 0
	}
	width, height := choiceSize(a, "cellWidth", 96), choiceSize(a, "cellHeight", 56)
	icons := gridIcons(a)
	iconSize := min(48, width-24, height-max(c.style.Size, 16)-18)
	options := []gridview.Option{
		gridview.ScrollYSignal(state.NewSignal(float32(0))),
		gridview.ItemCountReadonlySignal(c.count),
		gridview.BuildCell(func(i int, _ gridview.CellContext) widget.Widget {
			label := c.label(i).MainAlign(primitives.MainAxisCenter)
			if i >= len(icons) || icons[i] == nil || iconSize < 12 {
				return label
			}
			icon := primitives.Image(icons[i]).Size(iconSize, iconSize)
			return primitives.VBox(icon, label).Gap(4).CrossAlign(primitives.CrossAxisCenter).MainAlign(primitives.MainAxisCenter)
		}),
		gridview.ItemSize(width, height),
		gridview.ColumnsAuto(true), gridview.Gap(gap),
		gridview.SelectionModeOpt(gridview.SelectionSingle),
		gridview.SelectedIndexSignal(c.selected),
		gridview.A11yLabel(a.String(labelProp)),
	}
	if do := a.Action(onChangeProp); do != nil {
		options = append(options, gridview.OnSelectionChange(func(int) { do() }))
	}
	if off := disabled(a); off != nil {
		options = append(options, gridview.DisabledFn(off))
	}
	if p := a.Look().GridView; p != nil {
		options = append(options, gridview.PainterOpt(p))
	}
	return gridview.New(options...)
}
